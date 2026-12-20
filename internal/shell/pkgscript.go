package shell

import (
	"encoding/json"
	"path/filepath"
	"strings"
)

// Package scripts: "npm run NAME", "pnpm NAME", "yarn NAME" and "bun run
// NAME" run the script NAME of the nearest package.json, a shell command
// line, in that package's directory. The analysis reads the script and
// follows it as it follows a makefile recipe, with the script's pre and post
// scripts, so "pnpm db:push" is judged by the drizzle-kit push it runs.
//
// Not followed (the runner is recorded and judged by the script's name, as
// before): a package.json that cannot be read or holds no such script, a
// workspace selection (npm -w, pnpm --filter or -r, yarn workspace, bun
// --filter), whose scripts are in other packages, and a script name that
// cannot be resolved.

// pkgBuiltins are the commands of each runner that are not script names:
// "pnpm install" installs even when package.json has an install script.
var pkgBuiltins = map[string]map[string]bool{
	"pnpm": toSet("install", "i", "add", "pkg", "remove", "rm", "un", "uninstall", "update", "up", "upgrade", "link", "ln", "unlink", "exec", "dlx", "create", "init", "publish", "pack", "audit", "outdated", "why", "list", "ls", "ll", "la", "store", "config", "c", "get", "set", "env", "patch", "patch-commit", "patch-remove", "rebuild", "rb", "prune", "import", "fetch", "deploy", "doctor", "setup", "server", "root", "bin", "licenses", "dedupe", "approve-builds", "self-update", "info", "view", "cache", "help", "version", "login", "logout", "whoami", "owner", "dist-tag", "catalog", "ignored-builds", "sbom", "cat-file", "cat-index", "find-hash", "recursive", "install-test", "it", "add-global", "x"),
	"yarn": toSet("install", "add", "remove", "upgrade", "up", "upgrade-interactive", "link", "unlink", "exec", "dlx", "create", "init", "publish", "pack", "npm", "audit", "outdated", "why", "list", "info", "config", "cache", "workspace", "workspaces", "plugin", "constraints", "set", "version", "versions", "explain", "search", "unplug", "global", "check", "autoclean", "generate-lock-entry", "import", "policies", "licenses", "login", "logout", "owner", "tag", "team", "help", "node", "rebuild", "stage", "patch", "patch-commit", "dedupe", "bin", "sdks", "self-update"),
	"bun":  toSet("install", "i", "add", "a", "remove", "rm", "update", "outdated", "link", "unlink", "pm", "build", "init", "create", "c", "upgrade", "publish", "patch", "patch-commit", "audit", "info", "why", "x", "exec", "repl", "test", "help", "completions", "discord", "feedback", "getcompletes"),
}

// pkgRunWords are the subcommands that run a named script; the script name
// follows them. npm's test, start, stop and restart run the script of that
// name and are handled as their own names.
var pkgRunWords = toSet("run", "run-script", "rum", "urn")

// pkgLifecycle are the commands that run the script of the same name.
var pkgLifecycle = toSet("test", "t", "tst", "start", "stop", "restart")

