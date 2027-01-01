package classify

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/Flurit/applygate/internal/shell"
)

//go:embed rules/aws.json
var awsRulesJSON []byte

// awsRules say how the aws CLI and the tools beside it are judged.
var awsRules = mustProvider("aws", awsRulesJSON, awsChecks)

// provider holds the rules of one cloud's command-line tools, read from
// rules/<name>.json: its verbs, and the commands whose verb misleads. They
// are part of the release; no repository can change them.
type provider struct {
	Comment string        `json:"comment"`
	Flags   providerFlags `json:"flags"`
	// RemovesSafeguard are flags that turn a protection off in any call.
	RemovesSafeguard []string    `json:"removes_safeguard"`
	Exceptions       []exception `json:"exceptions"`
	// Credentials are the operations that print one.
	Credentials patterns `json:"credentials"`
	// HarmlessServices change nothing in the account, whatever the verb.
	HarmlessServices []string       `json:"harmless_services"`
	Delete           patterns       `json:"delete"`
	Read             patterns       `json:"read"`
	Tools            []providerTool `json:"tools"`

	name       string
	checks     map[string]check
	exceptions map[string][]*exception // by command, in the file's order
}

// providerFlags are the options that may come before a command.
type providerFlags struct {
	Value flagSet `json:"value"`
	Bool  flagSet `json:"bool"`
}

// exception is a rule for commands whose verb hides what they do. It fits
// when every condition it has holds.
type exception struct {
	// Commands are "service operation"; "*" is any service.
	Commands []string `json:"commands"`
	// Flag is an option the call must carry. The CLI takes an abbreviation
	// too, down to Shortest.
	Flag     string `json:"flag"`
	Shortest string `json:"shortest"`
	// Text must be somewhere in the arguments.
	Text string `json:"text"`
	// Check names a function that reads the arguments and says why the
	// exception fits, "" when it does not.
	Check string `json:"check"`
	Class Class  `json:"class"`
	Why   string `json:"why"`
}

// check reads the arguments of a call. operands are the words after the
// operation that are not options.
type check func(operands []string, args []shell.Word) string

// providerTool is a smaller program that acts on the same accounts and has
// one subcommand that deletes.
type providerTool struct {
	Program  string        `json:"program"`
	Packages []string      `json:"packages"` // npm packages that install it
	Delete   string        `json:"delete"`
	Why      string        `json:"why"`
	Profile  []string      `json:"profile"` // the options that name the account
	Flags    providerFlags `json:"flags"`
}

// flagSet is a JSON list read as a set.
type flagSet map[string]bool

func (s *flagSet) UnmarshalJSON(b []byte) error {
	var l []string
	if err := json.Unmarshal(b, &l); err != nil {
		return err
	}
	*s = toSet(l...)
	return nil
}

// patterns are operation names in which * stands for any text.
type patterns [][]string

func (p *patterns) UnmarshalJSON(b []byte) error {
	var l []string
	if err := json.Unmarshal(b, &l); err != nil {
		return err
	}
	for _, s := range l {
		if strings.Trim(s, "*") == "" {
			return fmt.Errorf("the pattern %q fits everything", s)
		}
		*p = append(*p, strings.Split(s, "*"))
	}
	return nil
}

func (p patterns) match(s string) bool {
	return slices.ContainsFunc(p, func(parts []string) bool { return matchParts(parts, s) })
}

// matchParts matches s against the texts between a pattern's stars.
func matchParts(parts []string, s string) bool {
	first, last := parts[0], parts[len(parts)-1]
	if len(parts) == 1 {
		return s == first
	}
	s, ok := strings.CutPrefix(s, first)
	if !ok {
		return false
	}
	for _, mid := range parts[1 : len(parts)-1] {
		i := strings.Index(s, mid)
		if i < 0 {
			return false
		}
		s = s[i+len(mid):]
	}
	return strings.HasSuffix(s, last)
}

// mustProvider reads an embedded rule file. A mistake in one cannot reach a
// release: every command and every test would panic.
func mustProvider(name string, data []byte, checks map[string]check) *provider {
	p, err := readProvider(name, data, checks)
	if err != nil {
		panic("classify: embedded rules/" + name + ".json: " + err.Error())
	}
	return p
}

