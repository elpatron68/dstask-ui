package dstask

import (
    "errors"
    "os"
    "os/exec"
    "path/filepath"
    "runtime"
    "strings"
    "time"

    "github.com/elpatron68/dstask-ui/internal/config"
    applog "github.com/elpatron68/dstask-ui/internal/log"
)

// EnsureReady prüft beim Start:
// 1) Ist das dstask-Binary auffindbar/ausführbar?
// 2) Existiert pro Nutzer das .dstask-Repository, ansonsten wird es initialisiert.
// usernames: Liste der App-Nutzer (für HOME-Auflösung per cfg.Repos oder Prozess-HOME als Fallback)
func EnsureReady(cfg *config.Config, usernames []string) error {
    // 1) Binary validieren/finden
    if err := ensureDstaskBinary(cfg); err != nil {
        return err
    }

    // 2) Repos sicherstellen
    r := NewRunner(cfg)
    for _, user := range usernames {
        if strings.TrimSpace(user) == "" {
            continue
        }
        if err := ensureRepoForUser(r, user); err != nil {
            return err
        }
    }
    return nil
}

// ensureDstaskBinary sets cfg.DstaskBin to a usable dstask binary. If dstask is
// missing or too old, a known good release is installed (see installUpdate).
func ensureDstaskBinary(cfg *config.Config) error {
    bin := selectBinary(cfg, findBinary(strings.TrimSpace(cfg.DstaskBin)), binaryVersion, installUpdate)
    if bin == "" {
        // Not found: open releases page and return OS-specific instructions
        openReleasesPage()
        return errors.New(buildInstallHint())
    }
    cfg.DstaskBin = bin
    applog.Infof("using dstask binary: %s", bin)
    return nil
}

// findBinary looks for the configured binary, then for dstask in PATH.
func findBinary(configured string) string {
    for _, name := range []string{configured, "dstask"} {
        if name == "" {
            continue
        }
        if p, err := exec.LookPath(name); err == nil {
            return p
        }
    }
    return ""
}

func selectBinary(cfg *config.Config, found string, versionOf func(string) (version, bool), install func() (string, error)) string {
    if found != "" {
        v, ok := versionOf(found)
        if !ok {
            applog.Warnf("version of %s could not be determined; dstask >= %s is required", found, minVersion)
            return found
        }
        if !v.less(minVersion) {
            return found
        }
        applog.Warnf("dstask %s at %s is too old; >= %s is required", v, found, minVersion)
    }
    if !cfg.DstaskAutoUpdate {
        return found
    }
    installed, err := install()
    if err != nil {
        applog.Warnf("dstask %s could not be installed: %v", updateVersion, err)
        return found
    }
    return installed
}

func ensureRepoForUser(r *Runner, username string) error {
    // Determine HOME/repo path
    home, ok := config.ResolveHomeForUsername(r.cfg, username)
    if !ok || strings.TrimSpace(home) == "" {
        // Fallback: use process HOME
        if h, err := os.UserHomeDir(); err == nil && h != "" {
            home = h
        }
    }
    if strings.TrimSpace(home) == "" {
        // Without HOME we cannot set up the repo
        applog.Warnf("no HOME detected for user %q – skipping repo check", username)
        return nil
    }

    repoDir := home
    if !strings.HasSuffix(strings.ToLower(repoDir), string(filepath.Separator)+".dstask") && filepath.Base(repoDir) != ".dstask" {
        repoDir = filepath.Join(home, ".dstask")
    }
    applog.Infof("repository directory for %q: %s", username, repoDir)

    // Wenn Repo existiert, nichts tun
    if st, err := os.Stat(repoDir); err == nil && st.IsDir() {
        // Optional: schneller Sanity-Check mit "dstask version"
        res := r.Run(username, 3*time.Second, "version")
        if res.Err == nil && res.ExitCode == 0 && !res.TimedOut {
            return nil
        }
        // Auch wenn version fehlschlägt, Repo existiert – nicht interaktiv löschen/neu anlegen
        return nil
    }

    // Repo does not exist – non-interactive initialization with stdin="y\n"
    applog.Infof("dstask repo missing for %q at %s – initializing", username, repoDir)
    res := r.RunWithStdin(username, 10*time.Second, "y\n")
    if res.TimedOut {
        return errors.New("dstask repository initialization timed out")
    }
    if res.Err != nil || res.ExitCode != 0 {
        // Common case: dstask asked again or stderr contains a hint
        applog.Warnf("dstask init stderr: %q", truncate(res.Stderr, 300))
        return errors.New("dstask repository could not be initialized")
    }

    // Post check: directory should now exist
    if st, err := os.Stat(repoDir); err != nil || !st.IsDir() {
        return errors.New("dstask repository not found after initialization")
    }
    applog.Infof("dstask repository created at %s", repoDir)
    return nil
}

// openReleasesPage versucht, die dstask Release-Seite im Standardbrowser zu öffnen.
func openReleasesPage() {
    const url = "https://github.com/naggie/dstask/releases"
    switch runtime.GOOS {
    case "windows":
        _ = exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
    case "darwin":
        _ = exec.Command("open", url).Start()
    default:
        _ = exec.Command("xdg-open", url).Start()
    }
}

// buildInstallHint gibt eine klare, OS-spezifische Anleitung zurück, wie dstask installiert/auffindbar gemacht wird.
func buildInstallHint() string {
    const url = "https://github.com/naggie/dstask/releases"
    switch runtime.GOOS {
    case "windows":
        return "dstask wurde nicht gefunden. Bitte von " + url + " herunterladen (Asset: dstask.exe), dann entweder (1) einen Ordner im PATH wählen (z. B. C\\\\Windows\\\\System32 oder C\\\\tools) oder (2) dstask.exe in das Startverzeichnis unserer App legen. Alternativ kann DSTWEB_DSTASK_BIN auf den absoluten Pfad gesetzt werden."
    case "darwin":
        return "dstask wurde nicht gefunden. Bitte von " + url + " herunterladen (macOS-Build oder selbst kompilieren), dann nach /usr/local/bin/dstask verschieben und mit chmod +x ausführbar machen. Alternativ PATH anpassen oder DSTWEB_DSTASK_BIN setzen."
    default:
        return "dstask wurde nicht gefunden. Bitte von " + url + " herunterladen oder über die Paketverwaltung installieren, dann nach /usr/local/bin/dstask verschieben (chmod +x) oder PATH entsprechend anpassen. Alternativ DSTWEB_DSTASK_BIN setzen."
    }
}


