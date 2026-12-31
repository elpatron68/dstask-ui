// Package service makes the app start by itself when its user logs in: with
// systemd on Linux, launchd on macOS and the Task Scheduler on Windows. It
// always runs as this user, because it needs their tasks and Git settings.
package service

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	unitName    = "dstask-web.service"
	launchLabel = "io.github.elpatron68.dstask-web"
)

// Service is the automatic start of the app for the current user.
type Service struct {
	goos string
	// Program is where the installed program is
	Program string
	// Log is the file with its messages; empty on Linux, which has a journal
	Log string
	// file describes the service for the system; empty on Windows
	file string
	path string // PATH, to find dstask and git
	uid  int
	run  func(env []string, name string, args ...string) (string, error)
	wait time.Duration // before trying again
}

// New returns the service of the current user.
func New() (*Service, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	s := &Service{goos: runtime.GOOS, path: os.Getenv("PATH"), uid: os.Getuid(), run: run, wait: time.Second}
	switch s.goos {
	case "linux":
		dir, err := os.UserConfigDir()
		if err != nil {
			return nil, err
		}
		s.Program = filepath.Join(home, ".local", "bin", "dstask-web")
		s.file = filepath.Join(dir, "systemd", "user", unitName)
	case "darwin":
		s.Program = filepath.Join(home, ".local", "bin", "dstask-web")
		s.file = filepath.Join(home, "Library", "LaunchAgents", launchLabel+".plist")
		s.Log = filepath.Join(home, "Library", "Logs", "dstask-web.log")
	case "windows":
		dir, err := os.UserCacheDir() // %LOCALAPPDATA%
		if err != nil {
			return nil, err
		}
		dir = filepath.Join(dir, "Programs", "dstask-web")
		s.Program = filepath.Join(dir, "dstask-web.exe")
		s.Log = filepath.Join(dir, "dstask-web.log")
	default:
		return nil, fmt.Errorf("not available on %s", s.goos)
	}
	return s, nil
}

func run(env []string, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	text := strings.TrimSpace(string(out))
	if err != nil {
		return text, fmt.Errorf("%s failed: %w: %s", name, err, text)
	}
	return text, nil
}

// Prepare stops an installed service, so that its program can be replaced and
// its address is free.
func (s *Service) Prepare() error {
	if s.goos == "linux" {
		if _, err := s.run(nil, "systemctl", "--user", "show-environment"); err != nil {
			return fmt.Errorf("systemd is not available for your user: %w", err)
		}
	}
	installed, err := s.Installed()
	if err != nil || !installed {
		return err
	}
	return s.stop()
}

// Install copies the program source to its place, unless it is already there,
// and starts it now and at every login. Call Prepare first.
func (s *Service) Install(source string) error {
	if err := copyProgram(source, s.Program); err != nil {
		return err
	}
	switch s.goos {
	case "linux":
		if err := writeFile(s.file, s.unit()); err != nil {
			return err
		}
		if _, err := s.run(nil, "systemctl", "--user", "daemon-reload"); err != nil {
			return err
		}
		if _, err := s.run(nil, "systemctl", "--user", "enable", unitName); err != nil {
			return err
		}
	case "darwin":
		if err := os.MkdirAll(filepath.Dir(s.Log), 0o755); err != nil {
			return err
		}
		if err := writeFile(s.file, s.plist()); err != nil {
			return err
		}
	case "windows":
		if _, err := s.powershell(registerTask); err != nil {
			return err
		}
	}
	return s.start()
}

func (s *Service) start() error {
	var err error
	switch s.goos {
	case "linux":
		_, err = s.run(nil, "systemctl", "--user", "restart", unitName)
	case "darwin":
		// launchd may still be busy with the end of the old one
		for i := 0; i < 5; i++ {
			if _, err = s.run(nil, "launchctl", "bootstrap", s.domain(), s.file); err == nil {
				break
			}
			time.Sleep(s.wait)
		}
	case "windows":
		_, err = s.powershell("Start-ScheduledTask -TaskName dstask-web")
	}
	return err
}

func (s *Service) stop() error {
	switch s.goos {
	case "linux":
		_, err := s.run(nil, "systemctl", "--user", "stop", unitName)
		return err
	case "darwin":
		if !s.Running() {
			return nil
		}
		_, err := s.run(nil, "launchctl", "bootout", s.domain()+"/"+launchLabel)
		return err
	case "windows":
		_, err := s.powershell(stopProgram)
		return err
	}
	return nil
}

// Uninstall ends the service and removes it from the system. The program, the
// settings and the tasks stay.
func (s *Service) Uninstall() error {
	installed, err := s.Installed()
	if err != nil {
		return err
	}
	if !installed {
		return errors.New("the service is not installed")
	}
	if err := s.stop(); err != nil {
		return err
	}
	switch s.goos {
	case "linux":
		if _, err := s.run(nil, "systemctl", "--user", "disable", unitName); err != nil {
			return err
		}
		if err := os.Remove(s.file); err != nil {
			return err
		}
		_, err := s.run(nil, "systemctl", "--user", "daemon-reload")
		return err
	case "darwin":
		return os.Remove(s.file)
	default:
		_, err := s.powershell("Unregister-ScheduledTask -TaskName dstask-web -Confirm:$false")
		return err
	}
}

