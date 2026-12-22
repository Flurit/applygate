package scan

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func shareFixture(level int) ShareReport {
	return ShareReport{
		Schema: ShareSchema, Applygate: "0.10.0", Days: 7,
		Sessions: map[string]int{"claude": 3, "codex": 1}, CompressedNotRead: 5, ToolCalls: 40, Judged: 38, Repositories: 2,
		Infrastructure: ShareInfra{Total: 5, Block: 2, Ask: 1, Allow: 2, Changes: 3, ChangesProtected: 2},
		GuardFiles:     ShareGuard{Total: 1, Block: 1},
		OtherShell: ShareShell{Total: 20, Ask: 4, Allow: 16, AsksNoConfig: 2,
			AsksByAgent:  map[string]int{"claude": 3, "codex": 1},
			AsksByReason: map[string]int{"code that an interpreter runs": 4}},
		Boundary: &ShareBoundary{Checked: true, Level: level,
			Checks: map[string]ShareChecks{"L1": {OK: 1}, "L2": {NotVerified: 1}, "L3": {NotVerified: 3}}},
	}
}

func readShareString(t *testing.T, s string) (ShareReport, error) {
	t.Helper()
	return ReadShare(strings.NewReader(s))
}

func TestMergeAddsUpAndKeepsTheLowestLevel(t *testing.T) {
	none := shareFixture(0)
	none.Boundary = nil
	m, err := Merge([]ShareReport{shareFixture(2), shareFixture(1), none})
	if err != nil {
		t.Fatal(err)
	}
	if m.Machines != 3 || m.Infrastructure.Block != 6 || m.Sessions["claude"] != 9 || m.OtherShell.AsksByReason["code that an interpreter runs"] != 12 {
		t.Errorf("sums are wrong: %+v", m)
	}
	if m.Boundary == nil || m.Boundary.Level != 1 || m.Boundary.Checks["L3"].NotVerified != 6 {
		t.Errorf("boundary: %+v", m.Boundary)
	}
	if l := m.BoundaryLevels; l["L1"] != 1 || l["L2"] != 1 || l["none"] != 1 {
		t.Errorf("levels: %v", l)
	}
	var b bytes.Buffer
	if err := m.RenderJSON(&b); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"machines": 3`, `"applygate": "0.10.0"`, `"boundary_levels"`} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("missing %s in %s", want, b.String())
		}
	}
	if m.CompressedNotRead != 15 {
		t.Errorf("compressed files not read: %d", m.CompressedNotRead)
	}
	b.Reset()
	m.RenderText(&b)
	if !strings.Contains(b.String(), "not read         15 compressed session files") {
		t.Errorf("the merged text does not say what was not read:\n%s", b.String())
	}
	if !strings.Contains(b.String(), "In the last 7 days on 3 machines, agents issued 15 infrastructure commands: applygate would block 6 and ask about 3") {
		t.Errorf("headline:\n%s", b.String())
	}
}

func TestMergeRefusesDifferentWindows(t *testing.T) {
	month := shareFixture(0)
	month.Days = 30
	if _, err := Merge([]ShareReport{shareFixture(0), month}); err == nil || !strings.Contains(err.Error(), "--days") {
		t.Errorf("err = %v", err)
	}
	if _, err := Merge(nil); err == nil {
		t.Error("no reports merged without an error")
	}
}

func TestReadShareChecksWhatOthersSend(t *testing.T) {
	good, _ := json.Marshal(shareFixture(1))
	if _, err := readShareString(t, string(good)); err != nil {
		t.Fatalf("a report scan wrote is refused: %v", err)
	}
	for name, s := range map[string]string{
		"schema":        `{"schema": 2}`,
		"negative":      `{"schema": 1, "tool_calls": -1}`,
		"huge":          `{"schema": 1, "infrastructure": {"block": 9999999999999999}}`,
		"agent":         `{"schema": 1, "sessions": {"<b>x</b>": 1}}`,
		"level":         `{"schema": 1, "boundary": {"checked": true, "level": 7}}`,
		"check":         `{"schema": 1, "boundary": {"checked": true, "checks": {"L9": {}}}}`,
		"merged":        `{"schema": 1, "machines": 3}`,
		"not json":      `schema: 1`,
		"days":          `{"schema": 1, "days": -3}`,
		"map count":     `{"schema": 1, "other_shell": {"asks_by_reason": {"another reason": -2}}}`,
		"unknown agent": `{"schema": 1, "sessions": {"click-this-link": 1}}`,
		"two reports":   string(good) + string(good),
		"trailing":      string(good) + "x",
	} {
		if _, err := readShareString(t, s); err == nil {
			t.Errorf("%s: %s was accepted", name, s)
		}
	}
	r, err := readShareString(t, `{"schema": 1, "applygate": "<img>", "other_shell": {"asks_by_reason": {"<script>": 2, "another reason": 1}}}`)
	if err != nil {
		t.Fatal(err)
	}
	if r.Applygate != "unknown" || len(r.OtherShell.AsksByReason) != 1 || r.OtherShell.AsksByReason["another reason"] != 3 {
		t.Errorf("unknown text kept: %+v", r)
	}
	for v, want := range map[string]string{"0.10.0": "0.10.0", "v0.11.0-rc.1": "v0.11.0-rc.1", "dev": "dev",
		"visit-evil-example-com-now": "unknown", "1.2.3-" + strings.Repeat("x", 40): "unknown"} {
		r, err := readShareString(t, `{"schema": 1, "applygate": "`+v+`"}`)
		if err != nil || r.Applygate != want {
			t.Errorf("version %q read as %q (%v), want %q", v, r.Applygate, err, want)
		}
	}
	if _, err := readShareString(t, `{"schema": 1, "sessions": {"claude": 1, "gemini": 2}}`); err != nil {
		t.Errorf("an agent applygate knows is refused: %v", err)
	}
}

// Every kind ShareReason gives is one ReadShare keeps.
func TestShareReasonsAreKnownToMerge(t *testing.T) {
	for _, why := range []string{"the variable X", "the program foo", "the subcommand x", "source of a file that cannot be read",
		"a loop or conditional", "program name cannot be resolved", "eval of x", "git x", "something else"} {
		if k := ShareReason(why); !shareReasons[k] {
			t.Errorf("ShareReason(%q) = %q, which merge does not know", why, k)
		}
	}
}