func readProvider(name string, data []byte, checks map[string]check) (*provider, error) {
	p := &provider{name: name, checks: checks, exceptions: map[string][]*exception{}}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(p); err != nil {
		return nil, err
	}
	if len(p.Delete) == 0 || len(p.Read) == 0 || len(p.Credentials) == 0 {
		return nil, fmt.Errorf("delete, read and credentials must not be empty")
	}
	for i := range p.Exceptions {
		e := &p.Exceptions[i]
		if err := p.validate(e); err != nil {
			return nil, fmt.Errorf("exception %q: %w", e.Commands, err)
		}
		for _, c := range e.Commands {
			p.exceptions[c] = append(p.exceptions[c], e)
		}
	}
	for _, t := range p.Tools {
		if t.Program == "" || t.Delete == "" || t.Why == "" || len(t.Profile) == 0 {
			return nil, fmt.Errorf("tool %q needs a program, a delete subcommand, a why and a profile option", t.Program)
		}
	}
	return p, nil
}

func (p *provider) validate(e *exception) error {
	if len(e.Commands) == 0 {
		return fmt.Errorf("no command")
	}
	for _, c := range e.Commands {
		if svc, op, ok := strings.Cut(c, " "); !ok || svc == "" || strings.Contains(op, "*") || strings.Contains(op, " ") || svc != "*" && strings.Contains(svc, "*") {
			return fmt.Errorf("%q is not \"service operation\" or \"* operation\"", c)
		}
	}
	switch e.Class {
	case ReadOnly, CloudWrite, CloudDestructive, SecurityWeakening, CredentialAccess, Tampering:
	default:
		return fmt.Errorf("unknown class %q", e.Class)
	}
	switch {
	case (e.Why == "") == (e.Check == ""):
		return fmt.Errorf("needs a why, or a check that gives one")
	case e.Check != "" && p.checks[e.Check] == nil:
		return fmt.Errorf("unknown check %q", e.Check)
	case (e.Flag == "") != (e.Shortest == "") || !strings.HasPrefix(e.Flag, e.Shortest):
		return fmt.Errorf("shortest must be the start of flag")
	}
	return nil
}

// judge classifies a call of service svc and operation op by the provider's
// rules. all is the call's arguments as one string.
func (p *provider) judge(svc, op, all string, operands []string, args []shell.Word) (Class, string) {
	for _, c := range []string{svc + " " + op, "* " + op} {
		for _, e := range p.exceptions[c] {
			if why := p.fits(e, all, operands, args); why != "" {
				return e.Class, why
			}
		}
	}
	switch {
	case p.Credentials.match(op):
		return CredentialAccess, "prints a secret, token or password into the transcript"
	case slices.Contains(p.HarmlessServices, svc):
		return ReadOnly, "changes nothing in the account"
	case p.Delete.match(op):
		return CloudDestructive, "deletes or terminates resources"
	case p.Read.match(op):
		return ReadOnly, "is read-only"
	}
	return CloudWrite, "changes resources"
}

// fits says why exception e applies to a call, "" when it does not.
func (p *provider) fits(e *exception, all string, operands []string, args []shell.Word) string {
	if e.Flag != "" && !strings.Contains(all, e.Flag) && !abbrevOpt(strings.Fields(all), e.Flag, len(e.Shortest)) {
		return ""
	}
	if !strings.Contains(all, e.Text) {
		return ""
	}
	if e.Check != "" {
		return p.checks[e.Check](operands, args)
	}
	return e.Why
}

// safeguardRemoved returns the flag of a call that turns a protection off.
func (p *provider) safeguardRemoved(all string) string {
	for _, f := range p.RemovesSafeguard {
		if strings.Contains(" "+all+" ", " "+f+" ") || strings.Contains(all, f+"=") {
			return f
		}
	}
	return ""
}

// tool finds the smaller program a command starts, directly or through an
// npm runner, and the arguments it gets.
func (p *provider) tool(name string, args []shell.Word) (*providerTool, []shell.Word) {
	pkg, rest, viaRunner := runnerPackage(name, args)
	for i := range p.Tools {
		t := &p.Tools[i]
		if viaRunner && slices.Contains(t.Packages, pkg) {
			return t, rest
		}
		if !viaRunner && t.Program == name {
			return t, args
		}
	}
	return nil, nil
}

// runs reports whether name is one of the provider's smaller programs.
func (p *provider) runs(name string) bool {
	return slices.ContainsFunc(p.Tools, func(t providerTool) bool { return t.Program == name })
}
