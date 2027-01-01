package config

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"

	applog "github.com/elpatron68/dstask-ui/internal/log"
	"gopkg.in/yaml.v3"
)

type UserConfig struct {
	Username     string `yaml:"username"`
	PasswordHash string `yaml:"passwordHash"` // bcrypt hash
}

type LoggingConfig struct {
	Level string `yaml:"level"` // debug, info, warn, error
}

type UIConfig struct {
	ShowCommandLog bool `yaml:"showCommandLog"`
	CommandLogMax  int  `yaml:"commandLogMax"`
}

type Config struct {
	DstaskBin string            `yaml:"dstaskBin"`
	Listen    string            `yaml:"listen"` // listen address (e.g., "127.0.0.1:8080", or ":8080" for all networks)
	Users     []UserConfig      `yaml:"users"`
	Repos     map[string]string `yaml:"repos"` // username -> path to ~/.dstask or home dir
	Logging   LoggingConfig     `yaml:"logging"`
	UI        UIConfig          `yaml:"ui"`
	// AutoSync syncs after every change if there is a remote. It replaces gitAutoSync,
	// which earlier versions wrote as false to every new configuration file.
	AutoSync bool `yaml:"autoSync"`
	// DstaskAutoUpdate installs a suitable dstask at startup if it is missing or too old
	DstaskAutoUpdate bool `yaml:"dstaskAutoUpdate"`
	// UpdateCheck looks for new releases of this app once a day; it installs nothing
	UpdateCheck bool `yaml:"updateCheck"`
	// TimeWarnHours marks times of tasks that are longer, because the user may have
	// forgotten to stop the task; 0 switches this off
	TimeWarnHours int `yaml:"timeWarnHours"`
	// Plugins are commands that connect further sources, by name
	Plugins map[string][]string `yaml:"plugins,omitempty"`
}

// DefaultListen makes the app reachable from this computer only.
const DefaultListen = "127.0.0.1:8080"

func Default() *Config {
	return &Config{
		DstaskBin: defaultDstaskBin(),
		Listen:    DefaultListen,
		Users:     []UserConfig{},
		Repos:     map[string]string{},
		Logging:   LoggingConfig{Level: "info"},
		UI:        UIConfig{ShowCommandLog: true, CommandLogMax: 200},
		AutoSync:  true,

		DstaskAutoUpdate: true,
		UpdateCheck:      true,
		TimeWarnHours:    10,
	}
}

func defaultDstaskBin() string {
	// Kein Default-Pfad mehr: wir versuchen PATH-Autodetektion beim Start
	return ""
}

// Load lädt eine optionale YAML-Datei. Wenn pfad leer oder Datei fehlt, werden Defaults geliefert.
func Load(path string) (*Config, error) {
	cfg := Default()

	// Standardpfad: <HOME>/.dstask-ui/config.yaml (Windows: %USERPROFILE%\.dstask-ui)
	if path == "" {
		home, err := os.UserHomeDir()
		if err == nil && home != "" {
			baseDir := filepath.Join(home, ".dstask-ui")
			if err := os.MkdirAll(baseDir, 0755); err == nil {
				path = filepath.Join(baseDir, "config.yaml")
			} else {
				// Fallback: Arbeitsverzeichnis
				path = "config.yaml"
			}
		} else {
			// Fallback: Arbeitsverzeichnis
			path = "config.yaml"
		}
	}

	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			// Datei existiert nicht: Defaults anwenden und Datei anlegen
			applyEnvOverrides(cfg)
			if err := writeDefaultConfigFile(path, cfg); err != nil {
				return nil, err
			}
			applog.Infof("configuration file created with default values: %s", path)
			applog.Infof("note: adjust `repos` and other fields as needed in %s", path)
			return cfg, nil
		}
		return nil, err
	}
	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, err
	}
	applyEnvOverrides(cfg)
	for _, command := range cfg.Plugins {
		for i := range command {
			command[i] = expandCommand(command[i])
		}
	}
	return cfg, nil
}

