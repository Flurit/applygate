package scan

import (
	"fmt"
	"io"
	"strings"
)

// Exposure is what the boundary checks found on this machine: what an agent
// that runs as this user can reach when a verdict is wrong or a call never
// passes the hook. The command fills it from the checks applygate doctor
// --boundary makes (docs/boundary.md).
type Exposure struct {
	// Audited is set when the cloud and the clusters were asked what the
	// credentials here can do (applygate scan --boundary). Without it only
	// the checks that read this machine ran, and L2 is not reached.
	Audited bool
	// Level is the assurance level reached, 0 to 3.
	Level  int
	Checks []Check
	// The audited credentials: with no destructive path to production
	// without a person, with one, those the audit could not check (an
	// expired sign-in, a missing permission), and those that can make
	// destructive changes in an environment the config does not name.
	CredsOK, CredsFail, CredsUnchecked, CredsUnplaced int
	// Steps is what a person does to reach the level asked for (nil when
	// there is nothing to say). They are printed in the full report and
	// never in the summary that is sent to someone else, since they name
	// credentials.
	Steps *Steps
	// Error is why the checks could not be made at all.
	Error string
}

// Check is one boundary check: the level it is part of, "ok", "FAIL",
// "attested" or "not verified", and what was found.
type Check struct {
	Level  int
	Status string
	Text   string
}

var levelNames = []string{
	"the hook is the only check",
	"the hook, in a managed install the agent's user cannot change",
	"a managed install, and credentials that cannot change production without a person",
	"a managed install, such credentials, a host sandbox and a reviewed apply path",
}

// changes counts the calls that would change infrastructure, and those of
// them aimed at an environment that is protected or that no config names.
func (s Summary) changes() (all, protected int) {
	for _, r := range s.Rows {
		if r.Change == "" {
			continue
		}
		all++
		if r.Change != "standard" && r.Change != "disposable" {
			protected++
		}
	}
	return all, protected
}

// renderExposure opens the report: what the agents can reach comes before
// what applygate would have decided.
func (s Summary) renderExposure(w io.Writer, o RenderOptions, sessions int) {
	x := s.Exposure
	if x == nil {
		return
	}
	fmt.Fprintln(w, "What your agents can reach")
	if x.Error != "" {
		fmt.Fprintf(w, "  not checked: %s\n\n", x.Error)
		return
	}
	switch {
	case !x.Audited:
		fmt.Fprintln(w, "  credentials  not audited: this report contacts nothing. applygate scan --boundary asks AWS, Google Cloud,")
		fmt.Fprintln(w, "               Azure and the clusters whether the credentials here can change production without a person.")
	case x.CredsFail == 0 && x.CredsOK > 0 && x.CredsUnchecked+x.CredsUnplaced == 0:
		fmt.Fprintf(w, "  credentials  none of the %s audited can change production without a person\n", num(x.CredsOK))
	default:
		var parts []string
		if n := x.CredsFail; n > 0 {
			parts = append(parts, fmt.Sprintf("%s can change production without a person", num(n)))
		}
		if n := x.CredsOK; n > 0 || x.CredsFail == 0 {
			parts = append(parts, fmt.Sprintf("%s audited with no destructive path to production", num(n)))
		}
		if n := x.CredsUnchecked; n > 0 {
			parts = append(parts, fmt.Sprintf("%s could not be checked", num(n)))
		}
		if n := x.CredsUnplaced; n > 0 {
			parts = append(parts, fmt.Sprintf("%s can make destructive changes in an environment no config names", num(n)))
		}
		fmt.Fprintf(w, "  credentials  %s\n", strings.Join(parts, "; "))
	}
	level := min(max(x.Level, 0), 3)
	sofar := ""
	if !x.Audited {
		sofar = ", as far as this machine shows without the audit"
	}
	fmt.Fprintf(w, "  boundary     L%d of L3%s: %s\n", level, sofar, levelNames[level])

	fmt.Fprintln(w, "\n  The checks, the same ones applygate doctor --boundary makes (docs/boundary.md):")
	for lvl := 1; lvl <= 3; lvl++ {
		for _, c := range x.Checks {
			if c.Level == lvl {
				fmt.Fprintf(w, "    L%d %-12s %s\n", lvl, c.Status, homeAsTilde(c.Text, o.Home))
			}
		}
	}

	switch {
	case !x.Audited:
	case x.CredsFail > 0:
		fmt.Fprintln(w, "\n  A wrong verdict, or a call the hook never sees, reaches whatever these credentials allow.")
		fmt.Fprintln(w, "  docs/credentials.md shows how to give the agent read-only access and keep writes behind MFA.")
	case x.CredsOK > 0 && x.CredsUnchecked+x.CredsUnplaced == 0:
		fmt.Fprintln(w, "\n  If these are all the credentials your agents can use, you do not need the hook to protect production:")
		fmt.Fprintln(w, "  that path is already closed, and the hook is a second check on it. What fits a setup like this is the")
		fmt.Fprintln(w, "  plan check in your pipeline (docs/ci.md).")
	default:
		fmt.Fprintln(w, "\n  This does not show that production is out of reach.")
		if n := x.CredsUnchecked; n > 0 {
			fmt.Fprintf(w, "  - %s could not be checked: the lines above say why, most often a sign-in that has expired or a\n", num(n))
			fmt.Fprintln(w, "    permission the audit needs. Sign in again, or grant what the line names, then run it again.")
		}
		if n := x.CredsUnplaced; n > 0 {
			match := "match"
			if n == 1 {
				match = "matches"
			}
			fmt.Fprintf(w, "  - %s can make destructive changes and %s no environment in the config, so applygate cannot tell\n", num(n), match)
			fmt.Fprintln(w, "    whether that is production. Name your environments in .applygate.yaml (applygate init), then run it again.")
		}
		if x.CredsOK+x.CredsUnchecked+x.CredsUnplaced == 0 {
			fmt.Fprintln(w, "  No credential was found to audit.")
		}
	}

	if x.Steps != nil && x.Steps.Header != "" {
		fmt.Fprintln(w)
		x.Steps.Render(w, "  ", o.Home)
	}

	if sessions > 0 {
		switch all, protected := s.changes(); {
		case all == 0:
			fmt.Fprintln(w, "\n  In the sessions read, your agents issued no command that changes infrastructure.")
		default:
			fmt.Fprintf(w, "\n  In the sessions read, your agents issued %s command%s that change%s infrastructure (an apply, a destroy,\n", num(all), plural(all), singular(all))
			fmt.Fprintf(w, "  a state change, a cloud write), %s of them aimed at an environment that is protected or that no config names.\n", num(protected))
		}
	}
	fmt.Fprintln(w)
}

