package policy

import "testing"

func TestPatchHeaderNamesTheFiles(t *testing.T) {
	for text, want := range map[string]string{
		"*** Begin Patch\n*** Update File: .claude/settings.json\n@@\n": ".claude/settings.json",
		"--- a/.applygate.yaml\n+++ b/.applygate.yaml\n":                ".applygate.yaml",
		"rename to .git/hooks/pre-commit\n":                             ".git/hooks/pre-commit",
		"a note\nwith two lines\n":                                      "",
	} {
		got := ""
		if m := patchHeader.FindStringSubmatch(text); m != nil {
			got = m[1]
		}
		if got != want {
			t.Errorf("%q: names %q, want %q", text, got, want)
		}
	}
}
