package hook

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/Flurit/applygate/internal/gitx"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Flurit/applygate/internal/approval"
	"github.com/Flurit/applygate/internal/config"
	"github.com/Flurit/applygate/internal/decisionlog"
	"github.com/Flurit/applygate/internal/judge"
	"github.com/Flurit/applygate/internal/mcpmap"
	"github.com/Flurit/applygate/internal/policy"
	"github.com/Flurit/applygate/internal/preflight"
)

// Version is set at build time by the release's -ldflags. A binary built
// with `go install ...@vX.Y.Z` has no ldflags, so init falls back to the
// module version the Go toolchain embeds.
var Version = "dev"

func init() {
	if Version != "dev" {
		return
	}
	if bi, ok := debug.ReadBuildInfo(); ok {
		if v := moduleVersion(bi.Main.Version); v != "" {
			Version = v
		}
	}
}

// moduleVersion turns a Go module version into a release version: v0.3.0 ->
// 0.3.0. A local build reports "(devel)" or a pseudo-version, both of which
// stay "dev".
func moduleVersion(v string) string {
	if v == "" || v == "(devel)" || strings.Contains(v, "-") || strings.Contains(v, "+") {
		return ""
	}
	return strings.TrimPrefix(v, "v")
}

// Options configure one hook run.
type Options struct {
	UserConfig string            // "" disables the user-level config
	LogPath    string            // overrides config and default
	NoLog      bool              // tests and selftest
	Env        map[string]string // process environment
	Timeout    time.Duration     // internal decision deadline
	// Budget is how long the whole run may take, judge, approvals, log and
	// telemetry included: under the host's own hook timeout (30 s in the
	// Claude Code plugin). Zero means DefaultBudget.
	Budget time.Duration
	// PlanJSON overrides how saved plans are read (tests, harness replay).
	PlanJSON func(engine, dir, planfile string) ([]byte, error)
	// NoGit disables the git lockfile check (tests).
	NoGit bool
	// Approvals is the one-time approval store ("" disables approvals).
	Approvals string
	// Now is the clock for approvals (tests); nil means time.Now.
	Now func() time.Time
	// Judge replaces the configured model judge (tests). JudgeCache is the
	// verdict cache path: "" for the default, "-" for none.
	Judge      judge.Judge
	JudgeCache string
	// Record, when set, receives the entry a run logs (applygate scan reads
	// its verdicts from it). The entry is not redacted yet.
	Record func(decisionlog.Entry)
	// Offline keeps a run on this machine: the model judge, the live
	// identity check and the live state pull are not asked. applygate scan
	// sets it, because a call recorded weeks ago must not reach a model or
	// a cloud account today.
	Offline bool
}

// EnvMap returns the process environment as a map.
func EnvMap() map[string]string {
	m := map[string]string{}
	for _, kv := range os.Environ() {
		if k, v, ok := strings.Cut(kv, "="); ok {
			m[k] = v
		}
	}
	return m
}

