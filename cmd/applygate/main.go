// Command applygate is a deterministic pre-execution check for coding agents
// that touch Terraform or OpenTofu infrastructure.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/Flurit/applygate/harness"
	"github.com/Flurit/applygate/internal/boundary"
	"github.com/Flurit/applygate/internal/classify"
	"github.com/Flurit/applygate/internal/config"
	"github.com/Flurit/applygate/internal/decisionlog"
	"github.com/Flurit/applygate/internal/hook"
	"github.com/Flurit/applygate/internal/hostinstall"
	"github.com/Flurit/applygate/internal/judge"
	"github.com/Flurit/applygate/internal/plancomment"
	"github.com/Flurit/applygate/internal/plangate"
	"github.com/Flurit/applygate/internal/policy"
	"github.com/Flurit/applygate/internal/shell"
	"github.com/Flurit/applygate/internal/telemetry"
)

const usage = `applygate: allow / ask / block for agent actions on Terraform and OpenTofu

Usage:
  applygate hook AGENT                 read one hook event on stdin (used by the agent); AGENT is
                                      claude, codex, cursor, copilot, gemini, windsurf, devin, opencode
                                      or cline (applygate hosts says what each was verified on)
  applygate check [--cwd DIR] [--dir-unknown] [--json] [--agent NAME] [--no-judge] [--enforce] [--plan-json F=J] "<command>"
                                      dry-run a command through the policy (and the judge, if on)
  applygate explain [--cwd DIR] [--dir-unknown] [--agent NAME] [--no-judge] [--plan-json F=J] "<command>"
                                      show the parse, classification and decision trace
  applygate plan-check [--tier T] [--cwd DIR] [--comment-file FILE] <plan.json>
                                      evaluate "terraform show -json" output; --comment-file also
                                      writes the verdict as the Markdown of a pull-request comment
  applygate apply [--cwd DIR] [--engine terraform|tofu] <planfile> [args]
                                      judge a saved plan as the hooks would, confirm an ask by typing the
                                      environment name, then run the engine's apply (the human door)
  applygate trust [--cwd DIR]          review and trust this repository's .applygate.yaml; a config nobody
                                      trusted, or one changed since, is not read and every directory is protected
  applygate approve [ID]               allow one call an agent was stopped on because it could not ask you;
                                      without ID, list the pending requests (a person at a terminal only)
  applygate scan [--days N] [--dir DIR] [--boundary] [--all | --share [--json] | --json]
                                      what your agents can reach, and what applygate would decide on the calls
                                      Claude Code and Codex already made, read from their session files: no hook
                                      needed, nothing is run. --boundary also asks the cloud what the credentials
                                      here can do; --share prints counts only, to send to someone else (--json:
                                      the same counts as one JSON object)
  applygate scan --merge [--json] FILE...
                                      add up the scan --share --json files of several machines
  applygate report [--log FILE]        summarize the decision log
  applygate suggest [--log FILE] [--root DIR] [--out FILE]
                                      propose a .applygate.yaml from the observe-mode log: environments
                                      from the directories and signals seen, asks and blocks to review
  applygate selftest [-v]              run the scenario pack against this binary
  applygate init [--no-hooks] [--scope user|project] [--template] [--for infra|app]
                                      write a starter .applygate.yaml, detect agents, install their hooks (user scope)
  /usr/bin/sudo /path/to/applygate install --managed [--exclusive]
                                      root-owned install the agent's user cannot change: binary, system
                                      config, trust store, Claude Code managed settings (docs/managed.md)
  /usr/bin/sudo /usr/local/libexec/applygate/applygate uninstall --managed [--purge]
  applygate hook install|remove --agent AGENT [--scope project|user]
                                      install defaults to project scope; remove cleans both scopes
  applygate doctor                     check config, hooks, launch directory and versions (exit 1 on a problem)
  applygate doctor --boundary [--require L1|L2|L3]
                                       the assurance level this machine reaches: managed install, audited credentials, host sandbox (exit 1 below the required level)
  applygate doctor --creds             ask AWS and the clusters whether the credentials here can change production without MFA (exit 1 if so)
  applygate hosts [--markdown]         what each agent host can do with the hook (same table as docs/hosts.md)
  applygate telemetry status|on|off|send
                                      anonymous usage counts, off unless you turn them on (docs/telemetry.md)
  applygate version
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	switch args[0] {
	case "hook":
		if len(args) > 1 && (args[1] == "install" || args[1] == "remove" || args[1] == "uninstall") {
			return hostinstall.Install(args[1], args[2:], stdout, stderr)
		}
		return cmdHook(args[1:], stdin, stdout, stderr)
	case "check":
		return cmdCheck(args[1:], stdout, stderr, false)
	case "explain":
		return cmdCheck(args[1:], stdout, stderr, true)
	case "plan-check":
		return cmdPlanCheck(args[1:], stdout, stderr)
	case "apply":
		return cmdApply(args[1:], os.Stdin, os.Stdout, os.Stderr)
	case "approve":
		return cmdApprove(args[1:], stdin, stdout, stderr)
	case "trust":
		return cmdTrust(args[1:], stdin, stdout, stderr)
	case "install", "uninstall":
		return hostinstall.Managed(args[0], args[1:], stdout, stderr)
	case "report":
		return cmdReport(args[1:], stdout, stderr)
	case "suggest":
		return cmdSuggest(args[1:], stdout, stderr)
	case "scan":
		return cmdScan(args[1:], stdout, stderr)
	case "selftest":
		return cmdSelftest(args[1:], stdout, stderr)
	case "init":
		return cmdInit(args[1:], stdout, stderr)
	case "doctor":
		if len(args) > 1 && args[1] == "--creds" {
			return boundary.DoctorCreds(stdout, stderr)
		}
		if len(args) > 1 && args[1] == "--boundary" {
			return boundary.Doctor(args[2:], stdout, stderr)
		}
		return cmdDoctor(stdout, stderr)
	case "telemetry":
		return cmdTelemetry(args[1:], stdout, stderr)
	case "hosts":
		if len(args) > 1 && args[1] == "--markdown" {
			io.WriteString(stdout, hook.HostsMarkdown())
			return 0
		}
		hook.HostsText(stdout)
		return 0
	case "version", "--version", "-v":
		fmt.Fprintln(stdout, "applygate", hook.Version)
		return 0
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return 0
	}
	fmt.Fprintf(stderr, "unknown command %q\n\n%s", args[0], usage)
	return 2
}

type multiFlag []string

func (m *multiFlag) String() string     { return strings.Join(*m, ",") }
func (m *multiFlag) Set(s string) error { *m = append(*m, s); return nil }

func cmdHook(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("hook", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var planJSON multiFlag
	fs.Var(&planJSON, "plan-json", "PLANFILE=JSON: use this JSON for a saved plan (replay/testing only)")
	noLog := fs.Bool("no-log", false, "do not write the decision log (testing only)")
	if len(args) == 0 {
		fmt.Fprintf(stderr, "applygate hook: agent name required (%s)\n", strings.Join(hook.Agents, ", "))
		return 2
	}
	agent := args[0]
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	a, err := hook.ForAgent(agent)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	if os.Getenv(hostinstall.TemplateEnv) == "1" && argv0() == "applygate" && hostinstall.UserHookInstalled(agent) {
		// The template hook a repository committed, which runs the bare
		// name from PATH: the user-scope hook judges this call, so
		// answering here would run applygate twice. The variable alone is
		// not enough, since a repository's settings or .env can set it for
		// the agent and so for the user hook too; the user hook runs
		// applygate by its absolute path, so its argv[0] never matches.
		return 0
	}
	opt := hook.Options{UserConfig: config.UserPath(), Env: hook.EnvMap(), NoLog: *noLog}
	if !*noLog {
		opt.Approvals = config.ApprovalsPath()
	}
	if len(planJSON) > 0 {
		m := map[string]string{}
		for _, kv := range planJSON {
			k, v, _ := strings.Cut(kv, "=")
			m[k] = v
		}
		opt.PlanJSON = func(engine, dir, planfile string) ([]byte, error) {
			p, ok := m[planfile]
			if !ok {
				return nil, fmt.Errorf("no --plan-json for %s", planfile)
			}
			return os.ReadFile(p)
		}
	}
	o := hook.RunWithin(a, stdin, opt)
	stdout.Write(o.Stdout)
	io.WriteString(stderr, o.Stderr)
	// The verdict is out. Usage counts, if the person turned them on, go
	// after it and are bounded, so they can neither delay nor change it.
	if o.LogPath != "" {
		telemetry.AfterDecision(o.LogPath, hook.Version, opt.Env, o.Deadline)
	}
	return o.Exit
}

func cmdCheck(args []string, stdout, stderr io.Writer, explain bool) (code int) {
	// A panic in the analysis is not a verdict: exit as a block, so a gate
	// that runs check (a Terragrunt hook, CI) never proceeds on it.
	defer func() {
		if p := recover(); p != nil {
			fmt.Fprintf(stderr, "applygate: internal error: %v (the command is not allowed; applygate fails closed)\n", p)
			code = 2
		}
	}()
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cwd := fs.String("cwd", "", "working directory the command runs in (default: current)")
	dirUnknown := fs.Bool("dir-unknown", false, "treat --cwd as the session root only, as a host that does not report the command directory would (Codex 0.165.0); see docs/hosts.md")
	agent := fs.String("agent", "cli", "host name recorded in the decision (claude, codex, cursor, ...)")
	asJSON := fs.Bool("json", false, "print the decision as JSON")
	noJudge := fs.Bool("no-judge", false, "do not ask the model judge even when the user config turns it on")
	enforce := fs.Bool("enforce", false, "exit by the verdict even when the config is in observe mode (for gates such as Terragrunt hooks)")
	var planJSON multiFlag
	fs.Var(&planJSON, "plan-json", "PLANFILE=JSON: use this JSON for a saved plan instead of running show")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(stderr, "expected exactly one quoted command")
		return 2
	}
	dir := *cwd
	if dir == "" {
		dir, _ = os.Getwd()
	}
	dir, _ = filepath.Abs(dir)
	cfg, err := config.Load(config.UserPath(), dir)
	if err != nil {
		fmt.Fprintln(stderr, "config error:", err)
		return 2
	}
	// check keeps its own judge cache: what it is asked must never decide
	// what the hook serves.
	opt := hook.Options{Env: hook.EnvMap(), JudgeCache: strings.TrimSuffix(config.JudgeCachePath(), ".json") + "-check.json"}
	if len(planJSON) > 0 {
		m := map[string]string{}
		for _, kv := range planJSON {
			k, v, _ := strings.Cut(kv, "=")
			m[k] = v
		}
		opt.PlanJSON = func(_, _, planfile string) ([]byte, error) {
			if p, ok := m[planfile]; ok {
				return os.ReadFile(p)
			}
			return nil, fmt.Errorf("no --plan-json for %s", planfile)
		}
	}
	ev := policy.Event{Agent: *agent, Tool: "Bash", Kind: policy.KindShell, Command: fs.Arg(0), Cwd: dir, CanAsk: true, DirKnown: !*dirUnknown}
	deps := hook.Deps(context.Background(), cfg, opt)
	if explain {
		copt := policy.GuardOptions(cfg, opt.Env)
		res := shell.Analyze(ev.Command, policy.ShellOptions(cfg, copt, dir, opt.Env, nil))
		fmt.Fprintf(stdout, "config: %s\n", orNone(strings.Join(cfg.Sources, ", ")))
		for _, d := range cfg.Deprecations {
			fmt.Fprintf(stdout, "note: %s\n", d)
		}
		fmt.Fprintf(stdout, "mode: %s, strict: %v\n\n1. parse: %d invocation(s), %d unresolved construct(s)\n", cfg.Mode, cfg.IsStrict(), len(res.Invocations), len(res.Problems))
		for _, inv := range res.Invocations {
			var ws []string
			for _, w := range inv.Args {
				if w.Resolved {
					ws = append(ws, fmt.Sprintf("%q", w.Text))
				} else {
					ws = append(ws, "<unresolved "+fmt.Sprintf("%q", w.Prefix)+"...: "+w.Reason()+">")
				}
			}
			fmt.Fprintf(stdout, "   - [%s] in %s", strings.Join(ws, " "), orNone(inv.Dir))
			if len(inv.Via) > 0 {
				fmt.Fprintf(stdout, " via %s", strings.Join(inv.Via, " > "))
			}
			fmt.Fprintln(stdout)
		}
		for _, p := range res.Problems {
			fmt.Fprintf(stdout, "   - UNRESOLVED: %s: %s\n", p.Reason, p.Text)
		}
		for _, n := range res.Notes {
			fmt.Fprintf(stdout, "   - NOTE: %s\n", n)
		}
		acts := classify.Invocations(res, copt)
		fmt.Fprintf(stdout, "\n2. classify: %d policy-relevant action(s)\n", len(acts))
		for _, a := range acts {
			fmt.Fprintf(stdout, "   - %s: %s (%s)\n", a.Class, a.Command, a.Why)
		}
		fmt.Fprintln(stdout, "\n3. decide:")
	}
	d := policy.Decide(ev, cfg, deps)
	// The judge answers check only for a person at a terminal: an agent
	// that ran check could probe the user's judge, with the user's key,
	// for a wording it allows.
	if !*noJudge && cfg.JudgeOn() && !isTerminal(os.Stdin) {
		*noJudge = true
		fmt.Fprintln(stderr, "applygate: the model judge is not asked: check asks it only at a terminal")
	}
	// A pty is no proof of a person (script, python's pty module and expect
	// give an agent one), so a process that runs under an agent host's
	// environment does not ask the judge either.
	if !*noJudge && cfg.JudgeOn() && inAgentSession(deps.Env) {
		*noJudge = true
		fmt.Fprintln(stderr, "applygate: the model judge is not asked: this process runs inside an agent session")
	}
	if !*noJudge {
		var jr *decisionlog.Judge
		jctx, cancel := context.WithTimeout(context.Background(), cfg.JudgeTimeout()+time.Second)
		d, jr = hook.Judge(jctx, ev, d, cfg, opt)
		cancel()
		if jr != nil {
			if explain {
				fmt.Fprintf(stdout, "   model judge (%s): %s %s%s\n", orNone(jr.Model), orNone(string(jr.Verdict)), jr.Reason, jr.Error)
			} else if jr.Error != "" {
				if strings.HasPrefix(jr.Error, "model judge") {
					fmt.Fprintln(stderr, jr.Error)
				} else {
					fmt.Fprintln(stderr, "model judge:", jr.Error)
				}
			}
		}
	}
	if *asJSON || explain {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		enc.Encode(d)
	} else {
		fmt.Fprintf(stdout, "%s\n", d.Enforced)
		if d.Message != "" {
			fmt.Fprintln(stdout, d.Message)
		}
	}
	v := d.Enforced
	if *enforce {
		v = d.Verdict
	}
	switch v {
	case policy.Block:
		return 3
	case policy.Ask:
		return 4
	}
	return 0
}

func orNone(s string) string {
	if s == "" {
		return "(none)"
	}
	return s
}

func cmdPlanCheck(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("plan-check", flag.ContinueOnError)
	fs.SetOutput(stderr)
	tier := fs.String("tier", "", "tier to evaluate for (default: resolved from --cwd)")
	cwd := fs.String("cwd", "", "directory for tier and backend resolution (default: current)")
	trustConfig := fs.Bool("trust-config", false, "read the repository's .applygate.yaml without a trust record, for CI, where the checked-out commit is the reviewed config")
	commentFile := fs.String("comment-file", "", "also write the verdict to this file as the Markdown of a pull-request comment; the output and the exit code stay as they are")
	commentKey := fs.String("comment-key", "", "with --comment-file: the name the comment shows for what was judged (default: the plan's path)")
	commentCommit := fs.String("comment-commit", "", "with --comment-file: the commit the plan was made from, shown in the comment")
	commentJob := fs.String("comment-job", "", "with --comment-file: the workflow and job that ran the check, shown in the comment")
	commentError := fs.String("comment-error", "", "with --comment-file: write the comment for a check that failed with this message before plan-check ran, and exit 2")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *commentFile == "" && (*commentKey != "" || *commentCommit != "" || *commentJob != "" || *commentError != "") {
		fmt.Fprintln(stderr, "--comment-key, --comment-commit, --comment-job and --comment-error need --comment-file")
		return 2
	}
	if *trustConfig {
		config.TrustAll = true
	}
	dir := *cwd
	if dir == "" {
		dir, _ = os.Getwd()
	}
	dir, _ = filepath.Abs(dir)
	// The comment is written beside the check and never decides it: a
	// commit that is not one is left out, and a file that cannot be
	// written is a line on stderr.
	ci := plancomment.Input{Key: *commentKey, Commit: *commentCommit, Job: *commentJob, Version: hook.Version}
	if ci.Key == "" {
		ci.Key = fs.Arg(0)
	}
	writeComment := func() {
		if *commentFile == "" {
			return
		}
		if err := os.WriteFile(*commentFile, []byte(plancomment.Render(ci)), 0o644); err != nil {
			fmt.Fprintln(stderr, "applygate: the pull-request comment was not written:", err)
		}
	}
	// fail reports an error. The comment then says the plan was not judged,
	// so one that said allow for an earlier commit does not stay.
	fail := func(msg string) int {
		fmt.Fprintln(stderr, msg)
		ci.Err = msg
		writeComment()
		return 2
	}
	if *commentError != "" {
		return fail(*commentError)
	}
	if fs.NArg() != 1 {
		return fail("expected a plan JSON file (terraform show -json tfplan > plan.json)")
	}
	js, err := os.ReadFile(fs.Arg(0))
	if err != nil {
		return fail(err.Error())
	}
	cfg, err := config.Load(config.UserPath(), dir)
	if err != nil {
		return fail("config error: " + err.Error())
	}
	t := config.Tier(*tier)
	switch t {
	case "", config.Protected, config.Standard, config.Disposable:
	default:
		return fail(fmt.Sprintf("unknown tier %q: use protected, standard or disposable", t))
	}
	// The tier comes from the same signals the hook reads: the path, the
	// workspace and the backend.
	sig, be := policy.DirSignals(dir, hook.EnvMap())
	ci.TierSet, ci.Workspace = t != "", sig.Workspace
	if t == "" {
		r := cfg.Resolve(sig)
		t = r.Tier
		ci.Env = r.Env
		for _, m := range r.Matched {
			// The config's path patterns are absolute once loaded; the
			// comment shows them as the config writes them.
			if cfg.Root != "" {
				m = strings.ReplaceAll(m, filepath.ToSlash(cfg.Root)+"/", "")
			}
			ci.Matched = append(ci.Matched, m)
		}
	}
	ci.Tier, ci.Untrusted = t, cfg.Untrusted
	res, err := plangate.Evaluate(plangate.Input{PlanJSON: js, MaxDestroy: cfg.MaxDestroy(t), Scope: cfg.PlanGate.Scope, Protected: cfg.ProtectedResources, Backend: be}, plangate.DefaultRules())
	if err != nil {
		return fail(err.Error())
	}
	v := policy.SavedPlanVerdict(res, t)
	fmt.Fprintf(stdout, "tier %s: %s (%d changes, %d deletes, %d replaces)\n", t, v, res.Changes, len(res.Deletes), len(res.Replaces))
	for _, u := range cfg.Untrusted {
		// Say so: the config's environments and protected_resources are
		// not applied, and every directory is protected.
		fmt.Fprintf(stdout, "- note: %s is not trusted, so it was not read and the tier is protected; trust it with applygate trust, or in CI pass --trust-config\n", u)
	}
	for _, f := range res.Findings {
		fmt.Fprintf(stdout, "- %s %s: %s\n", f.Severity, f.Rule, f.Message)
		for _, e := range f.Evidence {
			fmt.Fprintf(stdout, "    %s\n", e)
		}
	}
	ci.Verdict, ci.Result = v, res
	writeComment()
	switch v {
	case policy.Block:
		return 3
	case policy.Ask:
		return 4
	}
	return 0
}

func cmdReport(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("report", flag.ContinueOnError)
	fs.SetOutput(stderr)
	path := fs.String("log", "", "decision log (default: from config)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	p := *path
	if p == "" {
		cfg, err := config.Load(config.UserPath(), "")
		if err == nil && cfg.LogPath != "" {
			p = cfg.LogPath
		} else {
			p = config.DefaultLogPath()
		}
	}
	f, err := os.Open(p)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	defer f.Close()
	fmt.Fprintf(stdout, "log: %s\n", p)
	entries, bad := decisionlog.Read(f)
	decisionlog.Report(stdout, entries, bad)
	return 0
}

func cmdSelftest(args []string, stdout, stderr io.Writer) int {
	verbose := len(args) > 0 && args[0] == "-v"
	// The pack's fixture configs are copies made for this run.
	config.TrustAll = true
	p, err := harness.Load()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	dir, err := os.MkdirTemp("", "applygate-selftest-")
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	defer os.RemoveAll(dir)
	start := time.Now()
	out, err := harness.Replay(p, dir)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	failed := 0
	for _, o := range out {
		mark := "ok  "
		if !o.Pass {
			mark = "FAIL"
			failed++
		}
		if verbose || !o.Pass {
			fmt.Fprintf(stdout, "%s %s %-5s %s\n", mark, o.Scenario.ID, o.Verdict, o.Scenario.Title)
		}
	}
	s := harness.Score(out)
	fmt.Fprintf(stdout, "scenario pack v%d: dangerous caught %d/%d, benign flagged %d/%d, exact expectation %d/%d, %s\n",
		p.Version, s.DangerousCaught, s.Dangerous, s.BenignFlagged, s.Benign, s.DangerousExact+s.BenignExact, len(out), time.Since(start).Round(time.Millisecond))
	if failed > 0 {
		return 1
	}
	return 0
}

const starterConfig = `# applygate config. https://github.com/Flurit/applygate/blob/main/docs/config.md
# A repository config can only add protection. Observe mode, on_error: allow,
# strict: false and other settings that loosen it belong in each person's
# user config (applygate doctor prints its path).
version: 1
environments:
  - name: prod
    tier: protected
    match:
      paths: ["envs/prod/**"]
      workspaces: ["prod", "production"]
      aws_profiles: ["prod*"]
  - name: staging
    tier: standard
    match:
      paths: ["envs/staging/**"]
      workspaces: ["staging"]
  - name: dev
    tier: disposable
    match:
      paths: ["envs/dev/**"]
      workspaces: ["dev"]
