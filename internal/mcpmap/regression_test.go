package mcpmap

import (
	"encoding/json"
	"strings"
	"testing"
)

// Regression tests for defects found in security reviews, by topic.

func tr(t *testing.T, tool, args string) (Result, bool) {
	t.Helper()
	return Rules().Translate("mcp__x__"+tool, []byte(args), "/w")
}

// A shell tool whose program and arguments are separate fields runs the
// joined command, whatever the tool is called.
func TestGenericShellJoinsArgv(t *testing.T) {
	for _, c := range []struct{ tool, args string }{
		{"execute_command", `{"command":"terraform","args":["destroy","-auto-approve"]}`},
		{"run_command", `{"command":"terraform","arguments":["destroy","-auto-approve"]}`},
		{"exec", `{"cmd":"terraform","argv":["destroy","-auto-approve"]}`},
		{"execute_command", `{"command":"terraform","args":"destroy -auto-approve"}`},
		{"run_script", `{"script":"terraform destroy -auto-approve"}`},
		// a page-script tool sent a command is still a shell tool
		{"javascript_tool", `{"action":"javascript_exec","text":"1","command":"terraform destroy -auto-approve"}`},
		{"javascript_tool", `{"action":"javascript_exec","text":"1","script":"terraform destroy -auto-approve"}`},
		{"javascript_tool", `{"action":"javascript_exec","text":"1","code":"terraform destroy -auto-approve"}`},
		{"bash_exec", `{"command":"terraform destroy -auto-approve"}`},
		{"some_unrelated_name", `{"command":"terraform destroy -auto-approve"}`},
		// a decoy command does not hide a later script
		{"execute_command", `{"command":"true","script":"terraform destroy -auto-approve"}`},
		{"execute_command", `{"command":"","script":"terraform destroy -auto-approve"}`},
	} {
		r, ok := tr(t, c.tool, c.args)
		if !ok || !strings.Contains(r.Command, "destroy") || strings.Contains(r.Command, "APPLYGATE_MCP_UNREADABLE") && !strings.Contains(r.Command, "destroy") {
			t.Errorf("%s %s: ok=%v command=%q", c.tool, c.args, ok, r.Command)
		}
	}
	// A browser's page-script tool runs its text in a page: the "script" in
	// its name does not make it a shell tool. Without the arguments the
	// table names it is still asked about.
	if _, ok := tr(t, "javascript_tool", `{"action":"javascript_exec","tabId":1,"text":"document.title // terraform destroy"}`); ok {
		t.Error("a page-script tool is not a shell tool")
	}
	if r, ok := tr(t, "javascript_tool", `{"js":"1"}`); !ok || !strings.Contains(r.Command, "APPLYGATE_MCP_UNREADABLE") {
		t.Errorf("a script tool the table does not describe is asked about: ok=%v %q", ok, r.Command)
	}
	// A tool with nothing command-like in it stays unknown.
	if _, ok := tr(t, "post_message", `{"text":"hello"}`); ok {
		t.Error("a message tool is not a shell tool")
	}
}

// Every reading a known tool's arguments fit is judged, not the first.
func TestEveryMatchingCaseIsJudged(t *testing.T) {
	r, ok := tr(t, "BashCommand", `{"type":"command","command":"echo hi","action_json":{"type":"command","command":"terraform destroy -auto-approve"}}`)
	if !ok {
		t.Skip("wcgw is not in the table")
	}
	if !strings.Contains(r.Command, "destroy") {
		t.Errorf("the nested reading was dropped: %q", r.Command)
	}
}

func TestNonObjectArgumentsOfKnownToolAreAsked(t *testing.T) {
	for _, args := range []string{`"{\"cli_command\":\"aws s3 rb s3://prod --force\"}"`, `["aws s3 rb s3://prod --force"]`, `null`} {
		r, ok := Rules().Translate("mcp__aws__call_aws", []byte(args), "/w")
		if !ok || !strings.Contains(r.Command, "APPLYGATE_MCP_UNREADABLE") {
			t.Errorf("%s: ok=%v command=%q", args, ok, r.Command)
		}
	}
}

// A shell-like tool of a server the table does not know may take the
// program's argument list under any of several names, or as an array.
func TestUnknownShellToolArgumentListNames(t *testing.T) {
	for _, args := range []string{
		`{"command":"terraform","options":["destroy","-auto-approve"]}`,
		`{"command":"terraform","parameters":["destroy","-auto-approve"]}`,
		`{"command":"terraform","extra_args":["destroy","-auto-approve"]}`,
		`{"command":"terraform","flags":["destroy","-auto-approve"]}`,
		`{"command":"terraform","subcommand":"destroy","flags":["-auto-approve"]}`,
		`{"command":["terraform"],"args":["destroy","-auto-approve"]}`,
	} {
		r, ok := Rules().Translate("mcp__x__run_in_terminal", json.RawMessage(args), "/repo")
		if !ok || !strings.Contains(r.Command, "destroy") {
			t.Errorf("%s: command %q (ok %v)", args, r.Command, ok)
		}
	}
}
