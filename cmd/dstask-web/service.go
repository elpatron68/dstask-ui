package main

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/elpatron68/dstask-ui/internal/config"
	"github.com/elpatron68/dstask-ui/internal/service"
	"golang.org/x/crypto/bcrypt"
	"golang.org/x/term"
)

const serviceUsage = `Usage: dstask-web service install|status|uninstall

  install    start dstask-web now and at every login; run it again to update
  status     show whether it is installed and running
  uninstall  end it and do not start it any more; program, settings and tasks stay
`

// serviceCommand runs "dstask-web service ..." and returns the exit code.
func serviceCommand(args []string, out io.Writer) int {
	if len(args) > 0 {
		switch args[len(args)-1] {
		case "help", "-h", "-help", "--help":
			fmt.Fprint(out, serviceUsage)
			return 0
		}
	}
	if len(args) != 1 {
		fmt.Fprint(out, serviceUsage)
		return 2
	}
	login := loginFromEnvironment()
	ignored := clearSettings()
	s, err := service.New()
	if err == nil {
		switch args[0] {
		case "install":
			err = installService(s, login, ignored, out)
		case "status":
			err = serviceStatus(s, out)
		case "uninstall":
			if err = s.Uninstall(); err == nil {
				fmt.Fprintf(out, "dstask-web has ended and no longer starts by itself.\nThe program is still here: %s\n", s.Program)
			}
		default:
			fmt.Fprint(out, serviceUsage)
			return 2
		}
	}
	if err != nil {
		fmt.Fprintln(out, "Error:", err)
		return 1
	}
	return 0
}

// clearSettings removes the variables of the app from the environment, because
// the service does not get them, and returns their names.
func clearSettings() []string {
	var names []string
	for _, v := range os.Environ() {
		if name, _, _ := strings.Cut(v, "="); strings.HasPrefix(name, "DSTWEB_") {
			names = append(names, name)
			os.Unsetenv(name)
		}
	}
	return names
}

// login is a user name and a password.
type login struct{ username, password string }

func loginFromEnvironment() login {
	return login{getenvDefault("DSTWEB_USER", "admin"), os.Getenv("DSTWEB_PASS")}
}

// askPassword reads a password from the terminal without showing it. It
// returns "" if there is no terminal.
func askPassword(prompt string, out io.Writer) (string, error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return "", nil
	}
	fmt.Fprint(out, prompt)
	password, err := term.ReadPassword(fd)
	fmt.Fprintln(out)
	return string(password), err
}

// saveLogin saves the first user in config.yaml, because the service does not
// get variables. The password comes from the environment, or the user enters it.
// It returns false if the user does not want a password of their own.
func saveLogin(l login, ask func(prompt string, out io.Writer) (string, error), out io.Writer) (bool, error) {
	source := "from DSTWEB_PASS "
	for attempt := 0; l.password == ""; attempt++ {
		if attempt == 3 {
			return false, errors.New("the passwords were different")
		}
		source = ""
		first, err := ask(fmt.Sprintf("New password for the user %s (Enter to keep the default): ", l.username), out)
		if err != nil || first == "" {
			return false, err
		}
		second, err := ask("Repeat it: ", out)
		if err != nil {
			return false, err
		}
		if first == second {
			l.password = first
		} else {
			fmt.Fprintln(out, "The passwords are different, please try again.")
		}
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(l.password), bcrypt.DefaultCost)
	if err != nil {
		return false, fmt.Errorf("this password cannot be used: %w", err)
	}
	if err := config.AddFirstUser(l.username, string(hash)); err != nil {
		return false, err
	}
	fmt.Fprintf(out, "The password %sof the user %s was saved as a hash in config.yaml.\n", source, l.username)
	return true, nil
}

func installService(s *service.Service, l login, ignored []string, out io.Writer) error {
	cfg, err := config.Load("")
	if err != nil {
		return err
	}
	if len(cfg.Users) == 0 {
		saved, err := saveLogin(l, askPassword, out)
		if err != nil {
			return err
		}
		if saved {
			if cfg, err = config.Load(""); err != nil {
				return err
			}
		}
	}
	addr := resolveListenAddress(cfg, "")
	defaultLogin := usesDefaultPassword(cfg, defaultPassword)
	if defaultLogin && !config.IsLocalAddress(addr) {
		return fmt.Errorf("dstask-web would not start on %s with the default password. Run the command in a terminal and enter your own", addr)
	}
	program, err := os.Executable()
	if err != nil {
		return err
	}
	if err := s.Prepare(); err != nil {
		return err
	}
	listener, err := listen(addr)
	if err != nil {
		return fmt.Errorf("%w. End it first, for example dstask-web in a terminal", err)
	}
	listener.Close()
	if err := s.Install(program); err != nil {
		return err
	}
	fmt.Fprintln(out, "Starting dstask-web ...")
	if !waitForApp(addr, time.Minute) {
		return fmt.Errorf("it is installed, but does not answer. Its messages: %s", s.Messages())
	}
	fmt.Fprintf(out, "dstask-web is running and starts at every login.\n  Address:  %s\n  Program:  %s\n  Messages: %s\n", appURL(addr), s.Program, s.Messages())
	if len(ignored) > 0 {
		fmt.Fprintf(out, "These variables do not apply to it, use config.yaml instead: %s\n", strings.Join(ignored, ", "))
	}
	if defaultLogin {
		fmt.Fprintln(out, "Log in as admin with the password admin. To change it, run \"service install\" again in a terminal.")
	}
	return nil
}

func serviceStatus(s *service.Service, out io.Writer) error {
	installed, err := s.Installed()
	if err != nil {
		return err
	}
	if !installed {
		fmt.Fprintln(out, "not installed")
		return nil
	}
	if !s.Running() {
		fmt.Fprintf(out, "installed, but not running\n  Messages: %s\n", s.Messages())
		return nil
	}
	cfg, err := config.Load("")
	if err != nil {
		return err
	}
	addr := resolveListenAddress(cfg, "")
	state := "running"
	if !waitForApp(addr, 0) {
		state = "running, but it does not answer"
	}
	fmt.Fprintf(out, "%s\n  Address:  %s\n  Program:  %s\n  Messages: %s\n", state, appURL(addr), s.Program, s.Messages())
	return nil
}

// appURL returns the address of the app for this computer.
func appURL(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "http://" + addr + "/"
	}
	if ip := net.ParseIP(host); host == "" || ip != nil && ip.IsUnspecified() {
		host = "localhost"
	}
	return "http://" + net.JoinHostPort(host, port) + "/"
}

// waitForApp reports whether the app answers within the given time.
func waitForApp(addr string, limit time.Duration) bool {
	client := http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{}} // without a proxy
	for end := time.Now().Add(limit); ; time.Sleep(500 * time.Millisecond) {
		if res, err := client.Get(appURL(addr) + "healthz"); err == nil {
			res.Body.Close()
			if res.StatusCode == http.StatusOK {
				return true
			}
		}
		if !time.Now().Before(end) {
			return false
		}
	}
}