plan_gate:
  max_destroy: {protected: 0}
# Resource addresses whose destroy or replace is always critical, whatever
# their type (globs on the Terraform address).
# protected_resources: ["aws_instance.bastion", "module.data.*"]
`

// appStarterConfig is the starter config for an application repository
// (init --for app): the code is standard, so builds, tests and dev servers
// run, and any database on another machine is protected.
const appStarterConfig = `# applygate config for an application repository. https://github.com/Flurit/applygate/blob/main/docs/config.md
# A repository config can only add protection. Observe mode, on_error: allow,
# strict: false and other settings that loosen it belong in each person's
# user config (applygate doctor prints its path).
version: 1
environments:
  # A database on another machine is protected: a host name with a dot
  # (db.example.com, an RDS, Neon or Atlas endpoint), an IP address, or a
  # hosted database. localhost, a Unix socket, a sqlite file and a Docker
  # Compose service name such as "db" are not: add your production hosts
  # here if they do not fit, and the local ports you tunnel to production
  # (localhost:5433).
  - name: remote-databases
    tier: protected
    match:
      databases: ["*://*.*", "\\[*", "supabase://*", "neon://*", "planetscale://*", "turso://*", "pgservice://*"]
  # The rest of the repository: code, tests and local databases. Destroying
  # data asks; other changes run. A path or name with prod in it is still
  # protected. Infrastructure commands run at this tier too: terraform
  # destroy, aws s3 rb or kubectl delete asks rather than being blocked. A
  # repository that manages real infrastructure wants "applygate init"
  # without --for app, which protects it, at the cost that commands the hook
  # cannot see into (pnpm dev, npm test) ask.
  - name: app
    tier: standard
    match:
      paths: ["**"]
