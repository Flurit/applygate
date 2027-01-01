package shell

// su follows su [opts] [-] [user [arg...]] and runuser, which also runs a
// command with no shell: runuser -u USER [--] command... Options may follow
// the user.
func (a *analyzer) su(c *callCtx) {
	spec := wrapperOptions[c.bn]
	if c.bn == "runuser" {
		// The command of -u keeps its own options.
		readings, unclear := spec.readOptions(c.rest, false)
		direct := false
		for _, o := range readings {
			if o.has("u") {
				a.startAs(c, o, o.rest)
				direct = true
			}
		}
		if direct {
			if unclear {
				a.unclearOption(c)
			}
			return
		}
	}
	readings, unclear := spec.readOptions(c.rest, true)
	if unclear {
		a.unclearOption(c)
	}
	for _, o := range readings {
		if c.bn == "runuser" && o.has("u") {
			a.startAs(c, o, o.rest)
			continue
		}
		if len(o.rest) > 0 && o.rest[0].Resolved && o.rest[0].Text == "-" {
			o.opts = append(o.opts, readOpt{name: "l"})
			o.rest = o.rest[1:]
		}
		shell, ok := o.value("s")
		if !ok {
			shell = lits("sh")[0]
		}
		// The shell gets the words after the user.
		args := dropWords(o.rest, 1)
		if !o.has("c") {
			// With none it reads standard input.
			c.record()
			a.startAs(c, o, append([]Word{shell}, args...))
			continue
		}
		// The last -c wins in util-linux. Where options end at the user's
		// name, as on macOS, the first after it does: each is judged.
		for _, opt := range o.opts {
			if opt.name == "c" {
				a.startAs(c, o, append([]Word{shell, lits("-c")[0], opt.val}, args...))
			}
		}
	}
}

// startAs runs what su starts: a program of its own, which sees none of this
// shell's functions and aliases, and whose cd does not come back.
func (a *analyzer) startAs(c *callCtx, o optReading, cmd []Word) {
	child := c.cmdSt.childState()
	child.aliases, child.hashed = map[string]string{}, map[string]Word{}
	if o.has("l") {
		child.dir = "" // the user's home
	}
	a.call(cmd, c.redirs, child, child, append(c.via, c.bn), c.depth+1, c.in)
}
