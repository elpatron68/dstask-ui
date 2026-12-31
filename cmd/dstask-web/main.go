package main

import (
	"context"
	"flag"
	stdlog "log"
	"net/http"
	"os"
	"path/filepath"

	"github.com/elpatron68/dstask-ui/internal/auth"
	"github.com/elpatron68/dstask-ui/internal/config"
	"github.com/elpatron68/dstask-ui/internal/dstask"
	applog "github.com/elpatron68/dstask-ui/internal/log"
	"github.com/elpatron68/dstask-ui/internal/music"
	"github.com/elpatron68/dstask-ui/internal/server"
	"github.com/elpatron68/dstask-ui/internal/service"
	"github.com/elpatron68/dstask-ui/internal/source"
)

func main() {
	// Called by Git during a sync, see dstask.Runner.Sync
	if len(os.Args) == 5 && os.Args[1] == dstask.MergeStationsCommand {
		if err := music.MergeFiles(os.Args[2], os.Args[3], os.Args[4]); err != nil {
			stdlog.Fatalf("merging radio stations failed: %v", err)
		}
		return
	}

	if len(os.Args) > 1 && os.Args[1] == "service" {
		os.Exit(serviceCommand(os.Args[2:], os.Stdout))
	}

	listenFlag := flag.String("listen", "", "override listen address (e.g. 127.0.0.1:3000, or :8080 for all networks)")
	logFlag := flag.String("log", "", "write messages to this file instead of the terminal")
	flag.Parse()
	if *logFlag != "" {
		// Replaced at each start, so that it does not grow without limit
		f, err := os.Create(*logFlag)
		if err != nil {
			stdlog.Fatalf("cannot write messages: %v", err)
		}
		stdlog.SetOutput(f)
	}

	username := getenvDefault("DSTWEB_USER", "admin")
	password := getenvDefault("DSTWEB_PASS", defaultPassword)

	// Config laden aus <HOME>/.dstask-ui/config.yaml; wenn fehlend, wird sie mit Defaults erzeugt
	cfg, err := config.Load("")
	if err != nil {
		stdlog.Fatalf("config error: %v", err)
	}

	listenAddr := resolveListenAddress(cfg, *listenFlag)

	// Init logging
	applog.InitFromEnvFallback(cfg.Logging.Level)

	sessionKey, err := config.SessionKey()
	if err != nil {
		applog.Warnf("phones must log in again after each restart: %v", err)
	}
	userStore := auth.NewInMemoryUserStore()
	userStore.Salt = sessionKey
	// Benutzer aus Datei
	for _, u := range cfg.Users {
		if u.Username == "" || u.PasswordHash == "" {
			continue
		}
		if err := userStore.AddUserHash(u.Username, []byte(u.PasswordHash)); err != nil {
			stdlog.Fatalf("invalid user in config: %v", err)
		}
	}
	// Fallback-User aus ENV, wenn keiner definiert
	if len(cfg.Users) == 0 {
		if err := userStore.AddUserPlain(username, password); err != nil {
			stdlog.Fatalf("failed to add default user: %v", err)
		}
	}

	if !config.IsLocalAddress(listenAddr) && usesDefaultPassword(cfg, password) {
		stdlog.Fatalf("refusing to listen on %s: anyone in your network could log in with the default password. "+
			"Set your own with DSTWEB_PASS or a user in config.yaml, or make the app available on this computer only with -listen %s",
			listenAddr, config.DefaultListen)
	}

	// Before the startup checks, which may create a repository or install dstask
	listener, err := listen(listenAddr)
	if err != nil {
		stdlog.Fatalf("cannot listen on %s: %v (choose another address with -listen, e.g. -listen 127.0.0.1:3000)", listenAddr, err)
	}

	// Startup-Checks: dstask-Binary + Repo(s)
	usernames := make([]string, 0, len(cfg.Repos))
	for uname := range cfg.Repos {
		usernames = append(usernames, uname)
	}
	// Wenn keine Repos konfiguriert, verwende den konfigurierten/an Umgebungsvariablen hängenden Login-Nutzer,
	// damit zumindest das Repo im Prozess-HOME initialisiert wird.
	if len(usernames) == 0 {
		usernames = append(usernames, username)
	}
	if err := dstask.EnsureReady(cfg, usernames); err != nil {
		stdlog.Fatalf("startup check failed: %v", err)
	}

	srv := server.NewServerWithConfig(userStore, cfg)
	srv.ListenAddr = listener.Addr().String()
	if sessionKey != nil {
		srv.UseSessionKey(sessionKey)
	}
	if dir, err := config.DataDir(); err != nil {
		applog.Warnf("sources are not available: %v", err)
	} else {
		srv.UseDataDir(dir)
		go func() {
			source.LoadPlugins(filepath.Join(dir, "plugins"), cfg.Plugins)
			srv.RunSources()
		}()
	}

	if installed, err := service.New(); err == nil {
		srv.Installed = installed.IsCurrent()
	}
	go srv.RunUpdateCheck(context.Background())

	stdlog.Printf("dstask web UI listening on %s", listenAddr)
	if err := http.Serve(listener, srv.Handler()); err != nil {
		stdlog.Fatalf("server error: %v", err)
	}
}

func getenvDefault(key, def string) string {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	return v
}

func resolveListenAddress(cfg *config.Config, cli string) string {
	if cli != "" {
		return cli
	}
	if env := os.Getenv("DSTWEB_LISTEN"); env != "" {
		return env
	}
	if cfg != nil && cfg.Listen != "" {
		return cfg.Listen
	}
	return config.DefaultListen
}
