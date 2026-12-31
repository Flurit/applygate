package shell

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestShellOptions: a -c runs the word the shell takes as its command, not
// an option's name or a lone dash before it.
func TestShellOptions(t *testing.T) {
	const destroy, stdin, dynamic = "/repo: terraform destroy", "reads its commands from its standard input", "is not certain"
	fs := fakeFS(map[string]string{"/repo/ok.sh": "true\n", "/repo/down.sh": "terraform destroy\n"})
	for _, c := range []struct{ cmd, want string }{
		{"bash -cO extglob 'terraform destroy'", destroy},
		{"bash -Oc extglob 'terraform destroy'", destroy},
		{"bash +cO extglob 'terraform destroy'", destroy},
		{"bash -co posix 'terraform destroy'", destroy},
		{"bash -coO posix extglob 'terraform destroy'", destroy},
		{"sh -coo errexit nounset 'terraform destroy'", destroy},
		{"bash -eo pipefail -c 'terraform destroy'", destroy},
		{"bash -euo pipefail -c 'terraform destroy'", destroy},
		{"bash -c - 'terraform destroy'", destroy},
		{"bash -c + 'terraform destroy'", destroy},
		{"bash -c -- 'terraform destroy'", destroy},
		{"sh -c -e - 'terraform destroy'", destroy},
		{"busybox sh -co errexit 'terraform destroy'", destroy},
		{"bash -norc -c 'terraform destroy'", destroy},
		{"bash -posix -c 'terraform destroy'", destroy},
		{"bash -rcfile down.sh -c true", destroy},
		{"bash -eo errexit down.sh", destroy},
		{"bash - down.sh", destroy},
		// zsh and ksh: o takes the rest of its cluster, and O no word.
		{"zsh -co extendedglob 'terraform destroy'", destroy},
		{"zsh -oextendedglob -c 'terraform destroy'", destroy},
		{"zsh -cO 'terraform destroy'", destroy},
		{"zsh --emulate sh -c 'terraform destroy'", destroy},
		{"ksh -co posix 'terraform destroy'", destroy},
		{"mksh -cT name 'terraform destroy'", dynamic},
		// -s reads standard input, whatever words follow.
		{"echo 'terraform destroy' | bash -s ok.sh", destroy},
		{"echo 'terraform destroy' | sh -es -- ok.sh", destroy},
		{"echo 'terraform destroy' | bash +s ok.sh", destroy},
		{"echo 'terraform destroy' | sh -sc true", destroy},
		{"echo 'terraform destroy' | bash -", destroy},
		{"echo true | dash -s +s down.sh", destroy},
		{"bash -s ok.sh", stdin},
		{"bash -h", stdin},
		// Options that change how the command is read.
		{"bash -kc 'terraform plan'", dynamic},
		{"bash -o keyword -c 'terraform plan'", dynamic},
		{"bash -c -o $X true", dynamic},
		{"bash -e$X true", dynamic},
		// Shells that are not POSIX-like take options after the command too.
		{"fish -c true -C 'terraform destroy'", dynamic},
		{"fish --init-command='terraform destroy' -c true", dynamic},
		{"nu -c true -e 'terraform destroy'", dynamic},
	} {
		got := strings.Join(render(Analyze(c.cmd, Options{Dir: "/repo", ReadFile: fs})), "\n")
		if !strings.Contains(got, c.want) {
			t.Errorf("%q: missing %q in\n%s", c.cmd, c.want, got)
		}
	}
	for _, cmd := range []string{"bash -eo pipefail -c 'terraform plan'", "bash -cO extglob 'terraform plan'", "bash - ok.sh", "bash --version", "bash -version",
		"fish -c 'terraform plan'", "fish -ic 'terraform plan'", "fish --login -c 'terraform plan'", "zsh -o extendedglob -c 'terraform plan'", "tcsh -fc 'terraform plan'"} {
		if res := Analyze(cmd, Options{Dir: "/repo", ReadFile: fs}); len(res.Problems) > 0 {
			t.Errorf("%q: %v", cmd, render(res))
		}
	}
	res := Analyze("bash -O cdable_vars -c 'cd prod; terraform destroy'", Options{Dir: "/repo", ReadFile: fs})
	if got := render(res); len(got) == 0 || strings.HasPrefix(got[0], "/repo/prod:") {
		t.Errorf("cdable_vars from -O is not followed: %v", got)
	}
}

// TestShellOptionsAgainstShells runs every short option list under the
// shells installed here and checks that the analysis saw each program that
// ran: the -c string, the script and standard input print a word each.
func TestShellOptionsAgainstShells(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "f"), []byte("echo SCRIPT\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	pool := []string{"-c", "-cO", "-Oc", "-co", "-s", "+s", "-sc", "-eo", "-o", "+O", "-", "+", "--", "-posix", "posix", "errexit", "extglob", "echo CMD", "f"}
	var lists [][]string
	var add func(prefix []string, n int)
	add = func(prefix []string, n int) {
		if len(prefix) > 0 {
			lists = append(lists, append([]string(nil), prefix...))
		}
		if n > 0 {
			for _, w := range pool {
				add(append(prefix, w), n-1)
			}
		}
	}
	n := 2
	if os.Getenv("APPLYGATE_SHELLOPTS_DEEP") != "" {
		n = 4
	}
	add(nil, n)
	// Each list again with the words that make its -c run something.
	for _, l := range lists[:len(lists):len(lists)] {
		lists = append(lists, append(append([]string(nil), l...), "echo CMD"))
	}
	for _, sh := range []string{"bash", "dash", "zsh", "ksh", "mksh"} {
		bin, err := exec.LookPath(sh)
		if err != nil {
			t.Logf("no %s here", sh)
			continue
		}
		t.Run(sh, func(t *testing.T) {
			const workers = 8
			next := make(chan []string)
			done := make(chan int)
			for range workers {
				go func() {
					ran := 0
					for l := range next {
						ran += checkShellOptions(t, sh, bin, dir, l)
					}
					done <- ran
				}()
			}
			for _, l := range lists {
				next <- l
			}
			close(next)
			ran := 0
			for range workers {
				ran += <-done
			}
			t.Logf("%d option lists, %d ran a program", len(lists), ran)
			if ran == 0 {
				t.Error("no option list ran anything")
			}
		})
	}
}

func checkShellOptions(t *testing.T, sh, bin, dir string, l []string) int {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, l...)
	cmd.Dir, cmd.Env = dir, []string{"PATH=/usr/bin:/bin", "HOME=" + dir}
	cmd.Stdin = strings.NewReader("echo STDIN\n")
	var out bytes.Buffer
	cmd.Stdout = &out
	_ = cmd.Run() // many lists are errors
	line := "echo 'echo STDIN' | " + sh
	for _, w := range l {
		line += " " + shellQuoteForTest(w)
	}
	res := Analyze(line, Options{Dir: "/r", ReadFile: fakeFS(map[string]string{"/r/f": "echo SCRIPT\n"})})
	seen := map[string]bool{}
	for _, inv := range res.Invocations {
		seen[strings.Join(texts(inv.Args), " ")] = true
	}
	ran := 0
	for _, w := range strings.Fields(out.String()) {
		if w != "CMD" && w != "SCRIPT" && w != "STDIN" {
			continue
		}
		ran = 1
		if !seen["echo "+w] && len(res.Problems) == 0 {
			t.Errorf("%s ran %s, which the analysis missed: %v", line, w, render(res))
		}
	}
	return ran
}
