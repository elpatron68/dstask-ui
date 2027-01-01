package dstask

import (
	"context"
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"time"

	applog "github.com/elpatron68/dstask-ui/internal/log"
)

// version is a major.minor dstask version.
type version struct{ major, minor int }

func (v version) less(o version) bool {
	return v.major < o.major || v.major == o.major && v.minor < o.minor
}

func (v version) String() string { return fmt.Sprintf("%d.%d", v.major, v.minor) }

// minVersion is the oldest dstask that supports everything the UI uses
// (due:none was added in 1.2).
var minVersion = version{1, 2}

// updateVersion is the release that is installed if dstask is missing or too
// old. It is pinned, with checksums, so that a compromised or incompatible
// newer release is never installed. Change both together; the checksums are in
// checksums.sha256 of the dstask release.
const updateVersion = "v1.4.0"

var updateChecksums = map[string]string{
	"dstask-darwin-amd64":      "5c1e490a28b4c3f154555a2edde1d12891d2ac3384749a2a511769312b7614c4",
	"dstask-darwin-arm64":      "fe8c77f7d197e0d2cb6488df32b2abee565fc94154a54128b7bea36851437855",
	"dstask-linux-amd64":       "761c24d5f9d5e79aa9158935c7a2e7a082b301a5f1432b7293a5db278d16c0f5",
	"dstask-linux-arm5":        "053c95146e92448b17d63f45005d3a7a4215b3635c25602cbd4723260975e730",
	"dstask-windows-amd64.exe": "b79ad81d173d83ae0c16cdb5af48bcfdf3e414697dbca66b0edf67fb4ed31bfe",
}

const (
	updateBaseURL  = "https://github.com/naggie/dstask/releases/download/" + updateVersion + "/"
	maxBinarySize  = 100 << 20
	updateTimeout  = 2 * time.Minute
	versionTimeout = 5 * time.Second
)

var (
	versionOutputRe = regexp.MustCompile(`(?m)^Version:\s*v?(\d+)\.(\d+)`)
	moduleVersionRe = regexp.MustCompile(`^v(\d+)\.(\d+)`)
)

func parseVersion(re *regexp.Regexp, s string) (version, bool) {
	m := re.FindStringSubmatch(s)
	if m == nil {
		return version{}, false
	}
	major, err1 := strconv.Atoi(m[1])
	minor, err2 := strconv.Atoi(m[2])
	return version{major, minor}, err1 == nil && err2 == nil
}

// binaryVersion determines the version of a dstask binary. Self-built binaries
// report "Unknown"; for those the Go module version is used if there is one.
func binaryVersion(bin string) (version, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), versionTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "version").Output()
	if err == nil {
		if v, ok := parseVersion(versionOutputRe, string(out)); ok {
			return v, true
		}
	}
	if info, err := buildinfo.ReadFile(bin); err == nil && info.Main.Path == "github.com/naggie/dstask" {
		return parseVersion(moduleVersionRe, info.Main.Version)
	}
	return version{}, false
}

// updateAsset returns the release file for a platform, or "" if there is none.
func updateAsset(goos, goarch string) string {
	name := "dstask-" + goos + "-" + goarch
	switch goos {
	case "windows":
		name += ".exe"
	case "linux":
		// dstask has no build for 64-bit ARM. The one for 32 bits also runs on
		// most computers with such a system, such as a Raspberry Pi; see canStart.
		if _, ok := updateChecksums[name]; !ok && (goarch == "arm" || goarch == "arm64") {
			name = "dstask-linux-arm5"
		}
	}
	if _, ok := updateChecksums[name]; !ok {
		return ""
	}
	return name
}

// installUpdate installs the pinned dstask release for the app only and returns
// its path. An existing dstask installation is never modified.
func installUpdate() (string, error) {
	asset := updateAsset(runtime.GOOS, runtime.GOARCH)
	if asset == "" {
		return "", errNoDownload()
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	name := "dstask-" + updateVersion
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	target := filepath.Join(home, ".dstask-ui", "bin", name)
	if err := ensureFile(target, updateBaseURL+asset, updateChecksums[asset]); err != nil {
		return "", err
	}
	if !canStart(target) {
		return "", errNoDownload()
	}
	return target, nil
}

func errNoDownload() error {
	return fmt.Errorf("no dstask download that runs on %s/%s; install it with: go install github.com/naggie/dstask/cmd/dstask@%s",
		runtime.GOOS, runtime.GOARCH, updateVersion)
}

// canStart reports whether this computer can run a dstask binary. Some 64-bit
// ARM processors cannot run programs for 32 bits.
func canStart(bin string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), versionTimeout)
	defer cancel()
	return exec.CommandContext(ctx, bin, "version").Run() == nil
}

// ensureFile downloads an executable unless the target already exists with the
// expected checksum. The target only appears after successful verification.
func ensureFile(target, url, checksum string) error {
	if f, err := os.Open(target); err == nil {
		h := sha256.New()
		_, err = io.Copy(h, f)
		_ = f.Close()
		if err == nil && hex.EncodeToString(h.Sum(nil)) == checksum {
			return nil
		}
	}
	applog.Infof("downloading %s", url)
	ctx, cancel := context.WithTimeout(context.Background(), updateTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download failed: %s", resp.Status)
	}

	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".download-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no effect after the rename
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(tmp, h), io.LimitReader(resp.Body, maxBinarySize))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != checksum {
		return errors.New("checksum mismatch, download discarded")
	}
	if err := os.Chmod(tmp.Name(), 0755); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), target)
}
