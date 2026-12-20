package hostinstall

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// TemplateAgents are the agents a template hook is written for: the ones
// whose hook commands run through a shell, verified live or from source.
var TemplateAgents = []string{"claude", "codex", "gemini"}

// TemplateDoc is the page the template hook's notice points to.
const TemplateDoc = "https://github.com/Flurit/applygate/blob/main/docs/templates.md"

// TemplateEnv is set by the template hook when it runs applygate. The hook
// then leaves the call to a user-scope applygate hook if there is one, so a
// repository made from a template does not run applygate twice per call.
// It is a variable, not a flag, so an older applygate that does not know it
// still runs (twice) instead of failing, which would block every call.
const TemplateEnv = "APPLYGATE_TEMPLATE"

// TemplateCommand is the hook command a template or example repository can
// commit: it names no path on the author's machine. Where applygate is on
// PATH it runs it, and the agent's failure setting (onFailure for Claude
// Code) blocks a call when applygate fails. Where it is not, the call runs:
// Claude Code and Gemini CLI show the person a notice once per agent process
// (the marker is a directory, which mkdir does not create through a
// symlink); Codex runs a call when a hook binary is missing anyway.
func TemplateCommand(agent string) (string, bool) {
	run := `if command -v applygate >/dev/null 2>&1; then ` + TemplateEnv + `=1 exec applygate hook ` + agent + `; fi; `
	switch agent {
	case "claude", "gemini":
		notice := `applygate is not installed, so this call was not checked. See ` + TemplateDoc
		return run + `mkdir "${TMPDIR:-/tmp}/applygate-notice-$PPID" 2>/dev/null && echo '{"systemMessage":"` + notice + `"}'; exit 0`, true
	case "codex":
		return run + `exit 0`, true
	}
	return "", false
}

// isTemplateEntry reports whether a hook entry is the template hook of any
// agent, exactly as TemplateCommand writes it.
func isTemplateEntry(e any) bool {
	for _, c := range entryCommands(e) {
		c = strings.TrimSpace(c)
		for _, a := range TemplateAgents {
			if t, _ := TemplateCommand(a); c == t {
				return true
			}
		}
	}
	return false
}

// settingsHasDirect reports whether a settings file holds an applygate entry
// that is not the template hook.
func settingsHasDirect(b []byte) bool {
	var doc map[string]any
	if json.Unmarshal(b, &doc) != nil {
		return false
	}
	for _, list := range hookLists(doc) {
		for _, e := range list {
			if isApplygateEntry(e) && !isTemplateEntry(e) {
				return true
			}
		}
	}
	return false
}

// SettingsTemplateOnly reports whether every applygate entry in a settings
// file is the template hook, and there is at least one.
func SettingsTemplateOnly(b []byte) bool {
	return SettingsHasApplygate(b) && !settingsHasDirect(b)
}

// UserHookInstalled reports whether agent's user-scope settings hold an
// applygate hook other than the template hook. The template hook leaves the
// call to it: the user hook judges every call in every directory, and
// starting an agent that leaves user settings out (claude --setting-sources)
// is blocked as tampering.
//
// Only an entry that judges what the template hook would counts: the event
// and matcher hook install writes, applygate run by an absolute path, hooks
// not turned off with disableAllHooks, and for Codex an entry trusted with
// /hooks. Anything less and the template hook answers itself.
func UserHookInstalled(agent string) bool {
	p, err := SettingsPath(agent, "user")
	if err != nil {
		return false
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return false
	}
	return userHookCovers(agent, p, b, func() []byte { c, _ := os.ReadFile(codexConfigPath()); return c })
}

func userHookCovers(agent, path string, b []byte, codexConfig func() []byte) bool {
	spec, ok := specFor(agent)
	if !ok {
		return false
	}
	var doc map[string]any
	if json.Unmarshal(b, &doc) != nil {
		return false
	}
	if off, _ := doc["disableAllHooks"].(bool); off {
		return false
	}
	lists := hookLists(doc)
	found := false
	for event, want := range spec.entries("x") {
		wm, _ := want.(map[string]any)
		wantMatcher, hasMatcher := wm["matcher"]
		for _, e := range lists[event] {
			em, _ := e.(map[string]any)
			if hasMatcher && em["matcher"] != wantMatcher {
				continue
			}
			for _, c := range entryCommands(e) {
				m := ownEntry.FindStringSubmatch(strings.TrimSpace(c))
				if m != nil && m[3] == agent && filepath.IsAbs(m[1]+m[2]) && isApplygateEntry(e) {
					found = true
				}
			}
		}
	}
	if !found {
		return false
	}
	if agent == "codex" {
		for _, st := range codexHookTrust(path, b, codexConfig()) {
			if st.State == "trusted" {
				return true
			}
		}
		return false
	}
	return true
}

// InstallTemplate writes the template hook for agent into its project
// settings file in the current directory, replacing any applygate entry.
func InstallTemplate(agent string, stdout, stderr io.Writer) int {
	cmd, ok := TemplateCommand(agent)
	if !ok {
		fmt.Fprintf(stderr, "no template hook for %s (template hooks: %s)\n", agent, strings.Join(TemplateAgents, ", "))
		return 2
	}
	return hookEntryWith("install", agent, "project", cmd, stdout, stderr)
}
