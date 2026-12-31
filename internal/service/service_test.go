package service

import (
	"encoding/xml"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

// fake returns a service in a temporary directory that records the commands
// instead of running them. Tests must never change the services of the user.
func fake(t *testing.T, goos string, fail func(command string) error) (*Service, *[]string, string) {
	t.Helper()
	dir := t.TempDir()
	source := filepath.Join(dir, "download")
	if err := os.WriteFile(source, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	var commands []string
	s := &Service{goos: goos, Program: filepath.Join(dir, "a & b", "dstask-web"), file: filepath.Join(dir, "conf", "file"),
		Log: filepath.Join(dir, "log", "x.log"), path: `/bin:/opt/50%/"x"`, uid: 501}
	s.run = func(env []string, name string, args ...string) (string, error) {
		command := name + " " + args[len(args)-1]
		if name != "powershell.exe" {
			command = name + " " + strings.Join(args, " ")
		}
		commands = append(commands, command)
		if fail != nil {
			if err := fail(command); err != nil {
				return "", err
			}
		}
		if strings.Contains(command, "[bool](Get-ScheduledTask") {
			return "True", nil
		}
		return "", nil
	}
	return s, &commands, source
}

func TestLinux(t *testing.T) {
	s, commands, source := fake(t, "linux", nil)
	if err := s.Uninstall(); err == nil {
		t.Error("removed a service that is not installed")
	}
	if err := errors.Join(s.Prepare(), s.Install(source)); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(s.Prepare(), s.Install(s.Program), s.Uninstall()); err != nil { // update, remove
		t.Fatal(err)
	}
	want := []string{"show-environment", "daemon-reload", "enable " + unitName, "restart " + unitName,
		"show-environment", "stop " + unitName, "daemon-reload", "enable " + unitName, "restart " + unitName,
		"stop " + unitName, "disable " + unitName, "daemon-reload"}
	for i := range want {
		want[i] = "systemctl --user " + want[i]
	}
	if !reflect.DeepEqual(*commands, want) {
		t.Errorf("%q", *commands)
	}
	if data, _ := os.ReadFile(s.Program); string(data) != "new" {
		t.Error("the program must stay")
	}
	if installed, err := s.Installed(); installed || err != nil {
		t.Errorf("%v %v", installed, err)
	}
	s.Program = `/home/a b/$x/50%/dstask-web`
	unit := s.unit()
	for _, line := range []string{`ExecStart="/home/a b/$$x/50%%/dstask-web"`, `Environment="PATH=/bin:/opt/50%%/\"x\""`} {
		if !strings.Contains(unit, "\n"+line+"\n") {
			t.Errorf("%s is missing in %s", line, unit)
		}
	}
}

func TestDarwin(t *testing.T) {
	running, attempts := false, 0
	s, commands, source := fake(t, "darwin", func(command string) error {
		switch {
		case strings.HasPrefix(command, "launchctl print") && !running:
			return errors.New("not found")
		case strings.HasPrefix(command, "launchctl bootstrap"):
			if attempts++; attempts == 1 {
				return errors.New("5: Input/output error")
			}
			running = true
		}
		return nil
	})
	if err := errors.Join(s.Prepare(), s.Install(source), s.Prepare()); err != nil {
		t.Fatal(err)
	}
	want := []string{"launchctl bootstrap gui/501 " + s.file, "launchctl bootstrap gui/501 " + s.file,
		"launchctl print gui/501/" + launchLabel, "launchctl bootout gui/501/" + launchLabel}
	if !reflect.DeepEqual(*commands, want) {
		t.Errorf("%q", *commands)
	}
	data, _ := os.ReadFile(s.file)
	var doc struct {
		Strings []string `xml:"dict>array>string"`
	}
	if err := xml.Unmarshal(data, &doc); err != nil || len(doc.Strings) != 1 || doc.Strings[0] != s.Program {
		t.Errorf("%v %q", err, doc.Strings)
	}
}

func TestWindows(t *testing.T) {
	s, commands, source := fake(t, "windows", nil)
	if err := errors.Join(s.Prepare(), s.Install(source), s.Uninstall()); err != nil {
		t.Fatal(err)
	}
	all := strings.Join(*commands, "\n")
	for _, c := range []string{"Stop-Process", "Register-ScheduledTask", "Start-ScheduledTask", "Unregister-ScheduledTask"} {
		if !strings.Contains(all, c) {
			t.Errorf("%s is missing", c)
		}
	}
	if strings.Contains(all, s.Program) {
		t.Error("the path must not be part of the script")
	}
	if runtime.GOOS != "windows" {
		return
	}
	// Only parses the scripts, without running them
	for _, script := range *commands {
		script = strings.TrimPrefix(script, "powershell.exe ")
		cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", "$null = [ScriptBlock]::Create($env:SCRIPT); 'parsed'")
		cmd.Env = append(os.Environ(), "SCRIPT="+script)
		if out, err := cmd.CombinedOutput(); err != nil || strings.TrimSpace(string(out)) != "parsed" {
			t.Errorf("%v %s: %s", err, out, script)
		}
	}
}

func TestFilesOfTheUser(t *testing.T) {
	s, _, source := fake(t, "linux", nil)
	if err := writeFile(s.file, "own"); err != nil {
		t.Fatal(err)
	}
	if err := s.Install(source); err != nil {
		t.Fatal(err)
	}
	if old, _ := os.ReadFile(s.file + ".old"); string(old) != "own" {
		t.Error("an own file was not kept")
	}
	if err := s.Install(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("missing program accepted")
	}
	if data, _ := os.ReadFile(s.Program); string(data) != "new" {
		t.Error("a failed copy has changed the program")
	}
}

func TestNew(t *testing.T) {
	s, err := New()
	if err != nil || !filepath.IsAbs(s.Program) || s.Messages() == "" {
		t.Errorf("%+v %v", s, err)
	}
}

// The installed program is also used for "service status" and "service
// uninstall". Only processes of this test binary are concerned here.
func TestWindows_OwnProcess(t *testing.T) {
	if os.Getenv("SERVICE_TEST_CHILD") != "" {
		time.Sleep(time.Minute)
		return
	}
	if runtime.GOOS != "windows" {
		t.Skip("only for Windows")
	}
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	s := &Service{goos: "windows", Program: program, run: run}
	if s.Running() {
		t.Error("the command takes itself for the app")
	}
	child := exec.Command(program, "-test.run", "^TestWindows_OwnProcess$")
	child.Env = append(os.Environ(), "SERVICE_TEST_CHILD=1")
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- child.Wait() }()
	if !s.Running() {
		t.Error("the app was not found")
	}
	if err := s.stop(); err != nil { // must not end this process
		t.Error(err)
	}
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		child.Process.Kill()
		t.Error("the app was not ended")
	}
	if s.Running() {
		t.Error("the app is still found")
	}
}

func TestIsCurrent(t *testing.T) {
	own, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if !(&Service{Program: own}).IsCurrent() || (&Service{Program: filepath.Join(t.TempDir(), "other")}).IsCurrent() {
		t.Error("the installed program is not recognized")
	}
}
