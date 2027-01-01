package main

import (
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/elpatron68/dstask-ui/internal/version"
)

const usage = `dstask-web ` + version.Version + ` - web interface for dstask

Usage:
  dstask-web [options]                          start the app
  dstask-web service install|status|uninstall   start it at every login
  dstask-web version                            show the version
  dstask-web help                               show this help

Options:
  -listen ADDRESS   e.g. 127.0.0.1:3000, or :8080 for all networks
  -log FILE         write messages to this file instead of the terminal

Settings: .dstask-ui/config.yaml in your home directory
More:     https://github.com/elpatron68/dstask-ui
`

// options are the options for starting the app.
type options struct{ listen, log string }

// parseArgs reads the command line. If start is false, the program ends with
// the exit code.
func parseArgs(args []string, out, errOut io.Writer) (opts options, start bool, code int) {
	fail := func(problem string) (options, bool, int) {
		fmt.Fprintf(errOut, "Error: %s\nRun \"dstask-web help\" for the commands and options.\n", problem)
		return options{}, false, 2
	}
	var showVersion bool
	flags := flag.NewFlagSet("dstask-web", flag.ContinueOnError)
	flags.SetOutput(io.Discard) // errors are shown below
	flags.StringVar(&opts.listen, "listen", "", "")
	flags.StringVar(&opts.log, "log", "", "")
	flags.BoolVar(&showVersion, "version", false, "")
	err := flags.Parse(args)
	command := flags.Arg(0)
	switch {
	case errors.Is(err, flag.ErrHelp) || err == nil && command == "help":
		fmt.Fprint(out, usage)
		return options{}, false, 0
	case err != nil:
		return fail(err.Error())
	case showVersion || command == "version":
		fmt.Fprintln(out, "dstask-web", version.Version)
		return options{}, false, 0
	case command == "service":
		return fail("options are not possible with \"service\"; use config.yaml for settings")
	case command != "":
		return fail(fmt.Sprintf("unknown command %q", command))
	}
	return opts, true, 0
}
