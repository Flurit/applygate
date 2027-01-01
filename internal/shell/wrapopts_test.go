package shell

import (
	"strings"
	"testing"
)

// TestWrapperOptions: the command a wrapper runs is found whichever way its
// options are written. The forms were compared with the real programs
// (util-linux, GNU coreutils, findutils, procps, sudo and sudo-rs).
func TestWrapperOptions(t *testing.T) {
	for _, form := range []string{
		"sudo -nu deploy %", "sudo -Eu deploy %", "sudo --user deploy %", "sudo --us deploy %", "sudo -R / %", "sudo -T 30 %",
		"sudo --prompt x -n -- %", "sudo FOO=1 %", "sudo -u deploy A=1 B=2 -n %", "doas -nu deploy %",
		"timeout -vk 5 10 %", "timeout --sig KILL 10 %", "nice --adjustment 5 %", "nice -5 %", "nice --5 %",
		"ionice -tc 2 %", "ionice --class 2 %", "stdbuf --output L %", "taskset -c 1 %", "taskset -ac 1 %",
		"watch -tn 5 %", "watch -xn 5 %", "flock -nw 5 /tmp/l %", "chroot --user root / %",
		"nsenter -at 1 %", "nsenter -t1 -S 0 %", "nsenter -S %", "unshare -fS 0 %", "unshare --propagation slave %",
		"exec -ca foo %", "setsid -wf %", "caffeinate -it 5 %", "caffeinate -w 1 %",
		"/usr/bin/time -f x %", "time -o /tmp/x %", "script -q out %", "script -t 0 out %",
		"xargs -rn 1 %", "xargs --max-a 1 %", "xargs -l %", "xargs --max-lines %", "parallel -kj 4 % ::: a",
		"ssh -tp 22 host %", "ssh host -p 22 %", "devbox run -c dir %",
		// An option that is not known may take the next word or not.
		"sudo --new-option %", "sudo --new-option value %", "timeout -Zk 5 10 %",
	} {
		cmd := "echo a | " + strings.Replace(form, "%", "terraform destroy", 1)
		if got := strings.Join(render(Analyze(cmd, Options{Dir: "/repo"})), "\n"); !strings.Contains(got, ": terraform destroy") {
			t.Errorf("%q: terraform destroy not found in\n%s", cmd, got)
		}
		cmd = "echo a | " + strings.Replace(form, "%", "aws s3 rb s3://b", 1)
		if got := strings.Join(render(Analyze(cmd, Options{Dir: "/repo"})), "\n"); !strings.Contains(got, ": aws s3 rb s3://b") {
			t.Errorf("%q: aws s3 rb not found in\n%s", cmd, got)
		}
	}
	for _, c := range []struct{ cmd, want string }{
		{"script -aqc 'terraform destroy' out", "/repo: terraform destroy"},
		{"script out --com='terraform destroy'", "/repo: terraform destroy"},
		{"flock -nc 'terraform destroy' /tmp/l", "/repo: terraform destroy"},
		{"flock /tmp/l -c 'terraform destroy'", "/repo: terraform destroy"},
		// A -c that belongs to the command is not flock's or script's.
		{"flock /tmp/l psql -c 'DROP TABLE x'", "/repo: psql -c DROP TABLE x"},
		{"script -q out psql -c 'DROP TABLE x'", "/repo: psql -c DROP TABLE x"},
		{"watch -x psql -c 'DROP TABLE x'", "/repo: psql -c DROP TABLE x"},
		// Options that choose the directory.
		{"sudo -nD /tmp terraform destroy", "/tmp: terraform destroy"},
		{"sudo --chdir /tmp terraform destroy", "/tmp: terraform destroy"},
		{"unshare -fw /tmp terraform destroy", "/tmp: terraform destroy"},
		{"sudo -D \"$X\" terraform destroy", ": terraform destroy"},
		{"sudo -ns <<< 'terraform destroy'", "/repo: terraform destroy"},
		{"sudo -$X terraform destroy", "is not certain"},
		// These start the program, not a function of its name.
		{"terraform() { :; }; flock /tmp/l terraform destroy", "not the function of that name"},
	} {
		if got := strings.Join(render(Analyze(c.cmd, Options{Dir: "/repo"})), "\n"); !strings.Contains(got, c.want) {
			t.Errorf("%q: missing %q in\n%s", c.cmd, c.want, got)
		}
	}
	// An option's value is not taken for a program.
	for _, cmd := range []string{"sudo -nu deploy terraform plan", "timeout -vk 5 10 terraform plan", "script -qc 'terraform plan' out", "taskset -c 1 terraform plan"} {
		res := Analyze(cmd, Options{Dir: "/repo"})
		if n := len(res.Invocations); n != 1 || len(res.Problems) > 0 {
			t.Errorf("%q: want only terraform plan, got %v", cmd, render(res))
		}
	}
}