// pkgScript follows a package script. It returns false when the call is not
// a script it can follow, so the caller records the runner.
func (a *analyzer) pkgScript(args []Word, cmdSt, st *state, via []string, depth int) bool {
	runner := ProgName(args[0].Text)
	dir := cmdSt.dir
	if dir == "" {
		return false
	}
	setDir := func(d string) {
		if !filepath.IsAbs(d) {
			d = filepath.Join(dir, d)
		}
		dir = d
	}
	envFile := false
	rest := args[1:]
	i := 0
	// Global options before the subcommand or script name.
	for ; i < len(rest); i++ {
		w := rest[i]
		if !w.Resolved {
			return false
		}
		t := w.Text
		name, val, eq := strings.Cut(t, "=")
		switch {
		case !strings.HasPrefix(t, "-"):
			goto found
		case t == "-w" || t == "--workspace" || t == "-ws" || t == "--workspaces" || t == "-F" || t == "--filter" || t == "-r" || t == "--recursive" ||
			(eq && (name == "--workspace" || name == "--filter")):
			// pnpm -w (--workspace-root) runs the root package's scripts, which
			// is not the nearest package.json: not followed either.
			return false
		case t == "-C" || t == "--dir" || t == "--prefix" || t == "--cwd":
			if i+1 >= len(rest) || !rest[i+1].Resolved {
				return false
			}
			i++
			setDir(rest[i].Text)
		case eq && (name == "--dir" || name == "--prefix" || name == "--cwd"):
			setDir(val)
		case t == "--env-file" || eq && name == "--env-file":
			// bun loads the file into the script's environment.
			envFile = true
			if !eq {
				i++
			}
		case t == "--loglevel" || t == "--userconfig" || t == "--registry" || t == "--cache" || t == "--reporter" || t == "--workspace-concurrency":
			i++
		}
	}
	if runner == "yarn" && i == len(rest) {
		// A bare "yarn" installs.
		rest = append(rest[:len(rest):len(rest)], Word{Text: "install", Resolved: true})
		goto found
	}
	return false
found:
	sub := rest[i].Text
	install := false
	var script string
	var extra []Word
	switch {
	case pkgRunWords[sub] || (runner == "bun" && sub == "run"):
		// Options of run come before the name: --if-present, --silent.
		j := i + 1
		for j < len(rest) && strings.HasPrefix(rest[j].Text, "-") && rest[j].Text != "--" {
			if !rest[j].Resolved {
				return false
			}
			t := rest[j].Text
			name, val, eq := strings.Cut(t, "=")
			switch {
			case pkgElsewhere(t, name):
				return false
			case t == "-C" || t == "--dir" || t == "--prefix" || t == "--cwd":
				if j+1 >= len(rest) || !rest[j+1].Resolved {
					return false
				}
				j++
				setDir(rest[j].Text)
			case eq && (name == "--dir" || name == "--prefix" || name == "--cwd"):
				setDir(val)
			}
			j++
		}
		if j >= len(rest) || !rest[j].Resolved {
			return false
		}
		script, extra = rest[j].Text, rest[j+1:]
	case pkgLifecycle[sub] && !(runner == "bun" && sub != "start"):
		script = map[string]string{"t": "test", "tst": "test"}[sub]
		if script == "" {
			script = sub
		}
		extra = rest[i+1:]
	case runner != "npm" && !pkgBuiltins[runner][sub]:
		script, extra = sub, rest[i+1:]
	case pkgInstall(runner, sub, rest[i+1:]):
		// An install of the package itself runs its own lifecycle scripts.
		install = true
		extra = rest[i+1:]
	case pkgEdits(runner, sub, rest[i+1:]):
		// npm pkg set, npm set-script: package.json changes, so a script
		// read later in this command is not the one on disk.
		if runner == "npm" && !npmConfig(&extra, rest[i+1:], setDir) {
			return false
		}
		a.wrote(cmdSt, Word{Text: filepath.Join(dir, "package.json"), Resolved: true}, wroteFile)
		return false
	default:
		return false
	}
	// npm reads its own options anywhere before "--", so "npm run dev
	// --prefix=other" runs other's dev script, and none of them reach the
	// script.
	if runner == "npm" && !npmConfig(&extra, extra, setDir) {
		return false
	}
	// The nearest package.json at or above the directory.
	var pkgDir string
	var src []byte
	for d, n := dir, 0; n < 64; n++ {
		b, err := a.read(cmdSt, filepath.Join(d, "package.json"))
		if errorsIsWritten(err) {
			a.problem(st, via, joinWords(args), runner+" reads a package.json that "+err.Error())
			return true
		}
		if err == nil {
			pkgDir, src = d, b
			break
		}
		parent := filepath.Dir(d)
		if parent == d {
			return false
		}
		d = parent
	}
	if pkgDir == "" {
		return false
	}
	var pkg struct {
		Scripts map[string]string `json:"scripts"`
	}
	if json.Unmarshal(src, &pkg) != nil {
		return false
	}
	run := func(text, how string) {
		child := cmdSt.childState()
		child.dir = pkgDir
		if envFile {
			for _, k := range append(TierEnv[:len(TierEnv):len(TierEnv)], DatabaseEnv...) {
				child.vars[k] = value{}
				child.exported[k] = true
			}
		}
		a.source(text, child, append(via[:len(via):len(via)], how), depth+1)
	}
	if install {
		// The scripts are analyzed, and the install itself is recorded by the
		// caller as before.
		for _, n := range []string{"preinstall", "install", "postinstall", "prepublish", "preprepare", "prepare", "postprepare"} {
			if body, ok := pkg.Scripts[n]; ok {
				run(body, runner+" install ("+n+" script)")
			}
		}
		return false
	}
	body, ok := pkg.Scripts[script]
	if !ok {
		return false
	}
	// Arguments after the name go to the script's command; npm needs "--"
	// before them.
	if len(extra) > 0 && extra[0].Text == "--" {
		extra = extra[1:]
	}
	for _, w := range extra {
		if !w.Resolved {
			a.unbounded(st, via, joinWords(args), "an argument passed to the "+runner+" script "+script+" cannot be resolved statically")
			return true
		}
		body += " " + shellQuote(w.Text)
	}
	how := runner + " run " + script
	// Pre and post scripts run around it (npm, yarn classic and bun do;
	// pnpm does when enable-pre-post-scripts is set). Following them where
	// the runner would not only adds checks.
	if pre, ok := pkg.Scripts["pre"+script]; ok {
		run(pre, how+" (pre"+script+" script)")
	}
	run(body, how)
	if post, ok := pkg.Scripts["post"+script]; ok {
		run(post, how+" (post"+script+" script)")
	}
	// The runner is recorded too, marked as followed: a script whose name
	// looks destructive keeps the ask its name gives, whatever its body.
	return false
}