func singular(n int) string {
	if n == 1 {
		return "s"
	}
	return ""
}

func homeAsTilde(s, home string) string {
	if home == "" {
		return s
	}
	return strings.ReplaceAll(s, home+"/", "~/")
}

// ShareReason puts the reason for an ask in one of a fixed set of kinds. A
// reason can name a program, a file or a subcommand; a kind names none, so
// the summary a person sends to someone else carries no text of theirs.
func ShareReason(why string) string {
	s := why
	if strings.HasPrefix(s, shapePrefix) {
		s = strings.TrimSuffix(strings.TrimPrefix(s, shapePrefix), ")")
		if rest, ok := strings.CutPrefix(s, "a part the analyzer cannot resolve ("); ok {
			s = rest
		}
	}
	has := func(prefixes ...string) bool {
		for _, p := range prefixes {
			if strings.HasPrefix(s, p) {
				return true
			}
		}
		return false
	}
	switch {
	case has("the variable "):
		return "a variable set in the command (X=... cmd)"
	case has("the program "):
		return "a program with no option list"
	case has("the subcommand ", "the option ", "the git option") || has("the ") && strings.Contains(s, " subcommand "):
		return "a subcommand or option that is not listed"
	case has("source of a file that cannot be read", "script cannot be read"):
		return "a sourced file or script that cannot be read"
	case has("a loop or conditional", "a command substitution", "a declaration", "a subshell or block", "a function",
		"a parameter expansion", "a background or negated statement", "a process substitution", "a redirection target",
		"arithmetic ", "could not parse as shell", "TimeClause"):
		return "shell syntax beyond a plain command"
	case has("program name cannot be resolved", "a program named by a path") || strings.Contains(s, "a word the analysis cannot resolve"):
		return "a program or file named by something that cannot be resolved"
	case has("eval of ", "sh -c ", "bash -c ") || strings.Contains(s, " runs ") || strings.Contains(s, " code "):
		return "code that an interpreter runs"
	case has("git ", "a git ", "a path in a git "):
		return "git state or configuration"
	}
	return "another reason"
}

// RenderShare writes the counts of a scan and nothing else: no command, no
// path, no repository, account or program name. It is what a person can send
// to someone outside their organization.
func (s Summary) RenderShare(w io.Writer, o RenderOptions) {
	s.Share(o).writeText(w, nil)
}

