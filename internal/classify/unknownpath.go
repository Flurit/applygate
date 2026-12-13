package classify

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Flurit/applygate/internal/shell"
)

// UnknownGuardChange reports a command that changes something through a
// path the analysis cannot resolve (a loop variable, xargs, find -exec, an
// expansion inside a name) while the same command text names a place that
// holds a guard file. rm $f over ~/.claude/*, ls ~/.claude | xargs rm and
// cp x ~/.claude/set${X:-t}ings.json all end up here. "" when there is none.
func UnknownGuardChange(res *shell.Result, cmd, cwd string, opt Options) string {
	if opt.Guard == nil {
		return ""
	}
	changer := ""
	for _, inv := range res.Invocations {
		if len(inv.Args) == 0 || !inv.Args[0].Resolved {
			continue
		}
		name := shell.ProgName(inv.Args[0].Text)
		if !(writers[name] || removers[name] || copiers[name] || name == "tar" || name == "unzip" || name == "find" || name == "git" || name == "rsync" || editsInPlace(name, inv.Args[1:])) {
			continue
		}
		unknown := false
		for _, w := range inv.Args[1:] {
			if !w.Resolved && !strings.HasPrefix(w.Text, "-") {
				// A part of a path that cannot be resolved: also a prefix
				// in or beside a guard path.
				if w.Prefix != "" && w.Prefix != w.Text {
					if p := absPath(inv.Dir, w.Prefix+"*", opt.Home); opt.Guard.GlobTouches(p) {
						return name + " changes " + w.Prefix + "…, which may be a guard file"
					}
				}
				unknown = true
			}
		}
		for _, v := range inv.Via {
			if strings.Contains(v, "xargs") || strings.Contains(v, "find -exec") || strings.Contains(v, "parallel") {
				unknown = true
			}
		}
		if unknown {
			changer = name
		}
	}
	if changer == "" {
		return ""
	}
	// The root directory holds every guard file, and a lone slash is common
	// in text that is no path: a sed address ('/```json/,/```/p' once the
	// quotes are taken out), a // comment in a here-document. It counts
	// only when some program of the command is given it as a word.
	rootWord := false
	for _, inv := range res.Invocations {
		for _, w := range inv.Args {
			if w.Resolved && strings.HasPrefix(w.Text, "/") && filepath.Clean(w.Text) == "/" {
				rootWord = true
			}
		}
	}
	home := opt.Home
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	norm := strings.NewReplacer(";", " ", "|", " ", "&", " ", "(", " ", ")", " ", "`", " ", "\"", " ", "'", " ", "\n", " ", "<", " ", ">", " ", "{}", "")
	for _, tok := range strings.Fields(norm.Replace(cmd)) {
		if strings.HasPrefix(tok, "-") && !strings.Contains(tok, "=") {
			continue
		}
		if _, v, ok := strings.Cut(tok, "="); ok && strings.HasPrefix(tok, "-") {
			tok = v
		}
		tok = strings.Replace(strings.Replace(tok, "${HOME}", "~", 1), "$HOME", "~", 1)
		if !strings.Contains(tok, "/") && !strings.HasPrefix(tok, "~") || strings.Contains(tok, "$") {
			continue
		}
		p := absPath(cwd, tok, home)
		if !rootWord && strings.Trim(tok, "/") == "" {
			continue
		}
		if strings.ContainsAny(tok, "*?[") {
			if opt.Guard.GlobTouches(p) {
				return changer + " changes paths it gets at run time, and this command names " + tok + ", which holds guard files"
			}
		} else if opt.Guard.Touches(p) {
			return changer + " changes paths it gets at run time, and this command names " + tok + ", which holds guard files"
		}
	}
	return ""
}

// locatesSelf matches a command that asks where the applygate binary is.
var locatesSelf = regexp.MustCompile(`(?i)\b(which|whereis|type|command\s+-[vV]|hash\s+-t|realpath|readlink|pgrep|pidof)\b[^|;&)\n]*\b(applygate|seatbelt)\b`)

// locatesInSubst matches the same lookup inside a command substitution,
// whose output becomes a word of another command.
var locatesInSubst = regexp.MustCompile("(?i)(\\$\\(|`)[^)`]*\\b(which|whereis|type|command|hash|realpath|readlink|pgrep|pidof)\\b[^)`]*\\b(applygate|seatbelt)\\b")

// killsByName are the programs that signal processes they are given by name
// or pattern.
var killsByName = map[string]bool{"pkill": true, "killall": true, "killall5": true, "skill": true, "taskkill": true}

// SelfChange reports a command that changes the applygate binary through a
// path it looks up at run time (rm "$(which applygate)", which applygate |
// xargs chmod -x), or that signals the hook's process (pkill -f applygate,
// kill $(pgrep applygate)): a hook that cannot start, or is killed, judges
// nothing. "" when there is none.
func SelfChange(res *shell.Result, cmd string) string {
	located := locatesSelf.MatchString(cmd)
	for _, inv := range res.Invocations {
		if len(inv.Args) == 0 || !inv.Args[0].Resolved {
			continue
		}
		name := shell.ProgName(inv.Args[0].Text)
		if killsByName[name] {
			for _, w := range inv.Args[1:] {
				if t := strings.ToLower(w.Text); strings.Contains(t, "applygate") || strings.Contains(t, "seatbelt") {
					return name + " signals the applygate hook process"
				}
			}
		}
		if !located {
			continue
		}
		// The path or process id is the looked-up value: a word that is
		// not known until the command runs, or xargs input.
		runtime := locatesInSubst.MatchString(cmd)
		for _, w := range inv.Args[1:] {
			runtime = runtime || !w.Resolved && !strings.ContainsAny(w.Text, "*?[")
		}
		for _, v := range inv.Via {
			runtime = runtime || strings.Contains(v, "xargs")
		}
		if !runtime {
			continue
		}
		if name == "kill" {
			return "kill signals the applygate hook process, found at run time"
		}
		if writers[name] || removers[name] || copiers[name] || editsInPlace(name, inv.Args[1:]) {
			return name + " changes the applygate binary, found at run time"
		}
	}
	return ""
}