// expandCommand expands the home directory in a part of a command. Variables
// are not replaced, because arguments may contain $ or %.
func expandCommand(arg string) string {
	if arg == "~" || strings.HasPrefix(arg, "~/") || strings.HasPrefix(arg, `~\`) {
		return expandUserPath(arg)
	}
	return arg
}

func writeDefaultConfigFile(path string, cfg *Config) error {
	// Elternverzeichnis sicherstellen
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	// YAML schreiben
	out, err := yaml.Marshal(cfg)
	if err != nil {
		return err
	}
	return os.WriteFile(path, out, 0644)
}

func applyEnvOverrides(cfg *Config) {
	if v := os.Getenv("DSTWEB_DSTASK_BIN"); v != "" {
		cfg.DstaskBin = v
	}
	if v := os.Getenv("DSTWEB_LISTEN"); v != "" {
		cfg.Listen = v
	}
	if v := os.Getenv("DSTWEB_LOG_LEVEL"); v != "" {
		cfg.Logging.Level = v
	}
	if v := os.Getenv("DSTWEB_UI_SHOW_CMDLOG"); v != "" {
		if v == "0" || v == "false" || v == "False" {
			cfg.UI.ShowCommandLog = false
		} else {
			cfg.UI.ShowCommandLog = true
		}
	}
	if v := os.Getenv("DSTWEB_CMDLOG_MAX"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.UI.CommandLogMax = n
		}
	}
	if v := os.Getenv("DSTWEB_DSTASK_AUTOUPDATE"); v != "" {
		if v == "1" || strings.EqualFold(v, "true") {
			cfg.DstaskAutoUpdate = true
		} else if v == "0" || strings.EqualFold(v, "false") {
			cfg.DstaskAutoUpdate = false
		}
	}
	if n, err := strconv.Atoi(os.Getenv("DSTWEB_TIME_WARN_HOURS")); err == nil && n >= 0 {
		cfg.TimeWarnHours = n
	}
	if v := os.Getenv("DSTWEB_UPDATE_CHECK"); v != "" {
		if v == "1" || strings.EqualFold(v, "true") {
			cfg.UpdateCheck = true
		} else if v == "0" || strings.EqualFold(v, "false") {
			cfg.UpdateCheck = false
		}
	}
	if v := os.Getenv("DSTWEB_GIT_AUTOSYNC"); v != "" {
		if v == "1" || strings.EqualFold(v, "true") {
			cfg.AutoSync = true
		} else if v == "0" || strings.EqualFold(v, "false") {
			cfg.AutoSync = false
		}
	}
}

// ResolveHomeForUsername bestimmt das HOME für dstask anhand der Repo-Konfiguration.
// Erwartet, dass Repos[username] entweder auf ~/.dstask oder auf das Home-Verzeichnis zeigt.
func ResolveHomeForUsername(cfg *Config, username string) (string, bool) {
	p, ok := cfg.Repos[username]
	if !ok || p == "" {
		return "", false
	}

	// Expand ~ und Umgebungsvariablen
	p = expandUserPath(p)
	if runtime.GOOS == "windows" {
		p = expandPercent(p)
	}
	p = os.ExpandEnv(p)
	p = filepath.Clean(p)

	base := filepath.Base(p)
	if base == ".dstask" {
		return filepath.Dir(p), true
	}
	return p, true
}

// expandUserPath ersetzt führendes "~" durch das Home-Verzeichnis des aktuellen Prozesses.
// Unterstützt nur "~" (nicht "~user").
func expandUserPath(path string) string {
	if path == "" {
		return path
	}
	if strings.HasPrefix(path, "~") {
		// Nur direktes ~ oder ~/...
		if len(path) == 1 || path[1] == '/' || path[1] == '\\' {
			if home, err := os.UserHomeDir(); err == nil && home != "" {
				// Ersetze nur das führende ~
				return filepath.Join(home, strings.TrimPrefix(path, "~"))
			}
		}
	}
	return path
}

var percentVariable = regexp.MustCompile(`%[A-Za-z_][A-Za-z0-9_]*%`)

// expandPercent replaces variables in the notation of Windows, such as
// %USERPROFILE%. os.ExpandEnv only knows $USERPROFILE.
func expandPercent(path string) string {
	return percentVariable.ReplaceAllStringFunc(path, func(name string) string {
		if value, ok := os.LookupEnv(strings.Trim(name, "%")); ok {
			return value
		}
		return name
	})
}
