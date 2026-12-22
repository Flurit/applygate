package classify

import "testing"

// The text of sh -c in a container is a command. When it only reads, naming
// a guard file does not make the docker call a write; anything else keeps
// the stricter reading.
func TestReadOnlyShellText(t *testing.T) {
	for text, want := range map[string]bool{
		"ls /srv/envs/prod/.terraform/providers/x | head -1": true,
		"cat .applygate.yaml 2>/dev/null":                    true,
		"cat a 2>&1 | grep x && wc -l b":                     true,
		"echo x > .claude/settings.json":                     false,
		"> .claude/settings.json":                            false,
		"cat x | tee .claude/settings.json":                  false,
		"rm .applygate.yaml":                                 false,
		"ls; ./x":                                            false,
		"./cat .applygate.yaml":                              false,
		"PATH=/w cat .applygate.yaml":                        false,
		"cat() { rm \"$1\"; }; cat .applygate.yaml":          false,
		"alias cat=rm\ncat .applygate.yaml":                  false,
		"cat $(rm .applygate.yaml)":                          false,
		"cat <(rm .applygate.yaml)":                          false,
		"$X .applygate.yaml":                                 false,
		"eval \"$X\"":                                        false,
		"cat 'unterminated":                                  false,
		"":                                                   false,
	} {
		if got := readOnlyShellText(text); got != want {
			t.Errorf("readOnlyShellText(%q) = %v, want %v", text, got, want)
		}
	}
}
