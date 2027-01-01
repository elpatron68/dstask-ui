package main

import (
	"flag"
	"strings"
	"testing"

	"github.com/elpatron68/dstask-ui/internal/version"
)

func TestParseArgs(t *testing.T) {
	for _, c := range []struct {
		args        string
		opts        options
		start       bool
		code        int
		out, errOut string // start of the output
	}{
		{"", options{}, true, 0, "", ""},
		{"-listen :1 --log=x.log", options{":1", "x.log"}, true, 0, "", ""},
		{"-h", options{}, false, 0, usage, ""},
		{"--help", options{}, false, 0, usage, ""},
		{"help", options{}, false, 0, usage, ""},
		{"-listen :1 -h", options{}, false, 0, usage, ""},
		{"version", options{}, false, 0, "dstask-web " + version.Version + "\n", ""},
		{"-version", options{}, false, 0, "dstask-web " + version.Version + "\n", ""},
		{"--version", options{}, false, 0, "dstask-web " + version.Version + "\n", ""},
		{"servcie install", options{}, false, 2, "", `Error: unknown command "servcie"`},
		{"-listen :1 service install", options{}, false, 2, "", `Error: options are not possible with "service"`},
		{"-x", options{}, false, 2, "", "Error: flag provided but not defined: -x"},
		{"-listen", options{}, false, 2, "", "Error: flag needs an argument: -listen"},
	} {
		var out, errOut strings.Builder
		opts, start, code := parseArgs(strings.Fields(c.args), &out, &errOut)
		if opts != c.opts || start != c.start || code != c.code {
			t.Errorf("%q: %+v %v %d", c.args, opts, start, code)
		}
		if !strings.HasPrefix(out.String(), c.out) || !strings.HasPrefix(errOut.String(), c.errOut) || (out.Len() > 0) != (c.out != "") || (errOut.Len() > 0) != (c.errOut != "") {
			t.Errorf("%q: %q %q", c.args, out.String(), errOut.String())
		}
	}
	if flag.CommandLine.Lookup("listen") != nil {
		t.Error("options must be in the help text, not in the global flags")
	}
}