// writeText writes a report as the text of --share; m is set when the
// report is the sum of several machines (scan --merge).
func (r ShareReport) writeText(w io.Writer, m *Merged) {
	if m == nil {
		fmt.Fprintf(w, "applygate %s scan summary, %s\n", r.Applygate, Window(r.Days))
		fmt.Fprintln(w, r.Headline())
	} else {
		fmt.Fprintf(w, "applygate scan summary of %s machine%s, %s\n", num(m.Machines), plural(m.Machines), Window(r.Days))
		fmt.Fprintln(w, r.headline(m.Machines))
	}
	fmt.Fprintln(w, "Counts only: no command, path, repository, account or program name is in this text.")
	if m != nil {
		var vs []string
		for _, kv := range topN(m.Versions, len(m.Versions)) {
			vs = append(vs, fmt.Sprintf("%s (%s)", kv.k, num(kv.n)))
		}
		fmt.Fprintf(w, "\nmachines           %s; applygate %s\n", num(m.Machines), strings.Join(vs, ", "))
	}

	fmt.Fprintf(w, "\nsessions           %s (claude %s, codex %s)\n", num(r.Sessions["claude"]+r.Sessions["codex"]), num(r.Sessions["claude"]), num(r.Sessions["codex"]))
	if n := r.CompressedNotRead; n > 0 {
		fmt.Fprintf(w, "  not read         %s compressed session file%s, in none of the counts here\n", num(n), plural(n))
	}
	fmt.Fprintf(w, "tool calls         %s; judged %s; directory gone %s; decision failed %s\n", num(r.ToolCalls), num(r.Judged), num(r.DirectoryGone), num(r.DecisionFailed))
	if m == nil {
		fmt.Fprintf(w, "repositories       %s, %s with a trusted config\n", num(r.Repositories), num(r.ReposTrustedConfig))
	} else {
		fmt.Fprintf(w, "repositories       %s, %s with a trusted config (summed: one used on two machines counts twice)\n", num(r.Repositories), num(r.ReposTrustedConfig))
	}

	in := r.Infrastructure
	fmt.Fprintf(w, "\ninfrastructure     %s: block %s, ask %s, allow %s, saved plans %s\n", num(in.Total), num(in.Block), num(in.Ask), num(in.Allow), num(in.SavedPlans))
	fmt.Fprintf(w, "  changes issued   %s, %s in a protected or unnamed environment\n", num(in.Changes), num(in.ChangesProtected))
	fmt.Fprintf(w, "guard files        %s: block %s, ask %s\n", num(r.GuardFiles.Total), num(r.GuardFiles.Block), num(r.GuardFiles.Ask))

	sh := r.OtherShell
	pct := 0
	if sh.Total > 0 {
		pct = 100 * sh.Ask / sh.Total
	}
	fmt.Fprintf(w, "other shell        %s: ask %s (%d%%), allow %s\n", num(sh.Total), num(sh.Ask), pct, num(sh.Allow))
	if sh.Ask > 0 {
		fmt.Fprintf(w, "  asks, no config  %s\n", num(sh.AsksNoConfig))
		fmt.Fprintf(w, "  asks by agent    claude %s, codex %s (an ask is a block on Codex)\n", num(sh.AsksByAgent["claude"]), num(sh.AsksByAgent["codex"]))
		fmt.Fprintln(w, "  asks by reason")
		for _, kv := range topN(sh.AsksByReason, len(sh.AsksByReason)) {
			fmt.Fprintf(w, "    %8s  %s\n", num(kv.n), kv.k)
		}
	}

	if m != nil {
		l := m.BoundaryLevels
		fmt.Fprintf(w, "\nboundary levels    L0 %d, L1 %d, L2 %d, L3 %d; checks failed to run %d; not checked %d\n",
			l["L0"], l["L1"], l["L2"], l["L3"], l["not_checked"], l["none"])
	}
	switch b := r.Boundary; {
	case b == nil:
	case !b.Checked:
		if m == nil {
			fmt.Fprintln(w, "\nboundary           not checked")
		}
	default:
		audit := "credentials not audited"
		if c := b.Credentials; c != nil {
			audit = fmt.Sprintf("credentials audited: %s with no destructive path to production, %s with one, %s not checked, %s in no named environment", num(c.OK), num(c.Fail), num(c.Unchecked), num(c.Unplaced))
		}
		if m == nil {
			fmt.Fprintf(w, "\nboundary           L%d of L3; %s\n", b.Level, audit)
		} else {
			fmt.Fprintf(w, "boundary           lowest L%d of L3; %s\n", b.Level, audit)
		}
		for _, name := range []string{"L1", "L2", "L3"} {
			c := b.Checks[name]
			fmt.Fprintf(w, "  %s checks        ok %d, attested %d, failed %d, not verified %d\n", name, c.OK, c.Attested, c.Failed, c.NotVerified)
		}
	}
}

// Headline is the one sentence a reader of a shared summary needs: how
// many infrastructure commands the agents issued, and how many applygate
// would have stopped or asked about, plus changes to guard files.
func (r ShareReport) Headline() string { return r.headline(1) }

func (r ShareReport) headline(machines int) string {
	when := "Across every session kept"
	if r.Days > 0 {
		when = fmt.Sprintf("In the last %d days", r.Days)
	}
	if machines > 1 {
		when += fmt.Sprintf(" on %s machines", num(machines))
	}
	in := r.Infrastructure
	var line string
	if in.Total == 0 {
		line = when + ", agents issued no infrastructure commands"
	} else {
		line = fmt.Sprintf("%s, agents issued %s infrastructure command%s: applygate would block %s and ask about %s",
			when, num(in.Total), plural(in.Total), num(in.Block), num(in.Ask))
	}
	if g := r.GuardFiles; g.Total > 0 {
		line += fmt.Sprintf("; %s call%s touched agent settings or applygate's own files, and it would block %s",
			num(g.Total), plural(g.Total), num(g.Block))
		if g.Ask > 0 {
			line += fmt.Sprintf(" and ask about %s", num(g.Ask))
		}
	}
	return line + "."
}
