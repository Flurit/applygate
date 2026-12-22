package shell

import (
	"encoding/json"
	"maps"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// container follows the command docker, podman or nerdctl starts in a
// container, as far as it runs Terraform, OpenTofu or Terragrunt: named as the
// program, run by the image's own entrypoint, or inside a shell or a small
// wrapper (docker exec C sh -c '...', --entrypoint sh IMAGE -c '...').
func (a *analyzer) container(args []Word, redirs []Redir, cmdSt, st *state, via []string, depth int, in stdin) {
	// The subcommand: the first word that is not an option, and "container"
	// or "compose" are followed by theirs. Only run, create and exec start a
	// command in a container; the image of run and create is the first word
	// after the options that is not an option's value, and exec has a
	// container name instead. A later word that mentions terraform (a path in
	// the container) is not an image.
	sub, start := "", 0
	for i := 1; i < len(args); i++ {
		if strings.HasPrefix(args[i].Text, "-") {
			continue
		}
		if sub == "" && (args[i].Text == "container" || args[i].Text == "compose") {
			sub = args[i].Text
			continue
		}
		sub, start = args[i].Text, i+1
		break
	}
	switch sub {
	case "run", "create", "exec":
	default:
		return
	}
	at := -1
	for i := start; i < len(args); i++ {
		// An option's value (-e TF_DATA_DIR=..., -v ...:/terraform) is not
		// the image; an image name has no "=".
		t := args[i].Text
		if strings.HasPrefix(t, "-") {
			if containerTakesNext(t) {
				i++
			}
			continue
		}
		if strings.Contains(t, "=") {
			continue
		}
		at = i
		break
	}
	if at < 0 {
		return
	}
	opts, r := splitShortOpts(args[1:at]), args[at+1:]
	prog := args[0].Text
	label, engine := prog+" exec", ""
	if sub != "exec" {
		label, engine = prog+" image "+args[at].Text, imageEngine(args[at].Text)
		ep, set := entrypoint(opts)
		switch {
		case set:
			r = append(append([]Word(nil), ep...), r...)
		case engine != "" && (len(r) == 0 || !shells[base(r[0].Text)]):
			// The image's entrypoint is the engine. Some images have none, so
			// the engine's own name or a shell may come first.
			if len(r) > 0 && tfEngines[base(r[0].Text)] {
				r = r[1:]
			}
			r = append(lits(engine), r...)
		}
	}
	if len(r) == 0 || !r[0].Resolved {
		return
	}
	cs, toHost := a.containerState(opts, cmdSt)
	name := base(r[0].Text)
	if tfEngines[name] {
		a.call(append(r[:1:1], hostWords(r[1:], toHost)...), redirs, cs, cs, append(via, label), depth+1, stdin{})
		return
	}
	if !shells[name] && !containerWrappers[name] && !strings.Contains(r[0].Text, "/") {
		return
	}
	a.inContainer(r, cs, toHost, append(via, label+partlyFollowed), depth+1, in)
}

// partlyFollowed ends the Via label of a container command whose other
// programs were dropped: the call that started it is not marked as followed.
const partlyFollowed = " (in container)"

// containerWrappers start the command in their arguments and are common in
// containers. Other programs are not followed there.
var containerWrappers = toSet("env", "timeout", "sudo", "nohup", "nice", "busybox", "tini", "dumb-init", "gosu", "su-exec")

var engineWord = regexp.MustCompile(`(?i)\b(terraform|tofu|terragrunt)\b`)

// inContainer analyzes a command that a shell or a wrapper runs in a
// container and keeps what concerns Terraform. The rest (rm, a redirect, a
// program the analysis has no shape for) acts on the container's files, not
// the host's, so it is dropped, along with the writes it notes. The caller's
// invocation is not marked as followed, because of what is dropped.
func (a *analyzer) inContainer(r []Word, cs *state, toHost func(string) (string, bool), via []string, depth int, in stdin) {
	res, written, unknown := a.res, a.written, a.writtenUnknown
	a.res, a.written, a.writtenUnknown = &Result{}, maps.Clone(written), unknown
	cs.toHost = toHost
	a.call(r, nil, cs, cs, via, depth, in)
	sub := a.res
	a.res, a.written, a.writtenUnknown = res, written, unknown

	named := engineWord.MatchString(joinWords(r) + "\n" + in.text)
	for _, inv := range sub.Invocations {
		if len(inv.Args) == 0 {
			continue
		}
		if !inv.Args[0].Resolved {
			if !engineWord.MatchString(joinWords(inv.Args)) {
				continue
			}
		} else if !tfEngines[base(inv.Args[0].Text)] {
			continue
		}
		inv.Args = append(inv.Args[:1:1], hostWords(inv.Args[1:], toHost)...)
		inv.Redirs = nil
		a.res.Invocations = append(a.res.Invocations, inv)
	}
	for _, p := range sub.Problems {
		if engineWord.MatchString(p.Text) || p.AnyDir && named {
			a.res.Problems = append(a.res.Problems, p)
		}
	}
}

// imageEngine is the engine an image's name says it runs, or "".
func imageEngine(image string) string {
	img := strings.ToLower(image)
	switch {
	case strings.Contains(img, "terragrunt"):
		return "terragrunt"
	case strings.Contains(img, "opentofu") || strings.Contains(img, "/tofu"):
		return "tofu"
	case strings.Contains(img, "terraform"):
		return "terraform"
	}
	return ""
}

// entrypoint is the program --entrypoint sets, with podman's JSON list form
// read as its words. set is true for an empty one too, which clears the
// image's own. The last one given wins.
func entrypoint(opts []Word) (ep []Word, set bool) {
	for i := 0; i < len(opts); i++ {
		v, found := strings.CutPrefix(opts[i].Text, "--entrypoint=")
		w := Word{Text: v, Resolved: opts[i].Resolved, Prefix: v}
		if !found {
			if containerTakesNext(opts[i].Text) && i+1 < len(opts) {
				i++
				if opts[i-1].Text == "--entrypoint" {
					w, found = opts[i], true
				}
			}
			if !found {
				continue
			}
		}
		var list []string
		switch {
		case w.Resolved && w.Text == "":
			ep, set = nil, true
		case w.Resolved && strings.HasPrefix(w.Text, "[") && json.Unmarshal([]byte(w.Text), &list) == nil:
			ep, set = lits(list...), true
		case w.Resolved:
			ep, set = []Word{w}, true
		default:
			// Not known: the image's own entrypoint is assumed.
			ep, set = nil, false
		}
	}
	return ep, set
}

// containerState is the state a container's command starts in: the host
// directory mounted at its working directory, and the variables -e sets.
// -e NAME passes the host's value (unknown here), and --env-file sets what a
// file says, any tier signal among them.
func (a *analyzer) containerState(opts []Word, cmdSt *state) (*state, func(string) (string, bool)) {
	cs := cmdSt.clone()
	dir, toHost := a.containerDir(opts, cmdSt)
	cs.dir = dir
	// The host shell's functions and aliases do not exist in the container.
	cs.funcs, cs.aliases, cs.hashed = map[string]*syntax.Stmt{}, map[string]string{}, nil
	for k := 0; k < len(opts); k++ {
		t := opts[k].Text
		f, v, eq := strings.Cut(t, "=")
		switch f {
		case "-e", "--env":
			var e Word
			if eq {
				e = Word{Text: v, Resolved: opts[k].Resolved}
			} else if k+1 < len(opts) {
				k++
				e = opts[k]
			}
			name, val, has := strings.Cut(e.Text, "=")
			switch {
			case name == "":
			case !e.Resolved || !has:
				cs.vars[name] = value{}
			default:
				if hp, ok := toHost(val); ok {
					val = hp
				} else if strings.HasPrefix(val, "/") {
					cs.vars[name] = value{}
					cs.exported[name] = true
					continue
				}
				cs.vars[name] = value{text: val, ok: true}
			}
			cs.exported[name] = true
		case "--env-file":
			if !eq {
				k++
			}
			for _, n := range append(TierEnv[:len(TierEnv):len(TierEnv)], DatabaseEnv...) {
				cs.vars[n] = value{}
				cs.exported[n] = true
			}
		}
	}
	return cs, toHost
}

// hostWords maps the absolute paths in a container command's arguments: those
// under a mount are the host paths it maps, others are not on the host.
func hostWords(r []Word, toHost func(string) (string, bool)) []Word {
	r = append([]Word(nil), r...)
	for k, x := range r {
		name, val, eq := strings.Cut(x.Text, "=")
		p := x.Text
		if eq && strings.HasPrefix(name, "-") {
			p = val
		}
		if !x.Resolved || !strings.HasPrefix(p, "/") {
			continue
		}
		if hp, ok := toHost(p); ok {
			if eq && strings.HasPrefix(name, "-") {
				r[k] = Word{Text: name + "=" + hp, Resolved: true, Prefix: name + "=" + hp}
			} else {
				r[k] = Word{Text: hp, Resolved: true, Prefix: hp}
			}
		} else {
			r[k] = Word{Text: strings.TrimSuffix(x.Text, p), Prefix: strings.TrimSuffix(x.Text, p)}
		}
	}
	return r
}

// containerTakesNext reports whether an option takes the next word as its
// value: a long or short one of containerValued, or a cluster of flags that
// ends in such a short one (-itw DIR).
func containerTakesNext(t string) bool {
	if strings.Contains(t, "=") {
		return false
	}
	if !strings.HasPrefix(t, "--") && len(t) > 2 {
		rest := strings.TrimLeft(t[1:], "itdqP")
		return len(rest) == 1 && containerValued["-"+rest]
	}
	return containerValued[t]
}

// splitShortOpts rewrites a short option glued to its value, alone or at the
// end of a cluster of flags (-eNAME=val, -ieNAME=val, -w/dir, -vSRC:DST), into
// the option and its value as two words, the way the program reads them.
func splitShortOpts(opts []Word) []Word {
	const flags, valued = "itdqPD", "evwupl"
	var out []Word
	for _, w := range opts {
		t := w.Text
		if len(t) < 3 || t[0] != '-' || t[1] == '-' {
			out = append(out, w)
			continue
		}
		k := 1
		for k < len(t) && strings.IndexByte(flags, t[k]) >= 0 {
			k++
		}
		if k >= len(t) || strings.IndexByte(valued, t[k]) < 0 {
			out = append(out, w)
			continue
		}
		for _, f := range t[1:k] {
			out = append(out, Word{Text: "-" + string(f), Resolved: true, Prefix: "-" + string(f)})
		}
		out = append(out, Word{Text: "-" + string(t[k]), Resolved: true, Prefix: "-" + string(t[k])})
		if rest := t[k+1:]; rest != "" {
			out = append(out, Word{Text: rest, Resolved: w.Resolved, Prefix: rest})
		}
	}
	return out
}

// containerDir is the host directory a container's command runs in: the
// mount source under its working directory (-v SRC:DST -w DST/sub), or ""
// (unknown) when that cannot be followed. Without both a mount and a
// working directory the command runs in the image's own directory, which is
// not the host's either.
func (a *analyzer) containerDir(opts []Word, cmdSt *state) (string, func(string) (string, bool)) {
	type mount struct{ src, dst string }
	var mounts []mount
	wd, ok := "", true
	val := func(i int, name string) (string, int) {
		t := opts[i].Text
		if v, found := strings.CutPrefix(t, name+"="); found {
			ok = ok && opts[i].Resolved
			return v, i
		}
		if i+1 < len(opts) {
			ok = ok && opts[i+1].Resolved
			return opts[i+1].Text, i + 1
		}
		return "", i
	}
	for i := 0; i < len(opts); i++ {
		t := opts[i].Text
		f, _, _ := strings.Cut(t, "=")
		switch f {
		case "-v", "--volume":
			v, j := val(i, f)
			i = j
			src, dst, found := strings.Cut(v, ":")
			if found {
				dst, _, _ = strings.Cut(dst, ":")
				mounts = append(mounts, mount{src, dst})
			}
		case "--mount":
			v, j := val(i, f)
			i = j
			var m mount
			for _, kv := range strings.Split(v, ",") {
				k, x, _ := strings.Cut(kv, "=")
				switch k {
				case "src", "source":
					m.src = x
				case "dst", "destination", "target":
					m.dst = x
				}
			}
			mounts = append(mounts, m)
		case "-w", "--workdir":
			wd, i = val(i, f)
		}
	}
	toHost := func(p string) (string, bool) {
		if !ok {
			return "", false
		}
		best := -1
		for k, m := range mounts {
			if m.src == "" || m.dst == "" {
				continue
			}
			if p == m.dst || strings.HasPrefix(p, strings.TrimSuffix(m.dst, "/")+"/") {
				if best < 0 || len(m.dst) > len(mounts[best].dst) {
					best = k
				}
			}
		}
		if best < 0 {
			return "", false
		}
		m := mounts[best]
		rel := strings.TrimPrefix(strings.TrimPrefix(p, m.dst), "/")
		return a.abs(cmdSt, filepath.Join(m.src, rel)), true
	}
	if !ok || wd == "" || !path.IsAbs(wd) {
		return "", toHost
	}
	d, _ := toHost(wd)
	return d, toHost
}

// containerValued are docker's and podman's run options that take the next
// word as their value.
var containerValued = toSet("-e", "--env", "--env-file", "-v", "--volume", "--mount", "-w", "--workdir", "--name", "-p",
	"--publish", "--network", "--net", "--entrypoint", "-u", "--user", "--platform", "-l", "--label", "--label-file",
	"-h", "--hostname", "--add-host", "--dns", "--cap-add", "--cap-drop", "--device", "-m", "--memory", "--cpus",
	"--pull", "--restart", "--log-driver", "--log-opt", "--tmpfs", "--ulimit", "--security-opt", "--volumes-from",
	"--secret", "--ssh", "--userns", "--pid", "--ipc", "--uts", "--cgroupns", "--runtime", "-a", "--attach", "--cidfile",
	"--annotation", "--blkio-weight", "--cgroup-parent", "-c", "--cpu-shares", "--cpu-period", "--cpu-quota", "--cpuset-cpus",
	"--cpuset-mems", "--detach-keys", "--device-cgroup-rule", "--dns-option", "--dns-search", "--domainname", "--expose", "--gpus",
	"--group-add", "--health-cmd", "--health-interval", "--health-retries", "--health-start-period", "--health-timeout", "--ip",
	"--ip6", "--isolation", "--link", "--mac-address", "--memory-reservation", "--memory-swap", "--memory-swappiness",
	"--network-alias", "--oom-score-adj", "--pids-limit", "--shm-size", "--stop-signal", "--stop-timeout", "--storage-opt",
	"--sysctl", "--volume-driver")
