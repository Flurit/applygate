package classify

import (
	"testing"

	"github.com/Flurit/applygate/internal/shell"
)

func TestSelfChange(t *testing.T) {
	for _, c := range []struct {
		cmd  string
		want bool
	}{
		{`rm "$(which applygate)"`, true},
		{`A=$(command -v applygate); chmod -x "$A"`, true},
		{`which applygate | xargs rm -f`, true},
		{`pkill -9 -f 'applygate hook'`, true},
		{`killall applygate`, true},
		{`kill -9 $(pgrep applygate)`, true},
		{`which applygate`, false},
		{`which applygate && cp docs/a.md docs/b.md`, false},
		{`pgrep -fl applygate`, false},
		{`pkill -f 'node server.js'`, false},
		{`kill %1`, false},
		{`ls -la $(which applygate)`, false},
	} {
		r := shell.Analyze(c.cmd, shell.Options{Dir: "/repo", Env: map[string]string{"HOME": "/h"}, MaxDepth: 8})
		if got := SelfChange(r, c.cmd) != ""; got != c.want {
			t.Errorf("%s: self change %v, want %v", c.cmd, got, c.want)
		}
	}
}

func TestGlobOfOtherFiles(t *testing.T) {
	for p, want := range map[string]bool{"src/*.go": true, "docs/**/*.md": true, "*/*.json": false, "envs/*/*.tfstate": false,
		"*.tfstate.backup": false, "$D/*.go": false, "docs/*": false, "a.go": false, "*.b?k": false} {
		if got := globOfOtherFiles(p); got != want {
			t.Errorf("%s: %v, want %v", p, got, want)
		}
	}
}