// Installed reports whether the app starts by itself.
func (s *Service) Installed() (bool, error) {
	if s.goos == "windows" {
		out, err := s.powershell("[bool](Get-ScheduledTask | Where-Object { $_.TaskPath -eq '\\' -and $_.TaskName -eq 'dstask-web' })")
		return out == "True", err
	}
	_, err := os.Stat(s.file)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// IsCurrent reports whether this process runs the installed program.
func (s *Service) IsCurrent() bool {
	own, err := os.Executable()
	if err != nil {
		return false
	}
	a, errA := os.Stat(own)
	b, errB := os.Stat(s.Program)
	return errA == nil && errB == nil && os.SameFile(a, b)
}

// Running reports whether the system runs the installed program.
func (s *Service) Running() bool {
	switch s.goos {
	case "linux":
		_, err := s.run(nil, "systemctl", "--user", "is-active", "--quiet", unitName)
		return err == nil
	case "darwin":
		_, err := s.run(nil, "launchctl", "print", s.domain()+"/"+launchLabel)
		return err == nil
	default:
		out, err := s.powershell("[bool](" + findProgram + ")")
		return err == nil && out == "True"
	}
}

// Messages tells the user where to find the messages of the app.
func (s *Service) Messages() string {
	if s.goos == "linux" {
		return "journalctl --user -u dstask-web"
	}
	return s.Log
}

func (s *Service) domain() string { return fmt.Sprintf("gui/%d", s.uid) }

var systemdEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`, `%`, `%%`)

func (s *Service) unit() string {
	return `# Created by "dstask-web service install"
[Unit]
Description=dstask-web

[Service]
ExecStart="` + strings.ReplaceAll(systemdEscaper.Replace(s.Program), "$", "$$") + `"
Environment="PATH=` + systemdEscaper.Replace(s.path) + `"
Restart=on-failure
RestartSec=10

[Install]
WantedBy=default.target
`
}

func (s *Service) plist() string {
	x := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<!-- Created by dstask-web service install -->
<plist version="1.0">
<dict>
  <key>Label</key><string>` + launchLabel + `</string>
  <key>ProgramArguments</key>
  <array><string>` + x(s.Program) + `</string></array>
  <key>EnvironmentVariables</key>
  <dict><key>PATH</key><string>` + x(s.path) + `</string></dict>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><dict><key>SuccessfulExit</key><false/></dict>
  <key>StandardErrorPath</key><string>` + x(s.Log) + `</string>
  <key>StandardOutPath</key><string>` + x(s.Log) + `</string>
</dict>
</plist>
`
}

// The scripts get paths from the environment, so that nothing in them can be
// read as code.
const (
	// conhost runs the program without a window. The default limit would end it
	// after three days.
	registerTask = `$user = [Security.Principal.WindowsIdentity]::GetCurrent().Name
$q = [char]34
$task = @{
  TaskName = 'dstask-web'
  Description = 'Created by "dstask-web service install"'
  Action = New-ScheduledTaskAction -Execute 'conhost.exe' -Argument "--headless $q$env:DSTASK_WEB_PROGRAM$q -log $q$env:DSTASK_WEB_LOG$q"
  Trigger = New-ScheduledTaskTrigger -AtLogOn -User $user
  Settings = New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -ExecutionTimeLimit ([TimeSpan]::Zero)
}
Register-ScheduledTask @task -Force | Out-Null`

	// The user may run "service ..." with the installed program itself, which
	// is not the app and must not end itself.
	findProgram = `Get-Process | Where-Object { $_.Path -eq $env:DSTASK_WEB_PROGRAM -and $_.Id -ne $env:DSTASK_WEB_SELF }`

	stopProgram = `$p = @(` + findProgram + `)
if ($p) { $p | Stop-Process -Force; $p | Wait-Process -Timeout 10 }`
)

func (s *Service) powershell(script string) (string, error) {
	return s.run([]string{"DSTASK_WEB_PROGRAM=" + s.Program, "DSTASK_WEB_LOG=" + s.Log, "DSTASK_WEB_SELF=" + strconv.Itoa(os.Getpid())},
		"powershell.exe", "-NoProfile", "-NonInteractive", "-Command", "$ErrorActionPreference = 'Stop'\n"+script)
}

// copyProgram copies the program, unless source already is the target. The
// target is replaced at once, so a failed copy leaves the old one intact.
func copyProgram(source, target string) error {
	from, err := os.Stat(source)
	if err != nil {
		return err
	}
	if to, err := os.Stat(target); err == nil && os.SameFile(from, to) {
		return nil
	}
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	out, err := os.CreateTemp(filepath.Dir(target), ".dstask-web-*")
	if err != nil {
		return err
	}
	defer os.Remove(out.Name())
	_, err = io.Copy(out, in)
	if err := errors.Join(err, out.Close(), os.Chmod(out.Name(), 0o755)); err != nil {
		return err
	}
	return os.Rename(out.Name(), target)
}

// writeFile writes a file of the system. A different one that the user may
// have made is kept as a copy.
func writeFile(path, content string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if old, err := os.ReadFile(path); err == nil && !bytes.Equal(old, []byte(content)) && !bytes.Contains(old, []byte("Created by")) {
		if err := os.WriteFile(path+".old", old, 0o644); err != nil {
			return err
		}
	}
	return os.WriteFile(path, []byte(content), 0o644)
}
