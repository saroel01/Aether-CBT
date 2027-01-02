package main

import (
	"flag"
	"io"
	"testing"
)

func TestReadinessCLI(t *testing.T) {
	for _, tc := range []struct {
		args []string
		ok   bool
	}{
		{nil, true},
		{[]string{"-scenario=lan-readiness", "-concurrency=1"}, true},
		{[]string{"-scenario=vps-readiness", "-concurrency=350", "-report-out=local.md", "-server-bin=server"}, true},
		{[]string{"-crafter=kemampuan", "-concurrency=40"}, true},
		{[]string{"-crafter=latihan"}, false},
		{[]string{"-scenario=all"}, false},
		{[]string{"-scenario=full-cycle"}, false},
		{[]string{"-e2e"}, false},
		{[]string{"-url=http://localhost"}, false},
		{[]string{"-db=local.db"}, false},
		{[]string{"-tenant=1"}, false},
		{[]string{"-mapel=1"}, false},
		{[]string{"-no-cleanup"}, false},
		{[]string{"-duration=5s"}, false},
		{[]string{"-concurrency=0"}, false},
		{[]string{"-concurrency=351"}, false},
		{[]string{"login"}, false},
	} {
		fs := flag.NewFlagSet("readiness", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		_, err := parseReadinessFlags(fs, tc.args)
		if (err == nil) != tc.ok {
			t.Errorf("%v: err=%v; expected valid=%v", tc.args, err, tc.ok)
		}
	}
}