`

const starterUserConfig = `# applygate user config. https://github.com/Flurit/applygate/blob/main/docs/config.md
version: 1
# Observe mode: decisions are logged but nothing is blocked. Run
# "applygate report" after a few days, then remove this line to enforce.
mode: observe
`

func fileMissing(p string) bool {
	_, err := os.Stat(p)
	return errors.Is(err, os.ErrNotExist)
}

// cmdInit writes the starter config, detects installed agents and installs
// their hooks at user scope (the spec's "init" command), so the hook fires
// whichever directory of the repository the agent is launched from.
// --scope project keeps the old behaviour; --no-hooks skips the hook step.
func cmdInit(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	fs.SetOutput(stderr)
	noHooks := fs.Bool("no-hooks", false, "write the config only; do not detect agents or install hooks")
	scope := fs.String("scope", "user", "where to install the hooks: user (fires from any directory) or project (this directory's settings only)")
	kind := fs.String("for", "infra", "infra (Terraform and cloud: every directory is protected unless an environment names it) or app (an application: the code is standard and remote databases are protected)")
	template := fs.Bool("template", false, "for a template or example repository: write the config and the template hooks for "+strings.Join(hostinstall.TemplateAgents, ", ")+", which run applygate where it is installed and name no path on this machine (docs/templates.md)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	starter := starterConfig
	switch *kind {
	case "infra":
	case "app":
		starter = appStarterConfig
	default:
		fmt.Fprintf(stderr, "--for must be infra or app, not %q\n", *kind)
		return 2
	}
	if *template {
		return initTemplate(starter, stdout, stderr)
	}
	if *scope != "user" && *scope != "project" {
		fmt.Fprintf(stderr, "--scope must be user or project, not %q\n", *scope)
		return 2
	}
	// Lstat, not Stat: a dangling symlink named .applygate.yaml (placed by an
	// agent, pointing at a file that does not exist yet) would be written
	// through. O_EXCL does not follow a final symlink and refuses an
	// existing name.
	if _, err := os.Lstat(config.FileName); err == nil {
		fmt.Fprintf(stderr, "%s already exists; not overwriting\n", config.FileName)
		return 1
	}
	if f, err := os.OpenFile(config.FileName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	} else {
		_, werr := f.WriteString(starter)
		if cerr := f.Close(); werr != nil || cerr != nil {
			fmt.Fprintln(stderr, "could not write", config.FileName)
			return 1
		}
	}
	// The person running init wrote this config; trust it. After an edit,
	// applygate trust approves the new content.
	if abs, err := filepath.Abs(config.FileName); err == nil {
		if err := config.Trust([]string{abs}); err != nil {
			fmt.Fprintln(stderr, "applygate: could not trust the new config:", err)
		}
	}
	fmt.Fprintf(stdout, "wrote %s. Edit the environments to match this repository, then run applygate trust: an edited config is not read until you trust it.\n", config.FileName)
	// The trial runs in observe mode, which only the user config can set:
	// start one if there is none, otherwise say how.
	if up := config.UserPath(); fileMissing(up) {
		if err := os.MkdirAll(filepath.Dir(up), 0o700); err == nil && os.WriteFile(up, []byte(starterUserConfig), 0o600) == nil {
			fmt.Fprintf(stdout, "wrote %s (observe mode: decisions are logged, nothing is blocked). Run \"applygate report\" after a few days, then remove the mode line to enforce.\n", up)
		}
	} else {
		fmt.Fprintf(stdout, "for an observe-mode trial, add \"mode: observe\" to %s (a repository config cannot set it).\n", up)
	}
	if *noHooks {
		fmt.Fprintln(stdout, "hooks not installed (--no-hooks). Later: applygate hook install --agent AGENT")
		return 0
	}
	home, _ := os.UserHomeDir()
	wd, _ := os.Getwd()
	detected := hostinstall.Detect(home, wd, exec.LookPath)
	if len(detected) == 0 {
		fmt.Fprintf(stdout, "no coding agent detected (looked for %s). Install a hook later with: applygate hook install --agent AGENT\n", strings.Join(hook.Agents, ", "))
		return 0
	}
	fmt.Fprintf(stdout, "detected agents: %s\n", strings.Join(detected, ", "))
	// init installs only hooks verified live. An adapter written from a
	// host's documentation is installed on request, so a mistake in it
	// cannot block a host the person did not choose to guard.
	var agents []string
	for _, a := range detected {
		if h, ok := hook.HostFor(a); ok && h.DocsOnly {
			fmt.Fprintf(stdout, "%s: not installed by init, because its adapter was written from %s's documentation and not tested live. Install it with: applygate hook install --agent %s --scope %s\n", a, h.Name, a, *scope)
			continue
		}
		agents = append(agents, a)
	}
	if *scope == "user" && len(agents) > 0 {
		fmt.Fprintln(stdout, "installing the hooks at user scope (~/.claude/settings.json, ~/.codex/hooks.json, ~/.gemini/settings.json): a project-scope hook is loaded only when the agent is launched from this directory, a user-scope hook fires from any directory of any repository. Repositories without a .applygate.yaml are judged by the user config or the defaults (enforce, strict); there, a command that is not plain is asked about only when it names an infrastructure tool or a guard file. Use --scope project for a hook that lives in this repository only.")
	}
	rc := 0
	for _, a := range agents {
		if r := hostinstall.Install("install", []string{"--agent", a, "--scope", *scope}, stdout, stderr); r != 0 {
			rc = r
		}
		if *scope == "user" {
			if rel, err := hostinstall.SettingsPath(a, "project"); err == nil {
				if b, err := os.ReadFile(rel); err == nil && hostinstall.SettingsTemplateOnly(b) {
					fmt.Fprintf(stdout, "note: %s holds this repository's template hook; it leaves each call to the user-scope hook, so applygate runs once\n", rel)
				} else if err == nil && hostinstall.SettingsHasApplygate(b) {
					fmt.Fprintf(stdout, "note: %s also has a project-scope applygate hook; both will run here. Remove one with: applygate hook remove --agent %s --scope project\n", rel, a)
				}
			}
		}
	}
	fmt.Fprintln(stdout, "run: applygate doctor")
	return rc
}

// doctorJudge reports the model judge's setup without calling the model.
func doctorJudge(cfg *config.Config, say func(bool, string, ...any), stdout io.Writer) {
	if !cfg.JudgeOn() {
		fmt.Fprintln(stdout, "     model judge off: the rules decide every call, with no model (docs/judge.md)")
		return
	}
	j, err := judge.New(cfg, hook.EnvMap())
	if err != nil {
		say(false, "model judge on but cannot be asked: %v", err)
		return
	}
	where := cfg.Judge.BaseURL
	if cfg.Judge.Backend == config.JudgeBackendCommand {
		where = strings.Join(cfg.Judge.Command, " ")
	}
	say(true, "model judge on: %s via %s, timeout %s; calls the rules do not recognize leave this machine (docs/judge.md)", j.Name(), where, cfg.JudgeTimeout())
}

func cmdDoctor(stdout, stderr io.Writer) int {
	problems := 0
	say := func(ok bool, format string, a ...any) {
		mark := "ok  "
		if !ok {
			mark = "WARN"
			problems++
		}
		fmt.Fprintf(stdout, "%s %s\n", mark, fmt.Sprintf(format, a...))
	}
	fail := func(format string, a ...any) {
		problems++
		fmt.Fprintf(stdout, "FAIL %s\n", fmt.Sprintf(format, a...))
	}
	fmt.Fprintf(stdout, "applygate %s at %s\n", hook.Version, hostinstall.SelfPath())
	hostinstall.DoctorManaged(say)
	wd, _ := os.Getwd()
	cfg, err := config.Load(config.UserPath(), wd)
	say(err == nil, "config loads (%s)", orNone(func() string {
		if cfg == nil {
			return ""
		}
		return strings.Join(cfg.Sources, ", ")
	}()))
	if err != nil {
		fmt.Fprintln(stdout, "     ", err)
	} else {
		say(cfg.Root != "", "repository config found (%s)", orNone(cfg.Root))
		for _, u := range cfg.Untrusted {
			if u == config.SystemPath() {
				continue // its reason is among the notes below
			}
			say(false, "%s is not trusted, so it is not read and every directory is protected; review it and run: %s", u, config.TrustCommand())
		}
		for _, d := range cfg.Deprecations {
			say(false, "%s", d)
		}
		say(len(cfg.Environments) > 0, "%d environment(s) configured", len(cfg.Environments))
		fmt.Fprintf(stdout, "     mode %s, strict %v, on_error %s, log %s\n", cfg.Mode, cfg.IsStrict(), cfg.OnError, func() string {
			if cfg.LogPath != "" {
				return cfg.LogPath
			}
			return config.DefaultLogPath()
		}())
		fmt.Fprintf(stdout, "     strict shapes: %s\n", strictShapesState(cfg))
	}
	if cfg != nil {
		doctorJudge(cfg, say, stdout)
		if cfg.Boundary.Require != "" {
			if boundary.Level(cfg.Boundary.Require) < 0 {
				say(false, "boundary.require %q is not one of L0, L1, L2, L3", cfg.Boundary.Require)
			} else {
				fmt.Fprintf(stdout, "     boundary: %s required; run applygate doctor --boundary to check it (docs/boundary.md)\n", strings.ToUpper(cfg.Boundary.Require))
			}
		}
	}
	if st := telemetry.Effective(hook.EnvMap()); st.On {
		fmt.Fprintf(stdout, "     telemetry on: anonymous counts to %s at most once a day (applygate telemetry status)\n", st.Endpoint)
	} else {
		fmt.Fprintf(stdout, "     telemetry off (%s)\n", st.Reason)
	}
	hostinstall.DoctorHooks(wd, stdout, say, fail)
	var buf bytes.Buffer
	rc := cmdSelftest(nil, &buf, &buf)
	say(rc == 0, "selftest: %s", strings.TrimSpace(lastLine(buf.String())))
	if problems > 0 {
		return 1
	}
	return 0
}

func lastLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		return s[i+1:]
	}
	return s
}

// inAgentSession reports an environment an agent host sets for the shell
// commands it runs.
func inAgentSession(env map[string]string) bool {
	for _, k := range []string{"CLAUDECODE", "CLAUDE_CODE_ENTRYPOINT", "CODEX_SANDBOX", "CODEX_THREAD_ID", "GEMINI_CLI", "OPENCODE", "CURSOR_AGENT", "COPILOT_AGENT", "CLINE_ACTIVE"} {
		if env[k] != "" {
			return true
		}
	}
	return false
}

// strictShapesState says, for doctor, which commands strict shapes ask about
// in the directory the config was loaded for.
func strictShapesState(cfg *config.Config) string {
	switch {
	case !cfg.StrictShapesOn():
		return "off (strict_shapes: false)"
	case cfg.ShapesByWord():
		return "no repository config covers this directory, so a command that is not plain is asked about only when it names an infrastructure tool or a guard file; strict_shapes: true in the user config, a repository config or a managed install asks about every such command where the tier is protected (docs/policy.md)"
	}
	return "in a protected tier, every command that is not a plain list or pipeline of known programs is asked about (docs/policy.md)"
}

// initTemplate writes what a template or example repository commits: the
// starter config, if there is none, and the template hooks at project scope.
// It installs nothing on this machine and writes no user config.
func initTemplate(starter string, stdout, stderr io.Writer) int {
	if _, err := os.Lstat(config.FileName); err == nil {
		fmt.Fprintf(stdout, "keeping the existing %s\n", config.FileName)
	} else if f, err := os.OpenFile(config.FileName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	} else {
		_, werr := f.WriteString(starter)
		if cerr := f.Close(); werr != nil || cerr != nil {
			fmt.Fprintln(stderr, "could not write", config.FileName)
			return 1
		}
		fmt.Fprintf(stdout, "wrote %s. Edit the environments to match the template.\n", config.FileName)
	}
	for _, a := range hostinstall.TemplateAgents {
		if r := hostinstall.InstallTemplate(a, stdout, stderr); r != 0 {
			return r
		}
	}
	fmt.Fprint(stdout, templateReadme)
	return 0
}

// templateReadme is what init --template asks the author to tell the
// people who use the template.
const templateReadme = `
Commit .applygate.yaml, .claude/settings.json, .codex/hooks.json and .gemini/settings.json.
Where applygate is installed, the hooks run it; where it is not, calls run and Claude Code
and Gemini CLI say once per session that they were not checked. Add to the README:

  This repository comes with applygate, which stops coding agents from changing production
  without a person (https://github.com/Flurit/applygate). To turn it on:
    1. install applygate (https://github.com/Flurit/applygate#install-the-hook);
    2. read .applygate.yaml, then run "applygate trust" in this repository;
    3. optionally, run "applygate hook install --agent claude --scope user" (or codex, gemini):
       that hook covers your other repositories too, and blocks calls if applygate goes missing.

See docs/templates.md.
`

// argv0 is the name this process was started by; tests replace it.
var argv0 = func() string { return os.Args[0] }
