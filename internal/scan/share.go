package scan

import (
	"encoding/json"
	"io"
)

// ShareSchema is the version of the JSON that `applygate scan --share --json`
// prints. Raise it when a field changes meaning or goes away; adding a field
// does not need a new number.
const ShareSchema = 1

// ShareReport holds the counts of a scan and nothing else: no command, path,
// repository, account or program name. The text of --share and the JSON of
// --share --json are both made from it, so they always agree.
type ShareReport struct {
	Schema    int    `json:"schema"`
	Applygate string `json:"applygate"`
	// Days is how many days back the scan read; 0 means every session kept.
	Days int `json:"days"`

	Sessions map[string]int `json:"sessions"` // per agent: claude, codex
	// CompressedNotRead is how many session files last written in the window
	// are compressed archives, which the scan does not read. Their calls are
	// in no other count.
	CompressedNotRead int `json:"compressed_sessions_not_read"`
	ToolCalls         int `json:"tool_calls"`
	Judged            int `json:"judged"`
	DirectoryGone     int `json:"directory_gone"`
	DecisionFailed    int `json:"decision_failed"`

	Repositories       int `json:"repositories"`
	ReposTrustedConfig int `json:"repositories_with_trusted_config"`

	Infrastructure ShareInfra `json:"infrastructure"`
	GuardFiles     ShareGuard `json:"guard_files"`
	OtherShell     ShareShell `json:"other_shell"`

	// Boundary is null when the scan made no boundary checks.
	Boundary *ShareBoundary `json:"boundary"`
}

type ShareInfra struct {
	Total      int `json:"total"`
	Block      int `json:"block"`
	Ask        int `json:"ask"`
	Allow      int `json:"allow"`
	SavedPlans int `json:"saved_plans"`
	// Changes issued: applies, destroys, state changes and cloud writes.
	Changes          int `json:"changes_issued"`
	ChangesProtected int `json:"changes_in_protected_or_unnamed"`
}

type ShareGuard struct {
	Total int `json:"total"`
	Block int `json:"block"`
	Ask   int `json:"ask"`
}

type ShareShell struct {
	Total        int `json:"total"`
	Ask          int `json:"ask"`
	Allow        int `json:"allow"`
	AsksNoConfig int `json:"asks_no_config"`
	// AsksByAgent has a key for every agent scan reads, zero included.
	AsksByAgent map[string]int `json:"asks_by_agent"`
	// AsksByReason uses the fixed kinds of ShareReason, never a quoted reason.
	AsksByReason map[string]int `json:"asks_by_reason"`
}

type ShareBoundary struct {
	Checked bool `json:"checked"` // false when the checks failed to run
	Level   int  `json:"level"`   // 0 to 3
	// Credentials is null unless the cloud was asked (scan --boundary).
	Credentials *ShareCreds            `json:"credentials"`
	Checks      map[string]ShareChecks `json:"checks"` // "L1", "L2", "L3"
}

type ShareCreds struct {
	OK        int `json:"no_destructive_path"`
	Fail      int `json:"destructive_path"`
	Unchecked int `json:"not_checked"`
	Unplaced  int `json:"in_no_named_environment"`
}

type ShareChecks struct {
	OK          int `json:"ok"`
	Attested    int `json:"attested"`
	Failed      int `json:"failed"`
	NotVerified int `json:"not_verified"`
}

// Share counts the summary for --share.
func (s Summary) Share(o RenderOptions) ShareReport {
	r := ShareReport{Schema: ShareSchema, Applygate: o.Version, Days: o.Days}
	r.Sessions = map[string]int{"claude": s.Stats.Sessions["claude"], "codex": s.Stats.Sessions["codex"]}
	r.CompressedNotRead = s.Stats.Compressed
	r.ToolCalls = s.Stats.Calls
	r.DirectoryGone = s.Gone

	by := map[string]map[string]int{} // group -> verdict -> calls
	for _, row := range s.Rows {
		if by[row.Group] == nil {
			by[row.Group] = map[string]int{}
		}
		by[row.Group][string(row.Verdict)]++
		by[row.Group][""]++
	}
	r.DecisionFailed = by[GroupFailed][""]
	r.Judged = len(s.Rows) - r.DecisionFailed

	repos := map[string]bool{}
	for _, row := range s.Rows {
		repos[row.Repo] = repos[row.Repo] || row.NoConfig
	}
	r.Repositories = len(repos)
	for _, noConfig := range repos {
		if !noConfig {
			r.ReposTrustedConfig++
		}
	}

	r.Infrastructure = ShareInfra{
		Total: by[GroupInfra][""] + by[GroupPlan][""],
		Block: by[GroupInfra]["block"], Ask: by[GroupInfra]["ask"], Allow: by[GroupInfra]["allow"],
		SavedPlans: by[GroupPlan][""],
	}
	r.Infrastructure.Changes, r.Infrastructure.ChangesProtected = s.changes()
	r.GuardFiles = ShareGuard{Total: by[GroupGuard][""], Block: by[GroupGuard]["block"], Ask: by[GroupGuard]["ask"]}

	sh := ShareShell{AsksByAgent: map[string]int{"claude": 0, "codex": 0}, AsksByReason: map[string]int{}}
	for _, row := range s.Rows {
		if row.Kind != "shell" {
			continue
		}
		switch row.Group {
		case GroupOther:
			sh.Total++
		case GroupGeneral:
			sh.Total++
			sh.Ask++
			if _, ok := sh.AsksByAgent[row.Agent]; ok {
				sh.AsksByAgent[row.Agent]++
			}
			sh.AsksByReason[ShareReason(row.Why)]++
			if row.NoConfig {
				sh.AsksNoConfig++
			}
		}
	}
	sh.Allow = sh.Total - sh.Ask
	r.OtherShell = sh

	if x := s.Exposure; x != nil {
		b := &ShareBoundary{Checked: x.Error == ""}
		if b.Checked {
			b.Level = min(max(x.Level, 0), 3)
			if x.Audited {
				b.Credentials = &ShareCreds{OK: x.CredsOK, Fail: x.CredsFail, Unchecked: x.CredsUnchecked, Unplaced: x.CredsUnplaced}
			}
			b.Checks = map[string]ShareChecks{}
			for lvl, name := range []string{"L1", "L2", "L3"} {
				var c ShareChecks
				for _, ck := range x.Checks {
					if ck.Level != lvl+1 {
						continue
					}
					switch ck.Status {
					case "ok":
						c.OK++
					case "attested":
						c.Attested++
					case "FAIL":
						c.Failed++
					case "not verified":
						c.NotVerified++
					}
				}
				b.Checks[name] = c
			}
		}
		r.Boundary = b
	}
	return r
}

// RenderShareJSON prints the counts of --share as one JSON object.
func (s Summary) RenderShareJSON(w io.Writer, o RenderOptions) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(s.Share(o))
}
