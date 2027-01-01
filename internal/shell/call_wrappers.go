package shell

import (
	"strings"
)

// environmentWrapper handles wrappers that load an environment or credentials
// and then run a command: direnv and the version managers, the AWS credential
// helpers, sudo, su and the Python environment runners.
// Every return inside the switch means the call is handled; falling out of it
// leaves the call to the code after the dispatch in call0.
func (a *analyzer) environmentWrapper(c *callCtx) (handled bool) {
	args, rest, bn, redirs, cmdSt, st, via, depth, in, record := c.args, c.rest, c.bn, c.redirs, c.cmdSt, c.st, c.via, c.depth, c.in, c.record
	handled = true
	switch bn {
	case "direnv", "mise", "rtx", "asdf", "devbox", "nix", "nix-shell", "sops":
		if cmd, script, ok := envRunner(bn, rest); ok {
			if script != nil {
				if !script.Resolved {
					a.problem(st, via, joinWords(args), bn+" runs a command line that cannot be resolved statically")
					return
				}
				a.source(script.Text, cmdSt.childState(), append(via, bn), depth+1)
				return
			}
			// The environment these runners load (.envrc, mise.toml [env],
			// devbox.json, a flake's shell hook) is not read here, so any of
			// the tier signals in it is unknown, not absent.
			es := cmdSt.clone()
			for _, k := range append(TierEnv[:len(TierEnv):len(TierEnv)], DatabaseEnv...) {
				if _, set := es.vars[k]; !set {
					es.vars[k] = value{}
					es.exported[k] = true
				}
			}
			if n := len(rest) - len(cmd); n >= 0 && movesDir(rest[:n]) {
				es.dir = "" // mise -C DIR, mise exec --cd DIR
			}
			a.call(cmd, redirs, es, st, append(via, bn), depth+1, in)
			return
		}
	case "dotenv", "dotenv-cli", "cross-env", "cross-env-shell", "npx", "bunx", "pnpx":
		name, r := bn, rest
		if bn == "npx" || bn == "bunx" || bn == "pnpx" {
			// npx dotenv -e .env.prod -- prisma ...: only the env loaders
			// are taken apart here; other packages are judged as npx calls.
			k := 0
			for k < len(r) && r[k].Resolved && strings.HasPrefix(r[k].Text, "-") {
				k++
			}
			if k >= len(r) || !r[k].Resolved {
				break
			}
			name = r[k].Text
			if j := strings.LastIndex(name, "@"); j > 0 {
				name = name[:j]
			}
			if !envLoaders[name] {
				break
			}
			r = r[k+1:]
		}
		es := cmdSt.clone()
		cmd, script, ok := a.envLoader(name, r, es, st)
		if !ok {
			break
		}
		if script != nil {
			if !script.Resolved {
				a.problem(st, via, joinWords(args), name+" runs a command line that cannot be resolved statically")
				return
			}
			a.source(script.Text, es.childState(), append(via, name), depth+1)
			return
		}
		a.call(cmd, redirs, es, st, append(via, name), depth+1, in)
		return
	case "aws-vault", "aws-okta", "gds", "saml2aws", "aws-sso", "doppler", "op", "chamber", "infisical", "dotenvx", "envchain", "aws-runas":
		if cmd, script, profile, ok := credentialWrapper(bn, rest); ok {
			// The wrapped command runs with the wrapper's credentials; the
			// profile or role it names is a tier signal like AWS_PROFILE.
			ws := cmdSt.clone()
			switch {
			case profile.Resolved && profile.Text != "":
				ws.vars["AWS_PROFILE"] = value{text: profile.Text, ok: true}
				ws.exported["AWS_PROFILE"] = true
			case profile.Text != "":
				// A profile that cannot be resolved is unknown, not absent.
				ws.vars["AWS_PROFILE"] = value{}
				ws.exported["AWS_PROFILE"] = true
			}
			if secretsRunners[bn] {
				// A secrets runner sets variables from a store the hook
				// cannot read, any of the tier signals among them.
				for _, k := range append(TierEnv[:len(TierEnv):len(TierEnv)], DatabaseEnv...) {
					if _, set := ws.vars[k]; !set {
						ws.vars[k] = value{}
						ws.exported[k] = true
					}
				}
			}
			if script != nil {
				if !script.Resolved {
					a.problem(st, via, joinWords(args), bn+" runs a command line that cannot be resolved statically")
					return
				}
				a.source(script.Text, ws.childState(), append(via, bn), depth+1)
				return
			}
			a.call(cmd, redirs, ws, st, append(via, bn), depth+1, in)
			return
		}
		// Not a shape it knows: the backstop still looks for a standalone
		// terraform, tofu or terragrunt argument.
		record()
		a.backstop(bn, rest, redirs, cmdSt, st, via, depth)
		return
	case "sudo", "doas":
		a.unwrap(c, func(o optReading) { a.sudo(c, o) })
		return
	case "su", "runuser":
		a.su(c)
		return
	case "conda", "mamba", "micromamba", "pixi", "uv", "poetry", "pipenv", "hatch", "pdm", "rye":
		// <tool> run [opts] command... runs the command in the environment.
		if cmd, dir, ok := envRun(rest); ok {
			es := cmdSt.clone()
			if dir != nil {
				if dir.Resolved {
					es.dir = a.dirAbs(es, dir.Text)
				} else {
					es.dir = ""
				}
			}
			a.call(cmd, redirs, es, st, append(via, bn+" run"), depth+1, in)
			return
		}
		// Options before "run" (poetry -C DIR run ...): the backstop still
		// finds a standalone engine, in a directory it no longer knows.
		record()
		a.backstop(bn, rest, redirs, cmdSt, st, via, depth)
		return
	}
	return false
}

