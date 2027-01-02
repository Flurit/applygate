package classify

import (
	"strings"
	"testing"
)

func TestPatterns(t *testing.T) {
	for _, c := range []struct {
		pattern, fits, not string
	}{
		{"get-token", "get-token", "get-token-balance"},
		{"describe*", "describe describe-vpcs", "xdescribe de"},
		{"*delete*", "delete delete-stack batch-delete-image undelete", "delet"},
		{"get-*-token", "get-session-token", "get-token get-tokens -token"},
		{"get-*-token-for-*", "get-x-token-for-y get-x-token-for-", "get-token-for-y get-x-token"},
		{"*a*b*", "ab xaxbx", "ba a b"},
	} {
		p := patterns{strings.Split(c.pattern, "*")}
		for _, s := range strings.Fields(c.fits) {
			if !p.match(s) {
				t.Errorf("%s does not fit %s", c.pattern, s)
			}
		}
		for _, s := range strings.Fields(c.not) {
			if p.match(s) {
				t.Errorf("%s fits %s", c.pattern, s)
			}
		}
	}
}

// An exception that is never reached says something about a command that is
// not so.
func TestAWSExceptionsAreReached(t *testing.T) {
	always := map[string]bool{}
	for _, e := range awsRules.Exceptions {
		for _, c := range e.Commands {
			if always[c] {
				t.Errorf("%q: an earlier exception without a condition decides it", c)
			}
			if e.Flag != "" || e.Text != "" || e.Check != "" {
				continue
			}
			always[c] = true
			svc, op, _ := strings.Cut(c, " ")
			if svc == "*" {
				svc = "sso"
			}
			if got, why := awsRules.judge(svc, op, c, nil, nil); got != e.Class || why != e.Why {
				t.Errorf("%q: %s (%s), want %s (%s)", c, got, why, e.Class, e.Why)
			}
		}
	}
	used := map[string]bool{}
	for _, e := range awsRules.Exceptions {
		used[e.Check] = true
	}
	for name := range awsChecks {
		if !used[name] {
			t.Errorf("no rule uses the check %q", name)
		}
	}
}

func TestReadProviderRejects(t *testing.T) {
	const verbs = `"credentials":["get-*password*"],"delete":["delete*"],"read":["get*"]`
	file := func(exception string) string { return `{` + verbs + `,"exceptions":[` + exception + `]}` }
	if _, err := readProvider("x", []byte(file(`{"commands":["a b","* c"],"class":"read-only","why":"w"}`)), nil); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{
		"a misspelt key":              file(`{"command":["a b"],"class":"read-only","why":"w"}`),
		"an unknown class":            file(`{"commands":["a b"],"class":"readonly","why":"w"}`),
		"no why":                      file(`{"commands":["a b"],"class":"read-only"}`),
		"an unknown check":            file(`{"commands":["a b"],"class":"read-only","check":"nope"}`),
		"no operation":                file(`{"commands":["a"],"class":"read-only","why":"w"}`),
		"a pattern as a command":      file(`{"commands":["a get-*"],"class":"read-only","why":"w"}`),
		"a flag with no short form":   file(`{"commands":["a b"],"flag":"--x","class":"read-only","why":"w"}`),
		"a short form of another":     file(`{"commands":["a b"],"flag":"--xy","shortest":"--y","class":"read-only","why":"w"}`),
		"a pattern that fits all":     `{"credentials":["x"],"delete":["delete*"],"read":["*"]}`,
		"no delete verbs":             `{"credentials":["x"],"read":["get*"]}`,
		"a tool that deletes nothing": `{` + verbs + `,"tools":[{"program":"sam","why":"w","profile":["--profile"]}]}`,
	} {
		if _, err := readProvider("x", []byte(data), nil); err == nil {
			t.Errorf("%s is accepted", name)
		}
	}
}