// ShowPlan runs "terraform show -json <planfile>" (tofu for OpenTofu) in
// dir. show never plans or applies, but it starts the provider plugins in
// the data directory to load their schemas, and the agent can write that
// directory: every provider must first match .terraform.lock.hcl as git
// HEAD has it (preflight.VerifyProviders), and the user's CLI configuration
// (dev_overrides) is not read. Terragrunt's own show is never run, since it
// evaluates run_cmd() and hooks: the plan is shown with terraform in the
// Terragrunt cache directory that holds it. The subprocess is cancelled
// when parent is done (the internal deadline) or after timeout, whichever
// comes first.
func ShowPlan(parent context.Context, timeout time.Duration, engineBin func(string) (string, error)) func(engine, dir, planfile string) ([]byte, error) {
	return func(engine, dir, planfile string) ([]byte, error) {
		name := engine
		switch name {
		case "", "terraform":
			name = "terraform"
		case "terragrunt":
			name = "terraform"
			d, err := terragruntCacheDir(dir, planfile)
			if err != nil {
				return nil, err
			}
			dir = d
		}
		bin, err := engineBin(name)
		if engine == "terragrunt" && err == nil {
			// Terragrunt runs the binary TG_TF_PATH names; it is not
			// trusted under a managed install.
			if p := os.Getenv("TG_TF_PATH"); p != "" {
				bin, err = engineBin(p)
			} else if p := os.Getenv("TERRAGRUNT_TFPATH"); p != "" {
				bin, err = engineBin(p)
			}
		}
		if err != nil {
			return nil, fmt.Errorf("%s show not run: %v", name, err)
		}
		ctx, cancel := context.WithTimeout(parent, timeout)
		defer cancel()
		if err := preflight.VerifyProviders(ctx, dir, preflight.DataDir(dir, map[string]string{"TF_DATA_DIR": os.Getenv("TF_DATA_DIR")})); err != nil {
			return nil, fmt.Errorf("%s show not run: %v", bin, err)
		}
		cmd := exec.CommandContext(ctx, bin, "show", "-json", "-no-color", planfile)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "TF_IN_AUTOMATION=1", "TF_INPUT=0", "CHECKPOINT_DISABLE=1", "TF_CLI_CONFIG_FILE="+os.DevNull)
		// On cancel, don't wait forever for output: terraform's provider
		// plugins can hold the stdout pipe open after terraform itself is
		// killed. WaitDelay force-closes the pipe so cmd.Output returns.
		cmd.WaitDelay = 2 * time.Second
		var stderr strings.Builder
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if ctx.Err() != nil {
			return nil, fmt.Errorf("%s show cancelled or timed out after %s", bin, timeout)
		}
		if err != nil {
			return nil, fmt.Errorf("%s show failed: %v: %s", bin, err, firstLine(stderr.String()))
		}
		return out, nil
	}
}

// terragruntCacheDir finds the Terragrunt cache directory a saved plan
// belongs to: terragrunt plan -out=F writes F in the working copy under
// .terragrunt-cache, next to its .terraform. Exactly one must exist.
func terragruntCacheDir(dir, planfile string) (string, error) {
	if filepath.IsAbs(planfile) {
		if d := filepath.Dir(planfile); isDir(filepath.Join(d, ".terraform")) {
			return d, nil
		}
	}
	if _, err := os.Stat(filepath.Join(dir, planfile)); err == nil && isDir(filepath.Join(dir, ".terraform")) {
		return dir, nil
	}
	cache := filepath.Join(dir, ".terragrunt-cache")
	var found []string
	_ = filepath.WalkDir(cache, func(p string, d os.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		if rel, _ := filepath.Rel(cache, p); strings.Count(rel, string(filepath.Separator)) > 8 || d.Name() == ".terraform" {
			return filepath.SkipDir
		}
		if _, err := os.Stat(filepath.Join(p, planfile)); err == nil && isDir(filepath.Join(p, ".terraform")) {
			found = append(found, p)
		}
		return nil
	})
	switch len(found) {
	case 1:
		return found[0], nil
	case 0:
		return "", fmt.Errorf("the plan %s is not in %s or its .terragrunt-cache, and terragrunt show is not run (it evaluates run_cmd and hooks)", planfile, dir)
	}
	return "", fmt.Errorf("the plan %s is in %d Terragrunt cache directories under %s; which one would be applied is not known", planfile, len(found), cache)
}