// processWrapper handles wrappers that run a command with a changed process
// setting or inside another process: exec and command, nice, flock, repeat,
// timeout, env, watch, script, chroot and the terminal multiplexers.
// Every return inside the switch means the call is handled; falling out of it
// leaves the call to the code after the dispatch in call0.
func (a *analyzer) processWrapper(c *callCtx) (handled bool) {
	args, rest, bn, redirs, cmdSt, st, via, depth, in, record := c.args, c.rest, c.bn, c.redirs, c.cmdSt, c.st, c.via, c.depth, c.in, c.record
	handled = true
	switch bn {
	case "tmux", "screen":
		// A command a new session, window or pane runs: tmux new-session -d
		// 'cmd', split-window, respawn-pane, run-shell; screen -dmS NAME cmd.
		// It runs in the pane's directory (-c), else one not known.
		if cmd, dir, ok := multiplexerCommand(bn, rest); ok {
			child := st.childState()
			child.dir = ""
			if dir != nil {
				if dir.Resolved {
					child.dir = a.dirAbs(st, dir.Text)
				}
			}
			a.reparseIn(cmd, child, via, bn, depth)
			return
		}
		// Keys typed into another terminal run there: tmux send-keys -t PANE
		// 'cmd' Enter, screen -X stuff 'cmd\n'. The pane's directory is not
		// known.
		if text, ok, resolved := typedText(bn, rest); ok {
			if !resolved {
				a.problem(st, via, joinWords(args), bn+" types text into another terminal that cannot be resolved statically")
				return
			}
			child := st.childState()
			child.dir = ""
			a.source(text, child, append(via, bn+" send-keys"), depth+1)
			return
		}
	case "exec", "command", "builtin", "nohup", "time", "chronic", "unbuffer", "setsid", "caffeinate", "noglob", "nocorrect", "-":
		if bn == "command" || bn == "type" {
			// command's own options come before the command: -v and -V look a
			// name up, and a -v after the command is that command's option.
			for _, w := range rest {
				if w.Text == "-v" || w.Text == "-V" {
					return // lookup only
				}
				if !strings.HasPrefix(w.Text, "-") || w.Text == "--" {
					break
				}
			}
		}
		a.unwrap(c, func(o optReading) {
			a.call(o.rest, redirs, cmdSt, st, append(via, bn), depth+1, in)
		})
		return
	case "nice", "ionice", "stdbuf", "taskset", "timeout":
		skip := 0
		if bn == "taskset" || bn == "timeout" {
			skip = 1 // the CPU mask, the duration
		}
		a.unwrap(c, func(o optReading) {
			a.call(dropWords(o.rest, skip), redirs, cmdSt, st, append(via, bn), depth+1, in)
		})
		return
	case "flock":
		// flock [opts] FILE -c 'command line' | flock -c 'command line' FILE |
		// flock [opts] FILE command...
		line := func(w Word) { a.reparseIn([]Word{w}, cmdSt.childState(), via, "flock -c", depth) }
		a.unwrap(c, func(o optReading) {
			if v, ok := o.value("c"); ok {
				line(v)
				return
			}
			r := dropWords(o.rest, 1)
			if len(r) == 0 {
				return
			}
			if v, ok := strings.CutPrefix(r[0].Text, "--command="); ok {
				line(Word{Text: v, Resolved: r[0].Resolved, Prefix: v})
				return
			}
			if r[0].Text == "-c" || r[0].Text == "--command" {
				if len(r) > 1 {
					line(r[1])
				}
				return
			}
			a.call(r, redirs, cmdSt, st, append(via, bn), depth+1, in)
		})
		return
	case "repeat":
		// zsh: repeat N command... runs the command N times, a cd included.
		if len(rest) >= 2 {
			a.call(rest[1:], redirs, cmdSt, st, append(via, "repeat"), depth+1, in)
			return
		}
	case "env":
		a.env(rest, redirs, cmdSt, st, via, depth, in)
		return
	case "watch":
		a.unwrap(c, func(o optReading) {
			if o.has("x") {
				// -x starts the program itself, not sh -c.
				a.call(o.rest, redirs, cmdSt, st, append(via, bn), depth+1, in)
				return
			}
			a.reparse(o.rest, st, via, "watch", depth)
		})
		return
	case "script":
		// script [-q] [-c command] [file]: -c, which may follow the file,
		// takes the command.
		found := false
		readings, unclear := wrapperOptions[bn].readOptions(rest, true)
		if unclear {
			a.unclearOption(c)
		}
		for _, o := range readings {
			if v, ok := o.value("c"); ok {
				a.reparse([]Word{v}, st, via, "script -c", depth)
				found = true
			}
		}
		// BSD and macOS: script [-adkpqr] [-F pipe] [-t time] file command...
		// runs the trailing argv in a new pseudo-terminal. There -t takes the
		// next word and -c does not exist.
		if leading, _ := wrapperOptions[bn].readOptions(rest, false); leading[0].has("c") {
			return
		}
		bsd := skipFlags(rest, map[string]bool{"-F": true, "-t": true, "-T": true})
		if len(bsd) > 1 && !strings.HasPrefix(bsd[1].Text, "-") {
			child := cmdSt.childState()
			child.aliases = map[string]string{}
			a.call(bsd[1:], redirs, child, child, append(via, "script"), depth+1, in)
			return
		}
		if !found {
			record()
		}
		return
	case "nsenter", "unshare":
		// nsenter [options] [command ...] and unshare [options] [command
		// ...]: the trailing argv runs in other namespaces. With none, a
		// shell is started, which reads standard input.
		record()
		a.unwrap(c, func(o optReading) {
			ns := cmdSt
			if d, ok := o.value("w"); ok && bn == "unshare" {
				ns = a.startIn(cmdSt, d)
			}
			r := o.rest
			if len(r) == 0 {
				r = lits("sh")
			}
			a.call(r, redirs, ns, st, append(via, bn), depth+1, in)
		})
		return
	case "chroot":
		// chroot [options] newroot [command ...]; the trailing argv is a
		// command that runs inside the new root. Skip options and newroot.
		ran := false
		a.unwrap(c, func(o optReading) {
			if r := dropWords(o.rest, 1); len(r) > 0 {
				a.call(r, redirs, cmdSt, st, append(via, bn), depth+1, in)
				ran = true
			}
		})
		if !ran {
			record()
		}
		return
	}
	return false
}

