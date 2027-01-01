package shell

import (
	"strings"
	"testing"
)

// TestSuOptions: what su and runuser start, whichever way their options are
// written. The forms were compared with util-linux 2.38.1.
func TestSuOptions(t *testing.T) {
	const destroy, home, stdin, unclear = "/repo: terraform destroy", ": terraform destroy", "reads its commands from its standard input", "is not certain"
	fs := fakeFS(map[string]string{"/repo/down.sh": "terraform destroy\n"})
	for _, c := range []struct{ cmd, want string }{
		{"su root -c 'terraform destroy'", destroy},
		{"su -c'terraform destroy' root", destroy},
		{"su -mc 'terraform destroy'", destroy},
		{"su --comm 'terraform destroy'", destroy},
		{"su --session-command='terraform destroy'", destroy},
		{"su -g -c -c 'terraform destroy'", destroy},
		{"su -groot -c 'terraform destroy'", destroy},
		{"su -s /bin/bash root -c 'terraform destroy'", destroy},
		// The last -c wins on Linux, the first after the user elsewhere.
		{"su -c true -c 'terraform destroy'", destroy},
		{"su -c 'terraform destroy' -c true", destroy},
		// The words after the user go to the shell.
		{"su root -- -c 'terraform destroy'", destroy},
		{"su root down.sh", destroy},
		{"su root -c 'eval \"$1\"' sh 'terraform destroy'", destroy},
		{"su -s /usr/bin/terraform root destroy", "/repo: /usr/bin/terraform destroy"},
		// A login shell starts in a directory that is not known.
		{"su -lc 'terraform destroy'", home},
		{"su - root -c 'terraform destroy'", home},
		{"su -c 'terraform destroy' --login", home},
		// runuser -u runs a command with no shell.
		{"runuser -u deploy -- terraform destroy", destroy},
		{"runuser --user=deploy terraform destroy", destroy},
		{"runuser terraform -u deploy destroy", destroy},
		{"runuser -l deploy -c 'terraform destroy'", home},
		// Nothing of the calling shell is seen by what su starts.
		{"sh() { :; }; su -c 'terraform destroy'", destroy},
		{"terraform() { :; }; runuser -u deploy terraform destroy", destroy},
		{"su root", stdin},
		{"su -", stdin},
		{"su -g -c root", stdin},
		{"su -$X root", unclear},
		{"su -c \"$X\"", "cannot be resolved statically"},
	} {
		got := render(Analyze(c.cmd, Options{Dir: "/repo", ReadFile: fs}))
		if !strings.Contains(strings.Join(got, "\n"), c.want) {
			t.Errorf("%q: missing %q in\n%s", c.cmd, c.want, strings.Join(got, "\n"))
		}
		if c.want == home && strings.Contains(strings.Join(got, "\n"), destroy) {
			t.Errorf("%q: a login shell is taken to start in the current directory: %v", c.cmd, got)
		}
	}
	for _, cmd := range []string{"su root -c 'terraform plan'", "su -s /bin/sh -mc 'terraform plan' root", "runuser -u deploy -- terraform plan"} {
		if res := Analyze(cmd, Options{Dir: "/repo", ReadFile: fs}); len(res.Problems) > 0 {
			t.Errorf("%q: %v", cmd, render(res))
		}
	}
	// A cd inside su does not move the shell that called it.
	got := strings.Join(render(Analyze("su -c 'cd /tmp'; terraform destroy", Options{Dir: "/repo", ReadFile: fs})), "\n")
	if !strings.Contains(got, destroy) {
		t.Errorf("a cd in su moved the caller: %s", got)
	}
}
