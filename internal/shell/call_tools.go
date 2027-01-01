package shell

import (
	"strings"
)

// toolRunner handles programs that run commands of their own or name what
// they will touch: git, scp and rsync, terragrunt, xargs, parallel, ssh, find,
// make and the container CLIs.
// Every return inside the switch means the call is handled; falling out of it
// leaves the call to the code after the dispatch in call0.
func (a *analyzer) toolRunner(c *callCtx) (handled bool) {
	args, rest, bn, redirs, cmdSt, st, via, depth, in, record := c.args, c.rest, c.bn, c.redirs, c.cmdSt, c.st, c.via, c.depth, c.in, c.record
	handled = true
	switch bn {
	case "git":
		a.git(rest, cmdSt, st, via, depth)
		record()
		return
	case "scp", "sftp", "rsync":
		a.sshOptions(bn, rest, cmdSt, via, depth)
		record()
		return
	case "terragrunt", "tg":
		// terragrunt exec [--] CMD ARGS...: CMD runs in the unit's directory.
		if len(rest) > 0 && rest[0].Text == "exec" {
			r := rest[1:]
			for len(r) > 0 && r[0].Resolved && strings.HasPrefix(r[0].Text, "-") && r[0].Text != "--" {
				r = r[1:]
			}
			if len(r) > 0 && r[0].Text == "--" {
				r = r[1:]
			}
			if len(r) > 0 {
				record()
				a.call(r, redirs, cmdSt, st, append(via, "terragrunt exec"), depth+1, in)
				return
			}
		}
	case "xargs":
		a.unwrap(c, func(o optReading) { a.xargs(o, redirs, cmdSt, st, via, depth, in) })
		return
	case "parallel":
		a.unwrap(c, func(o optReading) { a.parallel(rest, o, redirs, cmdSt, st, via, depth, in) })
		return
	case "ssh":
		a.sshOptions(bn, rest, cmdSt, via, depth)
		// ssh [opts] host [command...]: the remote command runs elsewhere,
		// but we still look at it so a remote terraform destroy is not hidden.
		a.unwrap(c, func(o optReading) {
			if len(o.rest) == 0 {
				return
			}
			host := o.rest[0]
			// More options may follow the host.
			after, unclear := wrapperOptions["ssh"].readOptions(o.rest[1:], false)
			if unclear {
				a.unclearOption(c)
			}
			for _, r := range after {
				if len(r.rest) > 0 {
					rs := st.childState()
					rs.dir = ""
					a.reparseIn(r.rest, rs, via, "ssh "+host.Text, depth)
				}
			}
		})
		record()
		return
	case "find", "fd":
		a.findExec(rest, redirs, cmdSt, st, via, depth)
		record()
		return
	case "make", "gmake":
		if a.make(args, cmdSt, st, via, depth) {
			return
		}
		record()
		return
	case "npm", "pnpm", "yarn", "bun":
		if a.pkgScript(args, cmdSt, st, via, depth) {
			return
		}
	case "docker", "podman", "nerdctl":
		a.container(args, redirs, cmdSt, st, via, depth, in)
		record()
		return
	}
	return false
}