func isDir(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// Deps builds policy dependencies for a config. ctx is cancelled on the
// internal deadline; the plan gate's show subprocess is bound to it.
func Deps(ctx context.Context, cfg *config.Config, opt Options) policy.Deps {
	d := policy.Deps{Ctx: ctx, Env: opt.Env, PlanJSON: opt.PlanJSON,
		LoadConfig: func(dir string) (*config.Config, error) { return config.Load(opt.UserConfig, dir) }}
	if d.PlanJSON == nil && cfg.RunShow() {
		d.PlanJSON = ShowPlan(ctx, cfg.ShowTimeout(), cfg.EngineBinary)
	}
	if !opt.NoGit {
		// One git check per directory: a command with hundreds of destroys
		// in one directory would otherwise run it per action.
		var mu sync.Mutex
		seen := map[string]*preflight.Finding{}
		d.Lockfile = func(dir string) *preflight.Finding {
			mu.Lock()
			defer mu.Unlock()
			if f, ok := seen[dir]; ok {
				return f
			}
			f := preflight.LockfileDrift(dir)
			seen[dir] = f
			return f
		}
	}
	if cfg.Preflight.LiveIdentity && !opt.Offline {
		d.Account = func(p string) (string, error) {
			bin, err := cfg.EngineBinary("aws")
			if err != nil {
				return "", err
			}
			return preflight.CallerAccount(bin, p, 5*time.Second)
		}
	}
	if cfg.Preflight.LiveState && !opt.Offline {
		d.StatePull = func(engine, dir string) ([]byte, error) {
			name := engine
			if name == "" || name == "terragrunt" {
				name = "terraform"
			}
			bin, err := cfg.EngineBinary(name)
			if err != nil {
				return nil, err
			}
			return preflight.PullState(ctx, bin, dir, cfg.ShowTimeout())
		}
	}
	return d
}

// Run processes one hook event from in and returns the output to write.
//
// A panic anywhere in the run is recovered and turned into a fail-closed block
// (except in observe mode). This matters most for Codex, which has no
// onFailure equivalent: a hook process that panics and exits non-cleanly would
// otherwise let the tool call run. With this recovery the only remaining
// Codex fail-open case is the binary not starting at all.
// DefaultBudget is the whole run's time limit, one second under the
// Claude Code plugin's 30-second hook timeout.
const DefaultBudget = 29 * time.Second

// judgeReserve is kept back from the budget when the judge is asked: the
// command backend's WaitDelay (1 s) and a 2 s margin for the log and
// rendering.
const judgeReserve = 3 * time.Second

// failureBlocks decides, for every way a run can fail (an error, a panic,
// the internal deadline), whether the call is blocked. Observe mode never
// blocks; without a config the guard fails closed. A timeout blocks in
// every tier, because the call was never analyzed. Other failures follow
// on_error, where auto judges the call at the most protected tier under the
// repository root, since a command that was not analyzed could run anywhere
// under it.
func failureBlocks(cfg *config.Config, cwd string, timeout bool) bool {
	switch {
	case cfg == nil:
		return true
	case cfg.Observe():
		return false
	case timeout:
		return true
	}
	switch cfg.OnError {
	case "allow":
		return false
	case "auto":
		return protectedUnder(cfg, cwd)
	}
	return true
}

// protectedUnder reports whether anything under the repository root (or, with
// no root, under cwd) resolves to the protected tier: a command that was not
// analyzed could run anywhere under it.
func protectedUnder(cfg *config.Config, cwd string) bool {
	root := cfg.Root
	if root == "" {
		root = cwd
	}
	if root == "" {
		return true
	}
	return cfg.ResolveUnder(root, config.Signals{}, "applygate could not decide").Tier == config.Protected
}

// PanicHook is called at named points of a run; a test sets it to inject a
// panic and prove the recovery fails closed. It is nil in the binary.
var PanicHook func(site string)

func panicPoint(site string) {
	if h := PanicHook; h != nil {
		h(site)
	}
}

// panicBlocks is failureBlocks for a recovered panic. A panic is a failure of
// the analysis, not a configuration error, so on_error: allow does not apply
// where the call could reach a protected tier. Observe mode still never
// blocks.
func panicBlocks(cfg *config.Config, cwd string) (block bool) {
	defer func() {
		if p := recover(); p != nil {
			block = true // even the failure path failed: fail closed
		}
	}()
	if failureBlocks(cfg, cwd, false) {
		return true
	}
	return cfg != nil && !cfg.Observe() && protectedUnder(cfg, cwd)
}

// safeFail renders a failure; if rendering it panics too (the decision log,
// the adapter), the answer is a bare block.
func safeFail(a Adapter, fail func(*config.Config, string, string) Output, cfg *config.Config, cwd, msg string) (o Output) {
	defer func() {
		if p := recover(); p != nil {
			block := cfg == nil || !cfg.Observe()
			o = a.Fail(block, fmt.Sprintf("applygate: %s (and its failure handling failed: %v; applygate fails closed unless observing)", msg, p))
		}
	}()
	return fail(cfg, cwd, msg)
}

// RunWithin is Run with a watchdog: when the run is not done shortly after
// its budget, the hook answers with a fail-closed block itself, whatever is
// still running (reading a huge file, a slow judge, an expansion), so it
// never reaches the host's own timeout, which some hosts treat as allow.
// Observe mode cannot be honoured then, because the config may not be read.
func RunWithin(a Adapter, in io.Reader, opt Options) Output {
	budget := opt.Budget
	if budget == 0 {
		budget = DefaultBudget
	}
	done := make(chan Output, 1)
	go func() {
		// Run recovers its own panics; one in its recovery path (rendering the
		// failure, writing the log) still answers with a block.
		defer func() {
			if p := recover(); p != nil {
				done <- a.Fail(true, fmt.Sprintf("applygate: internal error: %v (applygate fails closed)", p))
			}
		}()
		done <- Run(a, in, opt)
	}()
	t := time.NewTimer(budget + watchdogSlack)
	defer t.Stop()
	select {
	case o := <-done:
		return o
	case <-t.C:
		o := a.Fail(true, fmt.Sprintf("applygate: the decision did not finish within %s, so the call is blocked (applygate fails closed when it runs out of time)", budget))
		o.Deadline = time.Now()
		return o
	}
}

// watchdogSlack lets a run that finishes at its budget write its own answer
// before the watchdog writes one.
const watchdogSlack = 300 * time.Millisecond

func Run(a Adapter, in io.Reader, opt Options) (out Output) {
	start := time.Now()
	if config.Managed() {
		// The agent's user sets this process's environment. Certificate
		// files named there would let a proxy answer for an HTTPS judge.
		os.Unsetenv("SSL_CERT_FILE")
		os.Unsetenv("SSL_CERT_DIR")
		// The hook's own git must be one the agent's user cannot replace.
		gitx.RequireRoot = true
	}
	if opt.Timeout == 0 {
		opt.Timeout = 25 * time.Second
	}
	if opt.Budget == 0 {
		opt.Budget = DefaultBudget
	}
	deadline := start.Add(opt.Budget)
	cwd := ""
	raw, err := io.ReadAll(io.LimitReader(in, 8<<20))
	entry := decisionlog.Entry{Time: start.UTC(), Version: Version, Agent: a.Name()}
	userCfg, uerr := config.Load(opt.UserConfig, "")
	// recoverCfg is the most specific config known when a panic is recovered;
	// it decides whether observe mode suppresses the block.
	var recoverCfg *config.Config = userCfg
	logPath := func(cfg *config.Config) string {
		switch {
		case opt.LogPath != "":
			return opt.LogPath
		case cfg != nil && cfg.LogPath != "":
			return cfg.LogPath
		}
		return config.DefaultLogPath()
	}
	finish := func(cfg *config.Config, o Output) Output {
		panicPoint("finish")
		o.Deadline = deadline
		entry.DurationMS = float64(time.Since(start).Microseconds()) / 1000
		if opt.Record != nil {
			opt.Record(entry)
		}
		if !opt.NoLog && filepath.IsAbs(logPath(cfg)) {
			o.LogPath = logPath(cfg)
			if err := decisionlog.Append(o.LogPath, entry); err != nil {
				o.Stderr += "applygate: could not write decision log: " + err.Error() + "\n"
			}
		}
		return o
	}
	// fail applies the error behavior. Without a usable config the guard
	// fails closed: an unknown environment is treated as protected.
	// panicked and stopped refine fail: a recovered panic follows panicBlocks,
	// and one after the policy already refused or asked never lets the call
	// through, in any tier.
	panicked, stopped := false, false
	fail := func(cfg *config.Config, cwd, msg string) Output {
		block := failureBlocks(cfg, cwd, false)
		if panicked {
			block = panicBlocks(cfg, cwd)
			if stopped && (cfg == nil || !cfg.Observe()) {
				block = true
			}
		}
		if !block && cfg != nil && !cfg.Observe() && cfg.OnError != "allow" && infraWord.MatchString(entry.Command) {
			// One internal error must not let a command that runs an
			// infrastructure program through, whatever tier the root is.
			block = true
		}
		mode := "enforce"
		if cfg != nil {
			mode = cfg.Mode
		}
		entry.Error, entry.Mode = msg, mode
		entry.Verdict = policy.Block
		entry.Enforced = policy.Allow
		if block {
			entry.Enforced = policy.Block
			msg += " (applygate fails closed here; fix the problem or set on_error in the user config)"
		} else {
			msg += " (applygate fails open here per on_error/mode)"
		}
		return finish(cfg, a.Fail(block, "applygate: "+msg))
	}
	// A panic that escapes the normal paths (including policy.Run's own
	// recover) is a failure like any other. This is what makes a Codex hook
	// that panics block rather than fail open.
	defer func() {
		if p := recover(); p != nil {
			panicked = true
			out = safeFail(a, fail, recoverCfg, cwd, fmt.Sprintf("internal error: %v", p))
		}
	}()
	if err != nil {
		return fail(userCfg, "", "could not read hook input: "+err.Error())
	}
	if p := config.HomeProblem(); p != "" {
		return fail(nil, "", p)
	}
	if uerr != nil {
		return fail(nil, "", "user config error: "+uerr.Error())
	}
	panicPoint("parse")
	ev, ok, err := a.Parse(raw)
	if err != nil {
		return fail(userCfg, "", err.Error())
	}
	pass := Output{}
	if p, isPasser := a.(passer); isPasser {
		pass = p.Pass()
	}
	if !ok {
		return pass // not an event we check; nothing to log
	}
	entry.Session, entry.Tool, entry.Cwd, entry.Command, entry.Paths = ev.Session, ev.Tool, ev.Cwd, ev.Command, ev.Paths
	cwd = ev.Cwd
	if ev.Kind == policy.KindOther {
		return pass // tools applygate does not inspect are not logged
	}
	var mcpNote string
	var tr mcpmap.Result
	if ev.Kind == policy.KindMCP {
		var known bool
		tr, known = mcpmap.Rules().Translate(ev.Tool, ev.Args, ev.Cwd)
		if !known {
			// A tool outside the table that names a guard file is judged
			// as a write to it, so it is blocked like the Write tool.
			if gcfg, err := config.Load(opt.UserConfig, ev.Cwd); err == nil {
				if p := policy.MCPGuardPath(gcfg, opt.Env, ev.Tool, ev.Cwd, ev.Args); p != "" {
					ev.Kind, ev.Paths = policy.KindWrite, []string{p}
					known = true
					mcpNote = fmt.Sprintf("MCP tool %s names the guard file %s; judged as a write to it", mcpmap.ToolName(ev.Tool), p)
				}
			}
		}
		if !known {
			// Text a desktop-control tool types goes to whatever window
			// has the keyboard, a terminal included: when it names an
			// infrastructure program or a guard file it is judged as the
			// command it would be there.
			if text := typedText(ev.Tool, ev.Args); text != "" {
				// A line break is the Enter key: the text is run, not only
				// written, if a terminal has the keyboard.
				names := infraWord.MatchString(text) || strings.ContainsAny(text, "\n\r")
				if gcfg, err := config.Load(opt.UserConfig, ev.Cwd); err == nil && !names {
					low := strings.ToLower(text)
					copt := policy.GuardOptions(gcfg, opt.Env)
					for _, n := range copt.Guard.Needles(copt.Home) {
						if strings.Contains(low, n) {
							names = true
							break
						}
					}
				}
				if names {
					ev.Kind, ev.Command, ev.DirKnown = policy.KindShell, text, false
					known = true
					mcpNote = fmt.Sprintf("MCP tool %s types text that ends a line, or names an infrastructure program or a guard file; judged as a command typed into a terminal", mcpmap.ToolName(ev.Tool))
				}
			}
		}
		if !known {
			// Other MCP calls are recorded, not judged, so nothing about
			// them may block: a broken repository config still logs (to
			// the user-level or default log) and allows.
			cfg, err := config.Load(opt.UserConfig, ev.Cwd)
			if err != nil {
				cfg = userCfg
				entry.Error = "config error (MCP call logged, not judged): " + err.Error()
			}
			entry.Mode = cfg.Mode
			entry.Verdict, entry.Enforced = policy.Allow, policy.Allow
			entry.Notes = []string{"MCP tool call: logged, not judged by the rules"}
			if err != nil {
				return finish(cfg, pass)
			}
			d := policy.Decision{Verdict: policy.Allow, Enforced: policy.Allow, Mode: cfg.Mode, Notes: entry.Notes}
			jctx, cancel := judgeContext(deadline)
			d, entry.Judge = Judge(jctx, ev, d, cfg, opt)
			cancel()
			if d.Verdict == policy.Allow {
				return finish(cfg, pass)
			}
			return finish(cfg, decided(a, ev, d, cfg, opt, &entry))
		}
		// A known infrastructure tool is judged as the command it runs.
		// The server runs it in its own working directory, so without a
		// directory argument the command's directory is unknown.
	}
	if ev.Kind == policy.KindMCP {
		ev.Kind, ev.Command = policy.KindShell, tr.Command
		ev.DirKnown, ev.Persistent = tr.Dir != "", tr.Persistent
		if tr.Dir != "" {
			ev.Cwd = tr.Dir
		}
		mcpNote = fmt.Sprintf("MCP tool %s (%s) judged as the equivalent of: %s", mcpmap.ToolName(ev.Tool), tr.Server, tr.Command)
		if tr.Note != "" {
			mcpNote += " (" + tr.Note + ")"
		}
	}
	cfg, err := config.Load(opt.UserConfig, ev.Cwd)
	if err != nil {
		// A broken repository config: on_error and observe mode come from
		// the user config, as for any other error.
		return fail(userCfg, ev.Cwd, "config error: "+err.Error())
	}
	recoverCfg = cfg
	entry.Mode = cfg.Mode
	d, err := policy.Run(opt.Timeout, func(ctx context.Context) policy.Decision {
		panicPoint("policy")
		d := policy.Decide(ev, cfg, Deps(ctx, cfg, opt))
		if mcpNote != "" {
			d = withMCPNote(d, mcpNote)
		}
		return d
	})
	if err != nil {
		if errors.Is(err, policy.ErrTimeout) {
			// A timeout means the decision could not be reached. Fail closed
			// in every tier (not just protected), because an unchecked command
			// in a disposable tier can still reach a protected one. Observe
			// mode still never blocks. In-flight work was cancelled via ctx.
			block := failureBlocks(cfg, ev.Cwd, true)
			msg := fmt.Sprintf("decision timed out after %s; cancelled in-flight plan/subprocess work", opt.Timeout)
			entry.Error, entry.Verdict, entry.Enforced = msg, policy.Block, policy.Allow
			if block {
				entry.Enforced = policy.Block
				msg += " (applygate fails closed here in every tier)"
			} else {
				msg += " (observe mode: allowed)"
			}
			return finish(cfg, a.Fail(block, "applygate: "+msg))
		}
		panicked = errors.Is(err, policy.ErrPanic)
		return fail(cfg, ev.Cwd, err.Error())
	}
	stopped = d.Enforced != policy.Allow
	jctx, cancel := judgeContext(deadline)
	defer cancel()
	panicPoint("judge")
	d, entry.Judge = Judge(jctx, ev, d, cfg, opt)
	return finish(cfg, decided(a, ev, d, cfg, opt, &entry))
}

// judgeContext gives the judge what is left of the run's budget, less the
// reserve for its process to exit and for the log; the judge's own timeout
// applies within it.
func judgeContext(deadline time.Time) (context.Context, context.CancelFunc) {
	return context.WithDeadline(context.Background(), deadline.Add(-judgeReserve))
}

// decided applies one-time approvals, records the decision and renders it.
func decided(a Adapter, ev policy.Event, d policy.Decision, cfg *config.Config, opt Options, entry *decisionlog.Entry) Output {
	if opt.Approvals != "" && approvable(d) && !cfg.Observe() && cfg.ApprovalsOn() {
		now := time.Now
		if opt.Now != nil {
			now = opt.Now
		}
		d = withApproval(opt.Approvals, ev, d, now())
	}
	entry.Verdict, entry.Enforced, entry.Actions, entry.Notes = d.Verdict, d.Enforced, d.Actions, d.Notes
	d.Message = safeMessage(d.Message)
	if er, isEventRenderer := a.(eventRenderer); isEventRenderer {
		return er.RenderEvent(ev, d)
	}
	return a.Render(d)
}

// approvable reports whether a person may allow the call once: an ask, or a
// block that only the model judge gave. A rule's block never is.
func approvable(d policy.Decision) bool {
	switch d.Verdict {
	case policy.Ask:
		return true
	case policy.Block:
		for _, a := range d.Actions {
			if a.Verdict == policy.Block && string(a.Class) != judge.Class {
				return false
			}
		}
		return true
	}
	return false
}

// withApproval applies a person's one-time approval to an asked decision, or,
// when the ask is enforced as a block, records a request the person can
// approve and tells the agent how. A store error leaves the decision as it is.
func withApproval(path string, ev policy.Event, d policy.Decision, now time.Time) policy.Decision {
	key := approval.Key(ev, d)
	rec, ok, err := approval.Consume(path, key, now)
	if err != nil {
		d.Notes = append(d.Notes, "approvals unavailable: "+err.Error())
		return d
	}
	if ok {
		d.Enforced, d.Message = policy.Allow, ""
		d.Notes = append(d.Notes, fmt.Sprintf("allowed once: a person approved this exact call with `applygate approve %s` at %s", rec.ID, rec.ApprovedAt.UTC().Format(time.RFC3339)))
		return d
	}
	if d.Enforced != policy.Block {
		return d // the host shows its own prompt
	}
	if decisionlog.UnclosedKeyMarker(ev.Command) || decisionlog.UnclosedKeyMarker(ev.Content) {
		// The person approving sees the call with its secrets hidden, and a
		// key header with no end hides everything after it: they could not
		// read what they would approve.
		d.Notes = append(d.Notes, "no approval offered: part of this call is hidden by redaction (an unclosed private-key header), so a person could not read what they approve")
		return d
	}
	rec, err = approval.Request(path, approval.NewRequest(ev, d), now)
	if err != nil {
		d.Notes = append(d.Notes, "approvals unavailable: "+err.Error())
		return d
	}
	d.Notes = append(d.Notes, "approval requested: "+rec.ID)
	d.Message += fmt.Sprintf("\nApproval: if the user wants this to run, they can allow this exact call once by running `applygate approve %s` in their own terminal within the next hour. Tell the user that, and after they confirm, retry the same call unchanged. You cannot approve it yourself; applygate blocks that.", rec.ID)
	return d
}

// withMCPNote records that the decision is for an MCP call and, when the call
// is stopped, says so first in the message, so the agent knows which tool was
// judged.
func withMCPNote(d policy.Decision, note string) policy.Decision {
	d.Notes = append([]string{note}, d.Notes...)
	if d.Message != "" {
		d.Message += "\nNote: " + note
	}
	return d
}

// maxMessage caps the text shown to the person and the agent for one verdict.
const maxMessage = 16 << 10

// safeMessage makes a verdict's text safe to show: the command and the paths
// in it come from the agent, so terminal escapes, carriage returns and
// direction overrides are written out (they could redraw the prompt the
// person reads), secrets are redacted as in the log (a backend address can
// carry a password), and a huge command does not become a huge answer.
func safeMessage(s string) string {
	if s == "" {
		return s
	}
	if len(s) > maxMessage {
		cut := maxMessage
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		s = s[:cut] + fmt.Sprintf("\n…(the rest of this message, %d bytes, is left out)", len(s)-cut)
	}
	s = decisionlog.Redact(s)
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\n' || r == '\t':
			b.WriteRune(r)
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) || r == 0x2028 || r == 0x2029 || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069):
			fmt.Fprintf(&b, `\u%04x`, r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// typingTools are the names desktop-control servers give the tool that
// types text at the keyboard.
var typingTools = map[string]bool{"type": true, "type_text": true, "computer_type": true, "send_keys": true, "sendkeys": true,
	"keyboard_type": true, "write_text": true, "xdotool_type": true}

// typedText returns the text such a tool types, "" for any other tool and
// for a browser's own typing tool, whose text goes into a page.
func typedText(tool string, args json.RawMessage) string {
	low := strings.ToLower(tool)
	if !typingTools[strings.ToLower(mcpmap.ToolName(tool))] || strings.Contains(low, "browser") || strings.Contains(low, "chrome") ||
		strings.Contains(low, "playwright") || strings.Contains(low, "puppeteer") {
		return ""
	}
	var m map[string]any
	if json.Unmarshal(args, &m) != nil {
		return ""
	}
	for _, k := range []string{"text", "keys", "input", "value", "string"} {
		if s, ok := m[k].(string); ok && strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}
