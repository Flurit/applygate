package scan

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/Flurit/applygate/internal/hook"
)

// Merged is the sum of several machines' `scan --share --json` reports, as
// `scan --merge` prints it. It has every field of a ShareReport, counted
// over all the machines, and these:
//
//   - Machines: how many reports were added up;
//   - Versions: how many reports each applygate version wrote;
//   - BoundaryLevels: how many machines are at each level ("L0" to "L3"),
//     had checks that failed to run ("not_checked"), or ran none ("none").
//
// In the embedded report, Applygate lists the versions, Repositories is a
// sum (a repository used on two machines counts twice), and Boundary.Level
// is the lowest level among the machines whose checks ran.
type Merged struct {
	ShareReport
	Machines       int            `json:"machines"`
	Versions       map[string]int `json:"applygate_versions"`
	BoundaryLevels map[string]int `json:"boundary_levels"`
}

// maxShareCount bounds every count a report may hold, so that adding up
// thousands of reports cannot overflow.
const maxShareCount = 1 << 40

var (
	// shareVerRe is a release (0.10.0, 0.11.0-rc.1) or a local build (dev).
	shareVerRe = regexp.MustCompile(`^(dev|v?[0-9]{1,4}\.[0-9]{1,4}\.[0-9]{1,4}(-[0-9A-Za-z.]{1,20})?)$`)
	// shareReasons is every kind ShareReason returns.
	shareReasons = map[string]bool{
		"a variable set in the command (X=... cmd)":                    true,
		"a program with no option list":                                true,
		"a subcommand or option that is not listed":                    true,
		"a sourced file or script that cannot be read":                 true,
		"shell syntax beyond a plain command":                          true,
		"a program or file named by something that cannot be resolved": true,
		"code that an interpreter runs":                                true,
		"git state or configuration":                                   true,
		"another reason":                                               true,
	}
)

// ReadShare reads one `scan --share --json` report. The file comes from
// someone else, so it is checked: a known schema, no negative or huge
// counts, agent names applygate knows, a version in release form (any
// other becomes "unknown"), and reasons of the fixed kinds (any other
// reason counts as "another reason"). So no text of the sender's choosing
// reaches the result.
func ReadShare(r io.Reader) (ShareReport, error) {
	var rep ShareReport
	var raw json.RawMessage
	dec := json.NewDecoder(io.LimitReader(r, 1<<20))
	if err := dec.Decode(&raw); err != nil {
		return rep, fmt.Errorf("not a scan --share --json report: %v", err)
	}
	// One file is one machine. Reports joined into one file (cat a.json
	// b.json) would otherwise count as the first machine alone.
	if err := dec.Decode(&json.RawMessage{}); err != io.EOF {
		return rep, errors.New("holds more than one report, or text after it; give each machine's file as its own argument")
	}
	var probe struct {
		Machines *int `json:"machines"`
	}
	if json.Unmarshal(raw, &probe) == nil && probe.Machines != nil {
		return rep, errors.New("this is already a merged report; add up the machines' own files instead")
	}
	if err := json.Unmarshal(raw, &rep); err != nil {
		return rep, fmt.Errorf("not a scan --share --json report: %v", err)
	}
	if rep.Schema != ShareSchema {
		return rep, fmt.Errorf("schema %d, and this applygate reads schema %d", rep.Schema, ShareSchema)
	}
	if rep.Days < 0 {
		return rep, errors.New("days is negative")
	}
	if err := checkCounts(reflect.ValueOf(rep), ""); err != nil {
		return rep, err
	}
	for _, m := range []map[string]int{rep.Sessions, rep.OtherShell.AsksByAgent} {
		for k := range m {
			if !slices.Contains(hook.Agents, k) {
				return rep, fmt.Errorf("agent name %q is not one applygate knows", k)
			}
		}
	}
	reasons := map[string]int{}
	for k, n := range rep.OtherShell.AsksByReason {
		if !shareReasons[k] {
			k = "another reason"
		}
		reasons[k] += n
	}
	rep.OtherShell.AsksByReason = reasons
	if !shareVerRe.MatchString(rep.Applygate) {
		rep.Applygate = "unknown"
	}
	if b := rep.Boundary; b != nil {
		for k := range b.Checks {
			if k != "L1" && k != "L2" && k != "L3" {
				return rep, fmt.Errorf("boundary check level %q is not L1, L2 or L3", k)
			}
		}
		if b.Level > 3 {
			return rep, fmt.Errorf("boundary level %d is above 3", b.Level)
		}
	}
	return rep, nil
}

// checkCounts rejects a negative or huge count anywhere in a report.
func checkCounts(v reflect.Value, path string) error {
	switch v.Kind() {
	case reflect.Pointer:
		if !v.IsNil() {
			return checkCounts(v.Elem(), path)
		}
	case reflect.Struct:
		for i := range v.NumField() {
			name := strings.Split(v.Type().Field(i).Tag.Get("json"), ",")[0]
			if err := checkCounts(v.Field(i), strings.TrimPrefix(path+"."+name, ".")); err != nil {
				return err
			}
		}
	case reflect.Map:
		for _, k := range v.MapKeys() {
			if err := checkCounts(v.MapIndex(k), path+"."+fmt.Sprint(k.Interface())); err != nil {
				return err
			}
		}
	case reflect.Int:
		if n := v.Int(); n < 0 || n > maxShareCount {
			return fmt.Errorf("%s is %d", path, n)
		}
	}
	return nil
}

