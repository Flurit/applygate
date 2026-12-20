package hostinstall

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/Flurit/applygate/internal/hook"
)

// Detect returns the agents that look installed for this user or
// repository: a user or project settings directory, or the CLI on PATH.
func Detect(home, wd string, lookPath func(string) (string, error)) []string {
	isDir := func(p string) bool {
		fi, err := os.Stat(p)
		return err == nil && fi.IsDir()
	}
	var out []string
	for _, s := range installSpecs {
		found := false
		for _, d := range s.homeDirs {
			found = found || isDir(filepath.Join(home, d))
		}
		for _, d := range s.projectDirs {
			found = found || isDir(filepath.Join(wd, d))
		}
		for _, b := range s.bins {
			if !found && lookPath != nil {
				if _, err := lookPath(b); err == nil {
					found = true
				}
			}
		}
		if found {
			out = append(out, s.agent)
		}
	}
	return out
}

func SelfPath() string {
	p, err := os.Executable()
	if err != nil {
		return "applygate"
	}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

// Install installs or removes the hook entry. install defaults to project
// scope (the settings file in the current directory; see docs/limits.md for
// why init prefers user scope); remove without --scope cleans both scopes.
func Install(verb string, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("hook "+verb, flag.ContinueOnError)
	fs.SetOutput(stderr)
	agent := fs.String("agent", "claude", strings.Join(hook.Agents, ", "))
	scope := fs.String("scope", "", "project (the hook file in this directory, the default for install) or user (the agent's home configuration, fires from any directory); remove without --scope cleans both")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if verb != "install" && *scope == "" {
		rc := 0
		for _, sc := range []string{"project", "user"} {
			if r := hookEntry(verb, *agent, sc, stdout, stderr); r != 0 {
				rc = r
			}
		}
		return rc
	}
	if *scope == "" {
		*scope = "project"
	}
	return hookEntry(verb, *agent, *scope, stdout, stderr)
}

func plural(n int) string {
	if n == 1 {
		return "y"
	}
	return "ies"
}

// entryCommands returns the commands of a hook entry: the nested
// hooks[].command form (Claude Code, Codex, Gemini CLI, Devin) and the flat
// command, bash or powershell fields (Cursor, Copilot CLI, Windsurf).
func entryCommands(e any) []string {
	m, _ := e.(map[string]any)
	var out []string
	add := func(h map[string]any) {
		for _, k := range []string{"command", "bash", "powershell"} {
			if c, _ := h[k].(string); c != "" {
				out = append(out, c)
			}
		}
	}
	add(m)
	hs, _ := m["hooks"].([]any)
	for _, h := range hs {
		hm, _ := h.(map[string]any)
		add(hm)
	}
	return out
}

// ownEntry is the command hook install writes, "<binary>" hook <agent>
// (an older release wrote the path unquoted), with the binary named
// applygate or seatbelt, or this very binary.
var ownEntry = regexp.MustCompile(`^(?:"([^"]+)"|(\S+)) hook ([a-z-]+)$`)

// isApplygateEntry reports whether a hook entry is one applygate wrote: its
// command is exactly the one hook install writes, or the template hook.
// Another tool's entry that merely mentions applygate is left alone.
func isApplygateEntry(e any) bool {
	if isTemplateEntry(e) {
		return true
	}
	for _, c := range entryCommands(e) {
		m := ownEntry.FindStringSubmatch(strings.TrimSpace(c))
		if m == nil {
			continue
		}
		bin := m[1] + m[2]
		if b := filepath.Base(bin); b == "applygate" || b == "seatbelt" || bin == SelfPath() {
			return true
		}
	}
	return false
}

// hookLists returns the event arrays of a settings document's hooks object.
func hookLists(doc map[string]any) map[string][]any {
	out := map[string][]any{}
	hooks, _ := doc["hooks"].(map[string]any)
	for event, v := range hooks {
		if list, ok := v.([]any); ok {
			out[event] = list
		}
	}
	return out
}

// SettingsHasApplygate reports whether a settings file's hooks include an
// applygate entry, under any event.
func SettingsHasApplygate(b []byte) bool {
	var doc map[string]any
	if json.Unmarshal(b, &doc) != nil {
		return false
	}
	for _, list := range hookLists(doc) {
		for _, e := range list {
			if isApplygateEntry(e) {
				return true
			}
		}
	}
	return false
}

// applygateHookDir searches cwd and its ancestors for a project settings file
// (rel, e.g. .claude/settings.json) that contains a applygate hook, and returns
// the directory that holds it, or "" if none is found.
func applygateHookDir(cwd, rel string) string {
	dir := cwd
	for {
		if b, err := os.ReadFile(filepath.Join(dir, rel)); err == nil && SettingsHasApplygate(b) {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// launchDirCheck is one finding of launchDirChecks.
type launchDirCheck struct {
	fail bool
	msg  string
}

// launchDirChecks looks at where each agent's applygate hook lives relative to
// cwd. Claude Code and Codex read project settings only from the directory
// the session is launched in, so a project-scope hook in an ancestor of cwd
// is silent for a session started in cwd: that is a failure unless a
// user-scope hook (userHas) covers the agent. A project hook in cwd next to
// a user-scope hook runs twice, which is a warning.
func launchDirChecks(cwd string, userHas map[string]bool) []launchDirCheck {
	var out []launchDirCheck
	for _, agent := range []string{"claude", "codex"} {
		rel, err := SettingsPath(agent, "project")
		if err != nil {
			continue
		}
		dir := applygateHookDir(cwd, rel)
		switch {
		case dir == "":
		case dir != cwd && !userHas[agent]:
			out = append(out, launchDirCheck{fail: true, msg: fmt.Sprintf(
				"%s: the project hook is in %s, not here, and %s loads project settings only from the directory it is launched in, so a session started here runs without applygate. Fix: applygate hook install --agent %s --scope user (fires from any directory), or launch %s from %s",
				agent, dir, agent, agent, agent, dir)})
		case dir != cwd:
			out = append(out, launchDirCheck{msg: fmt.Sprintf("%s: user-scope hook covers this directory (the project hook in %s is not loaded from here)", agent, dir)})
		case userHas[agent] && templateOnly(filepath.Join(dir, rel)):
			out = append(out, launchDirCheck{msg: fmt.Sprintf("%s: the template hook in %s leaves each call to the user-scope hook, so applygate runs once per tool call", agent, filepath.Join(dir, rel))})
		case userHas[agent]:
			out = append(out, launchDirCheck{msg: fmt.Sprintf(
				"%s: both a project hook (%s) and a user-scope hook are installed, so applygate runs twice per tool call here; remove one with: applygate hook remove --agent %s --scope project",
				agent, filepath.Join(dir, rel), agent)})
		}
	}
	return out
}

// hasUserHook reports whether the user-scope settings file of agent holds a
// applygate hook.
func hasUserHook(agent string) bool {
	p, err := SettingsPath(agent, "user")
	if err != nil {
		return false
	}
	b, err := os.ReadFile(p)
	return err == nil && settingsHasDirect(b)
}

// claudeMatcher is the PreToolUse matcher hook install writes for Claude
// Code: every tool, so a tool that runs commands under a new name (Monitor,
// PowerShell) is judged too. Tools that only read or talk are allowed at
// once. Codex gets "*" as well.
const claudeMatcher = "*"

// hookScan summarizes one settings file's PreToolUse hooks.
type hookScan struct {
	applygateBins []string // command binaries of applygate entries
	matchers      []string // matchers of applygate entries
	templates     int      // template hook entries (their matchers are in matchers)
	unrecognised  []string // short summaries of entries applygate did not install
}

func scanHooks(b []byte) (hookScan, bool) {
	var doc map[string]any
	if json.Unmarshal(b, &doc) != nil {
		return hookScan{}, false
	}
	var s hookScan
	for event, list := range hookLists(doc) {
		for _, e := range list {
			if isApplygateEntry(e) {
				if isTemplateEntry(e) {
					s.templates++
				} else {
					s.applygateBins = append(s.applygateBins, entryBinary(e))
				}
				m, _ := e.(map[string]any)
				matcher, _ := m["matcher"].(string)
				s.matchers = append(s.matchers, matcher)
				continue
			}
			if event == "PreToolUse" {
				s.unrecognised = append(s.unrecognised, entrySummary(e))
			}
		}
	}
	return s, true
}

// entryBinary returns the binary of the first command in an entry.
func entryBinary(e any) string {
	for _, c := range entryCommands(e) {
		if f := strings.Fields(c); len(f) > 0 {
			return strings.Trim(f[0], `"`)
		}
	}
	return ""
}

// entrySummary is a short "matcher -> command" label for doctor output.
func entrySummary(e any) string {
	m, _ := e.(map[string]any)
	matcher, _ := m["matcher"].(string)
	if matcher == "" {
		matcher = "(no matcher)"
	}
	hs, _ := m["hooks"].([]any)
	for _, h := range hs {
		hm, _ := h.(map[string]any)
		if c, _ := hm["command"].(string); c != "" {
			return matcher + " -> " + c
		}
	}
	return matcher
}

// binExecutable reports whether path is a runnable file.
func binExecutable(path string) (bool, string) {
	fi, err := os.Stat(path)
	if err != nil {
		return false, "not found"
	}
	if fi.IsDir() {
		return false, "is a directory"
	}
	if fi.Mode().Perm()&0o111 == 0 {
		return false, "not executable"
	}
	return true, ""
}

// DoctorHooks reports, for doctor, where applygate's hook is installed for
// each agent and whether it will run: the settings files of every agent at
// project and user scope, the hook's binary, the Claude Code matcher, Codex's
// trust of the entry, and where in the directory tree a project hook sits
// relative to wd. say reports a line as ok or as a warning; fail reports a
// failure.
func DoctorHooks(wd string, stdout io.Writer, say func(bool, string, ...any), fail func(string, ...any)) {
	found := 0
	var where []string
	for _, agent := range hook.Agents {
		for _, scope := range []string{"project", "user"} {
			p, _ := SettingsPath(agent, scope)
			b, err := os.ReadFile(p)
			if err != nil {
				continue
			}
			bins, ok := hookBinaries(agent, b)
			if !ok {
				say(false, "%s is not valid JSON", p)
				continue
			}
			scan, _ := scanHooks(b)
			if len(bins) > 0 {
				found++
				where = append(where, agent+" ("+p+")")
				if h, ok := hook.HostFor(agent); ok && h.DocsOnly {
					fmt.Fprintf(stdout, "     %s: adapter written from %s's documentation, not tested live (applygate hosts)\n", agent, h.Name)
				}
				for _, bin := range bins {
					ok, why := binExecutable(bin)
					if ok {
						say(true, "%s hook command binary is executable: %s", agent, bin)
					} else {
						say(false, "%s hook command binary %s: %s", agent, why, bin)
					}
					if filepath.Base(bin) == "seatbelt" {
						say(false, "%s hook still calls the pre-rename seatbelt binary, which v0.6.0 no longer ships, so the hook fails; run: applygate hook install --agent %s --scope %s", agent, agent, scope)
					}
				}
			} else if agent == "codex" && scan.templates == 0 {
				say(false, "codex settings %s has no applygate hook entry (run: applygate hook install --agent codex)", p)
			}
			if scan.templates > 0 {
				if len(bins) == 0 {
					found++
					where = append(where, agent+" ("+p+", template hook)")
				}
				doctorTemplate(agent, p, say, fail)
			}
			if agent == "claude" {
				for _, m := range scan.matchers {
					if m != "*" {
						say(false, "claude hook in %s does not see every tool (matcher %q): tools such as Monitor run commands it would not judge; run: applygate hook install --agent claude --scope %s", p, m, scope)
					}
				}
			}
			if agent == "codex" && (len(bins) > 0 || scan.templates > 0) {
				cfgToml, _ := os.ReadFile(codexConfigPath())
				for _, st := range codexHookTrust(p, b, cfgToml) {
					switch st.State {
					case "trusted":
						say(true, "codex will run the applygate hook in %s (trusted with /hooks)", p)
					case "modified":
						say(false, "codex skips the applygate hook in %s: it changed since it was trusted (a reinstall does that); open Codex and run /hooks to review and trust it", p)
					case "disabled":
						say(false, "codex skips the applygate hook in %s: it is turned off in %s; turn it on with /hooks in Codex", p, codexConfigPath())
					default:
						say(false, "codex skips the applygate hook in %s: it has not been trusted; open Codex and run /hooks to review and trust it", p)
					}
				}
			}
			if agent == "codex" {
				for _, u := range scan.unrecognised {
					say(false, "codex: unrecognised PreToolUse hook entry in %s (Codex runs trusted hooks; review it): %s", p, u)
				}
			}
		}
	}
	sort.Strings(where)
	say(found > 0, "hooks installed: %s", orNone(strings.Join(where, ", ")))
	userHas := map[string]bool{"claude": hasUserHook("claude"), "codex": hasUserHook("codex")}
	for _, c := range launchDirChecks(wd, userHas) {
		switch {
		case c.fail:
			fail("%s", c.msg)
		case strings.Contains(c.msg, "runs twice"):
			say(false, "%s", c.msg)
		default:
			say(true, "%s", c.msg)
		}
	}
}

func orNone(s string) string {
	if s == "" {
		return "(none)"
	}
	return s
}

// templateOnly reports whether the settings file at path holds only the
// template hook among applygate's entries.
func templateOnly(path string) bool {
	b, err := os.ReadFile(path)
	return err == nil && SettingsTemplateOnly(b)
}

// doctorTemplate reports a template hook: it runs applygate from the
// agent's PATH, and lets calls run unchecked where applygate is missing.
func doctorTemplate(agent, path string, say func(bool, string, ...any), fail func(string, ...any)) {
	switch bin, err := exec.LookPath("applygate"); {
	case UserHookInstalled(agent):
		say(true, "%s: %s holds the template hook, which leaves each call to your user-scope applygate hook", agent, path)
	case err != nil:
		fail("%s: %s holds the template hook, and applygate is not on PATH, so it lets every call run unchecked. Install applygate, then run: applygate init (or applygate hook install --agent %s --scope user)", agent, path, agent)
	default:
		say(false, "%s: %s holds the template hook, which runs %s from PATH and lets calls run unchecked if applygate is not on the agent's PATH. For a hook that never lets a call through unchecked, run: applygate hook install --agent %s --scope user", agent, path, bin, agent)
	}
}
