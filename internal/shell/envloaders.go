package shell

import (
	"strings"
)

// envLoaders run a command with variables from .env files or from
// KEY=VALUE arguments: dotenv-cli (dotenv -e FILE -- cmd) and cross-env
// (cross-env KEY=VALUE cmd). They are often started through npx.
var envLoaders = toSet("dotenv", "dotenv-cli", "cross-env", "cross-env-shell")

// envLoader sets in es the variables the loader gives its command and
// returns the command, or the command line for cross-env-shell. ok is false
// when the call does not run a command.
func (a *analyzer) envLoader(name string, rest []Word, es, st *state) (cmd []Word, script *Word, ok bool) {
	set := func(k string, v value) {
		es.vars[k] = v
		es.exported[k] = true
	}
	unknown := func() {
		for _, k := range append(TierEnv[:len(TierEnv):len(TierEnv)], DatabaseEnv...) {
			if _, ok := es.vars[k]; !ok {
				set(k, value{})
			}
		}
	}
	switch name {
	case "cross-env", "cross-env-shell":
		for i, w := range rest {
			k, v, eq := strings.Cut(w.Text, "=")
			if !eq || k == "" || strings.HasPrefix(k, "-") {
				if name == "cross-env-shell" {
					line := Word{Text: joinWords(rest[i:]), Resolved: allResolved(rest[i:])}
					return nil, &line, true
				}
				return rest[i:], nil, true
			}
			set(k, value{text: v, ok: w.Resolved})
		}
		return nil, nil, false
	}
	// dotenv-cli: dotenv [-e FILE]... [-v KEY=VALUE]... [-c [ENV]] [-p VAR]
	// [--no-expand] [--] cmd. Without -e it loads .env; -c adds
	// .env.local, .env.ENV and .env.ENV.local. A value already set wins
	// unless --override (-o) is given.
	var files []string
	override := false
	var cascade *string
	i := 0
loop:
	for i < len(rest) {
		w := rest[i]
		switch {
		case w.Text == "--":
			i++
			break loop
		case w.Text == "-e" && i+1 < len(rest):
			if !rest[i+1].Resolved {
				unknown()
			}
			files = append(files, rest[i+1].Text)
			i += 2
		case w.Text == "-v" && i+1 < len(rest):
			k, v, _ := strings.Cut(rest[i+1].Text, "=")
			set(k, value{text: v, ok: rest[i+1].Resolved})
			i += 2
		case w.Text == "-c":
			c := ""
			if i+1 < len(rest) && !strings.HasPrefix(rest[i+1].Text, "-") && rest[i+1].Text != "" {
				// -c ENV is followed by the command only after --.
				if j := indexWord(rest, "--"); j > i+1 {
					c = rest[i+1].Text
					i++
				}
			}
			cascade = &c
			i++
		case w.Text == "-p" && i+1 < len(rest):
			// Prints a variable and runs nothing.
			return nil, nil, false
		case w.Text == "-o" || w.Text == "--override":
			override = true
			i++
		case strings.HasPrefix(w.Text, "-"):
			i++
		default:
			break loop
		}
	}
	if i >= len(rest) {
		return nil, nil, false
	}
	if len(files) == 0 {
		files = []string{".env"}
	}
	if cascade != nil {
		var more []string
		for _, f := range files {
			more = append(more, f+".local")
			if *cascade != "" {
				more = append(more, f+"."+*cascade+".local", f+"."+*cascade)
			}
		}
		// The more specific file first: its values win.
		files = append(more, files...)
	}
	seen := map[string]bool{}
	for _, f := range files {
		b, err := a.read(st, f)
		if err != nil {
			if errorsIsWritten(err) {
				unknown()
			}
			continue
		}
		for _, line := range strings.Split(string(b), "\n") {
			line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "export "))
			k, v, eq := strings.Cut(line, "=")
			k = strings.TrimSpace(k)
			if !eq || k == "" || k[0] == '#' || seen[k] {
				continue
			}
			seen[k] = true
			if _, already := es.vars[k]; (already || es.isExp(k) && es.proc[k] != "") && !override {
				continue
			}
			v = strings.TrimSpace(v)
			literal := len(v) >= 2 && v[0] == '\'' && v[len(v)-1] == '\''
			if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
				v = v[1 : len(v)-1]
			}
			// dotenv-expand replaces ${X} and $X: the value is unknown.
			set(k, value{text: v, ok: literal || !strings.Contains(v, "$")})
		}
	}
	return rest[i:], nil, true
}

func indexWord(ws []Word, t string) int {
	for i, w := range ws {
		if w.Text == t && w.Resolved {
			return i
		}
	}
	return -1
}