// Merge adds up reports from several machines. They must cover the same
// number of days: adding a week to a month would say nothing.
func Merge(reports []ShareReport) (Merged, error) {
	if len(reports) == 0 {
		return Merged{}, errors.New("no reports to add up")
	}
	m := Merged{
		ShareReport:    ShareReport{Schema: ShareSchema, Days: reports[0].Days},
		Machines:       len(reports),
		Versions:       map[string]int{},
		BoundaryLevels: map[string]int{"L0": 0, "L1": 0, "L2": 0, "L3": 0, "not_checked": 0, "none": 0},
	}
	t := &m.ShareReport
	t.Sessions = map[string]int{"claude": 0, "codex": 0}
	t.OtherShell.AsksByAgent = map[string]int{"claude": 0, "codex": 0}
	t.OtherShell.AsksByReason = map[string]int{}
	lowest := -1
	var checks map[string]ShareChecks
	var creds *ShareCreds
	for i, r := range reports {
		if r.Days != t.Days {
			return Merged{}, fmt.Errorf("report %d covers %s and report 1 covers %s; run every scan with the same --days",
				i+1, Window(r.Days), Window(t.Days))
		}
		m.Versions[r.Applygate]++
		addMap(t.Sessions, r.Sessions)
		t.CompressedNotRead += r.CompressedNotRead
		t.ToolCalls += r.ToolCalls
		t.Judged += r.Judged
		t.DirectoryGone += r.DirectoryGone
		t.DecisionFailed += r.DecisionFailed
		t.Repositories += r.Repositories
		t.ReposTrustedConfig += r.ReposTrustedConfig

		a, b := &t.Infrastructure, r.Infrastructure
		a.Total, a.Block, a.Ask, a.Allow = a.Total+b.Total, a.Block+b.Block, a.Ask+b.Ask, a.Allow+b.Allow
		a.SavedPlans, a.Changes, a.ChangesProtected = a.SavedPlans+b.SavedPlans, a.Changes+b.Changes, a.ChangesProtected+b.ChangesProtected
		g := &t.GuardFiles
		g.Total, g.Block, g.Ask = g.Total+r.GuardFiles.Total, g.Block+r.GuardFiles.Block, g.Ask+r.GuardFiles.Ask
		s, o := &t.OtherShell, r.OtherShell
		s.Total, s.Ask, s.Allow, s.AsksNoConfig = s.Total+o.Total, s.Ask+o.Ask, s.Allow+o.Allow, s.AsksNoConfig+o.AsksNoConfig
		addMap(s.AsksByAgent, o.AsksByAgent)
		addMap(s.AsksByReason, o.AsksByReason)

		switch bd := r.Boundary; {
		case bd == nil:
			m.BoundaryLevels["none"]++
		case !bd.Checked:
			m.BoundaryLevels["not_checked"]++
		default:
			m.BoundaryLevels[fmt.Sprintf("L%d", bd.Level)]++
			if lowest < 0 || bd.Level < lowest {
				lowest = bd.Level
			}
			if checks == nil {
				checks = map[string]ShareChecks{"L1": {}, "L2": {}, "L3": {}}
			}
			for k, c := range bd.Checks {
				x := checks[k]
				x.OK, x.Attested, x.Failed, x.NotVerified = x.OK+c.OK, x.Attested+c.Attested, x.Failed+c.Failed, x.NotVerified+c.NotVerified
				checks[k] = x
			}
			if c := bd.Credentials; c != nil {
				if creds == nil {
					creds = &ShareCreds{}
				}
				creds.OK, creds.Fail, creds.Unchecked, creds.Unplaced = creds.OK+c.OK, creds.Fail+c.Fail, creds.Unchecked+c.Unchecked, creds.Unplaced+c.Unplaced
			}
		}
	}
	if lowest >= 0 {
		t.Boundary = &ShareBoundary{Checked: true, Level: lowest, Credentials: creds, Checks: checks}
	} else if m.BoundaryLevels["not_checked"] > 0 {
		t.Boundary = &ShareBoundary{}
	}
	var vs []string
	for v := range m.Versions {
		vs = append(vs, v)
	}
	sort.Strings(vs)
	t.Applygate = strings.Join(vs, ", ")
	return m, nil
}

func addMap(dst, src map[string]int) {
	for k, n := range src {
		dst[k] += n
	}
}

// Window says which sessions a report covers: "the last 30 days" or
// "every session kept".
func Window(days int) string {
	if days > 0 {
		return fmt.Sprintf("the last %d days", days)
	}
	return "every session kept"
}

// RenderText writes the merged counts in the form of `scan --share`.
func (m Merged) RenderText(w io.Writer) { m.ShareReport.writeText(w, &m) }

// RenderJSON writes the merged counts as one JSON object.
func (m Merged) RenderJSON(w io.Writer) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(m)
}