// startIn is st with the directory dir, or none that is known when dir is not.
func (a *analyzer) startIn(st *state, dir Word) *state {
	s := st.clone()
	s.dir = ""
	if dir.Resolved {
		s.dir = a.dirAbs(st, dir.Text)
	}
	return s
}

// sudo follows sudo and doas: sudo [opts] [NAME=value...] command.
func (a *analyzer) sudo(c *callCtx, o optReading) {
	ss := c.cmdSt
	// sudo -D DIR runs the command in DIR (when sudoers allows it).
	if d, ok := o.value("D"); ok {
		ss = a.startIn(ss, d)
	}
	cmd := o.rest
	if c.bn == "sudo" && len(cmd) > 0 && assignment.MatchString(cmd[0].Text) {
		// Variables for the command, after which more options may follow.
		k, v, _ := strings.Cut(cmd[0].Text, "=")
		es := ss.clone()
		es.vars[k] = value{text: v, ok: cmd[0].Resolved}
		es.exported[k] = true
		next := *c
		next.rest, next.cmdSt = cmd[1:], es
		a.unwrap(&next, func(more optReading) {
			more.opts = append(append([]readOpt(nil), o.opts...), more.opts...)
			a.sudo(&next, more)
		})
		return
	}
	// sudo -s, sudo -i and doas -s with no command start a shell, which
	// reads its commands from standard input (echo 'terraform destroy' |
	// sudo -s). Without the option nothing runs.
	if len(cmd) == 0 && (o.has("s") || o.has("i")) {
		cmd = lits("sh")
	}
	a.call(cmd, c.redirs, ss, c.st, append(c.via, c.bn), c.depth+1, c.in)
}