// pkgElsewhere reports whether a runner option makes it run scripts other
// than the nearest package.json's, or run them in another way: a workspace
// selection, yarn's top-level (-T) or binaries-only (-B) run, a script shell.
func pkgElsewhere(t, name string) bool {
	switch t {
	case "-w", "--workspace", "-ws", "--workspaces", "-F", "--filter", "-r", "--recursive",
		"-T", "--top-level", "-B", "--binaries-only", "--script-shell":
		return true
	}
	switch name {
	case "--workspace", "--filter", "--script-shell":
		return true
	}
	return false
}

// npmValueOptions are npm options whose value is the next word.
var npmValueOptions = toSet("-C", "--prefix", "--loglevel", "--userconfig", "--registry", "--cache", "--tag", "--omit", "--include", "--install-strategy")

// npmConfig applies npm's own options in words (up to "--"): a directory
// option moves dir, and the rest are left out of what reaches the script.
// It returns false for an option that sends npm elsewhere or a word it
// cannot resolve.
func npmConfig(out *[]Word, words []Word, setDir func(string)) bool {
	var kept []Word
	for k := 0; k < len(words); k++ {
		w := words[k]
		if w.Text == "--" && w.Resolved {
			kept = append(kept, words[k:]...)
			break
		}
		if !w.Resolved {
			if strings.HasPrefix(w.Text, "-") {
				return false
			}
			kept = append(kept, w)
			continue
		}
		t := w.Text
		if !strings.HasPrefix(t, "-") || t == "-" {
			kept = append(kept, w)
			continue
		}
		name, val, eq := strings.Cut(t, "=")
		switch {
		case pkgElsewhere(t, name):
			return false
		case eq && name == "--prefix":
			setDir(val)
		case t == "-C" || t == "--prefix":
			if k+1 >= len(words) || !words[k+1].Resolved {
				return false
			}
			k++
			setDir(words[k].Text)
		case !eq && npmValueOptions[t]:
			k++
		}
	}
	*out = kept
	return true
}

// pkgEdits reports whether a subcommand rewrites package.json: npm and pnpm
// pkg set, delete and fix, and npm set-script.
func pkgEdits(runner, sub string, rest []Word) bool {
	if runner == "npm" && sub == "set-script" {
		return true
	}
	if sub != "pkg" || runner != "npm" && runner != "pnpm" {
		return false
	}
	for _, w := range rest {
		if !w.Resolved {
			return true
		}
		switch w.Text {
		case "get":
			return false
		case "set", "delete", "fix":
			return true
		}
	}
	return false
}

// pkgInstall reports whether a runner's subcommand installs into the
// package, which can run its own lifecycle scripts (npm install and ci, pnpm,
// yarn and bun install and add). It does not tell when a runner skips them,
// and following scripts that do not run only adds checks; --ignore-scripts
// turns them off.
func pkgInstall(runner, sub string, rest []Word) bool {
	switch sub {
	case "install", "i", "ci", "clean-install", "isntall", "add", "a":
	default:
		return false
	}
	if (sub == "ci" || sub == "clean-install") && runner != "npm" || sub == "a" && runner != "bun" {
		return false
	}
	for _, w := range rest {
		switch w.Text {
		case "--ignore-scripts", "-g", "--global", "--location=global":
			// A global install does not run this package's scripts.
			return false
		}
	}
	return true
}
