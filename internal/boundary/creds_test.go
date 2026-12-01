package boundary

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Flurit/applygate/internal/boundary/boundarytest"
	"github.com/Flurit/applygate/internal/config"
)

// fakeGCPPermissions answers testIamPermissions by token, and checks that the
// audit asks about every destructive permission it lists.
func fakeGCPPermissions(t *testing.T) func(ctx context.Context, token, project string, perms []string) ([]string, error) {
	inner := boundarytest.GCPPermissions(t)
	return func(ctx context.Context, token, project string, perms []string) ([]string, error) {
		if len(perms) != len(gcpDestructivePermissions) {
			t.Errorf("asked about %d permissions", len(perms))
		}
		return inner(ctx, token, project, perms)
	}
}

func fakeCloud(t *testing.T) func(ctx context.Context, bin string, args ...string) ([]byte, error) {
	return boundarytest.Cloud(t)
}

func credsConfig() *config.Config {
	cfg := config.Default()
	cfg.PlanGate.Engines = map[string]string{"aws": "/bin/true", "kubectl": "/bin/true", "gcloud": "/fake/gcloud", "az": "/fake/az"}
	cfg.Environments = []config.Environment{
		{Name: "prod", Tier: config.Protected, Match: config.Match{AWSAccounts: []string{"111111111111"}, KubeContexts: []string{"eks-blue"},
			GCPProjects: []string{"acme-prod"}, AzureSubscriptions: []string{"Acme Prod", "sub-custom"}}},
		{Name: "sandbox", Tier: config.Disposable, Match: config.Match{AWSProfiles: []string{"sandbox"}, KubeContexts: []string{"kind-*"}}},
	}
	return cfg
}

func TestDoctorCreds(t *testing.T) {
	old := runCLI
	runCLI = fakeCloud(t)
	defer func() { runCLI = old }()
	t.Setenv("AWS_PROFILE", "")
	t.Setenv("AWS_ACCESS_KEY_ID", "")
	cfg := credsConfig()
	got := map[string]credsFinding{}
	for _, f := range append(auditAWS(cfg), auditKube(cfg)...) {
		got[strings.SplitN(f.text, ":", 2)[0]] = f
	}
	want := map[string]string{
		"aws profile prod-readonly": "ok",   // read-only role in production
		"aws profile prod-admin":    "FAIL", // can terminate instances in production without MFA
		"aws profile sandbox":       "ok",   // root, but a disposable account
		"aws profile broken":        "WARN", // cannot be checked
		"aws profile mystery":       "WARN", // can destroy, and no environment says where
		"kube context eks-blue (environment prod, tier protected)":     "FAIL",
		"kube context kind-dev (environment sandbox, tier disposable)": "ok",
	}
	for k, lvl := range want {
		f, ok := got[k]
		if !ok {
			t.Errorf("no finding for %s; got %v", k, got)
			continue
		}
		if f.level != lvl {
			t.Errorf("%s: %s, want %s (%s)", k, f.level, lvl, f.text)
		}
	}
	if f := got["aws profile prod-admin"]; !strings.Contains(f.text, "ec2:TerminateInstances") || strings.Contains(f.text, "s3:DeleteBucket") {
		t.Errorf("prod-admin: %s", f.text)
	}
}

func TestDoctorCredsGCloudAz(t *testing.T) {
	old, oldHTTP := runCLI, gcpTestPermissions
	runCLI, gcpTestPermissions = fakeCloud(t), fakeGCPPermissions(t)
	defer func() { runCLI, gcpTestPermissions = old, oldHTTP }()
	t.Setenv("CLOUDSDK_CORE_ACCOUNT", "")
	t.Setenv("CLOUDSDK_CORE_PROJECT", "")
	t.Setenv("AZURE_SUBSCRIPTION_ID", "")
	cfg := credsConfig()
	found := append(auditGCloud(cfg), auditAz(cfg)...)
	find := func(prefix string) credsFinding {
		for _, f := range found {
			if strings.HasPrefix(f.text, prefix) {
				return f
			}
		}
		t.Errorf("no finding for %s; got %v", prefix, found)
		return credsFinding{}
	}
	for _, c := range []struct{ prefix, level, has string }{
		{"gcloud account admin@acme.com on project acme-prod (environment prod, tier protected)", "FAIL", "holds: compute.instances.delete, iam.serviceAccounts.actAs"},
		{"gcloud account viewer@acme.com on project acme-prod", "ok", "none of 17 destructive permissions"},
		{"gcloud account expired@acme.com on project acme-prod", "WARN", "not checked (gcloud auth print-access-token failed"},
		{"gcloud account ci@acme.com on project zeta-42 (matches no environment)", "WARN", "holds: storage.buckets.delete"},
		{"az subscription Acme Prod (sub-prod, default) as me@acme.com (environment prod, tier protected)", "FAIL", "Owner at /subscriptions/sub-prod"},
		{"az subscription Acme Readers (sub-read) as me@acme.com (matches no environment)", "ok", "no role with a destructive action"},
		{"az subscription Acme Custom (sub-custom) as 11111111-aaaa (environment prod", "FAIL", "VM Cleaner (Microsoft.Compute/virtualMachines/delete) at /subscriptions/sub-custom/resourceGroups/rg1"},
		{"az subscription Acme Broken (sub-err)", "WARN", "not checked, az role assignment list failed (AuthorizationFailed"},
	} {
		f := find(c.prefix)
		if f.level != c.level || !strings.Contains(f.text, c.has) {
			t.Errorf("%s: %s %q, want %s with %q", c.prefix, f.level, f.text, c.level, c.has)
		}
	}
	for _, f := range found {
		if strings.Contains(f.text, "SECRET") || strings.Contains(f.text, "nobody@") {
			t.Errorf("finding shows a token or an uncredentialed account: %s", f.text)
		}
	}
	if len(found) != 8 {
		t.Errorf("%d findings, want 8: %v", len(found), found)
	}
	// AZURE_SUBSCRIPTION_ID moves the default.
	t.Setenv("AZURE_SUBSCRIPTION_ID", "sub-read")
	if f := auditAz(cfg); len(f) == 0 || !strings.HasPrefix(f[0].text, "az subscription Acme Readers (sub-read, default)") {
		t.Errorf("AZURE_SUBSCRIPTION_ID not the default: %v", f)
	}
}

func TestGCloudTokenNotInHTTPError(t *testing.T) {
	old, oldHTTP := runCLI, gcpTestPermissions
	runCLI = fakeCloud(t)
	gcpTestPermissions = func(_ context.Context, token, _ string, _ []string) ([]string, error) {
		return nil, errors.New("Permission denied for " + token)
	}
	defer func() { runCLI, gcpTestPermissions = old, oldHTTP }()
	t.Setenv("CLOUDSDK_CORE_ACCOUNT", "")
	t.Setenv("CLOUDSDK_CORE_PROJECT", "")
	for _, f := range auditGCloud(credsConfig()) {
		if strings.Contains(f.text, "SECRET") {
			t.Errorf("token in finding: %s", f.text)
		}
		if strings.Contains(f.text, "admin@") && (f.level != "WARN" || !strings.Contains(f.text, "not checked (Permission denied for <token>)")) {
			t.Errorf("API error: %s %s", f.level, f.text)
		}
	}
}

func TestAzDestructiveEntries(t *testing.T) {
	for _, c := range []struct {
		actions, not []string
		want         int
	}{
		{[]string{"*"}, nil, 1},
		{[]string{"*"}, []string{"Microsoft.Authorization/*/Delete"}, 1}, // a narrower notAction does not cancel *
		{[]string{"*/read"}, nil, 0},
		{[]string{"Microsoft.Compute/virtualMachines/delete"}, []string{"Microsoft.Compute/*"}, 0},
		{[]string{"microsoft.compute/virtualmachines/DELETE"}, nil, 1},
		{[]string{"Microsoft.Authorization/roleAssignments/write"}, nil, 1},
		{[]string{"Microsoft.Compute/virtualMachines/write"}, nil, 0},
		{[]string{"*/delete"}, []string{"*/delete"}, 0},
		{[]string{"Microsoft.Sql/*"}, nil, 1},
	} {
		if got := azDestructiveEntries(c.actions, c.not); len(got) != c.want {
			t.Errorf("%v not %v: %v, want %d", c.actions, c.not, got, c.want)
		}
	}
}

func TestDoctorCredsExit(t *testing.T) {
	old, oldHTTP := runCLI, gcpTestPermissions
	runCLI, gcpTestPermissions = fakeCloud(t), fakeGCPPermissions(t)
	defer func() { runCLI, gcpTestPermissions = old, oldHTTP }()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home+"/.config")
	t.Setenv("AWS_PROFILE", "")
	t.Setenv("AWS_ACCESS_KEY_ID", "")
	var out, errb bytes.Buffer
	// No config: the name hint makes prod-admin production, and it can
	// terminate instances without MFA, so the audit fails.
	code := DoctorCreds(&out, &errb)
	if code != 1 || !strings.Contains(out.String(), "FAIL aws profile prod-admin") {
		t.Errorf("exit %d: %s %s", code, out.String(), errb.String())
	}
	if strings.Contains(out.String(), "not audited") || strings.Contains(out.String(), "SECRET") {
		t.Errorf("output: %s", out.String())
	}
}

// A finding that was not checked says so in words the boundary report
// counts on; a credential that was checked and can do damage never does.
func TestUncheckedFindingsAreToldFromUnplacedOnes(t *testing.T) {
	old, oldHTTP := runCLI, gcpTestPermissions
	runCLI, gcpTestPermissions = fakeCloud(t), fakeGCPPermissions(t)
	defer func() { runCLI, gcpTestPermissions = old, oldHTTP }()
	t.Setenv("AWS_PROFILE", "")
	t.Setenv("AWS_ACCESS_KEY_ID", "")
	cfg := credsConfig()
	got := map[string]credsFinding{}
	for _, f := range append(auditAWS(cfg), auditKube(cfg)...) {
		got[strings.SplitN(f.text, ":", 2)[0]] = f
	}
	for name, want := range map[string]bool{
		"aws profile broken":        true,  // an expired SSO session
		"aws profile mystery":       false, // can terminate instances, in no environment
		"aws profile prod-admin":    false, // FAIL
		"aws profile prod-readonly": false, // ok
	} {
		f, ok := got[name]
		if !ok {
			t.Fatalf("no finding for %s in %v", name, got)
		}
		if f.unchecked() != want {
			t.Errorf("%s (%s %s): unchecked %v, want %v", name, f.level, f.text, f.unchecked(), want)
		}
	}
	if (credsFinding{level: "WARN", text: "az: not audited (not installed)"}).unchecked() != true {
		t.Error("a CLI that is not installed is a credential not checked")
	}
}

// A signed-in identity that AWS does not let call the simulator on itself is
// one that was not checked: the line keeps AWS's refusal and says what to
// grant. Seen against a real IAM user on 2026-11-15.
func TestRefusedSimulatorCallIsNotChecked(t *testing.T) {
	old := runCLI
	defer func() { runCLI = old }()
	refusal := "An error occurred (AccessDenied) when calling the SimulatePrincipalPolicy operation: User: arn:aws:iam::444444444444:user/bootstrap is not authorized to perform: iam:SimulatePrincipalPolicy"
	runCLI = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		a := strings.Join(args, " ")
		switch {
		case strings.HasPrefix(a, "sts get-caller-identity"):
			return []byte(`{"Account":"444444444444","Arn":"arn:aws:iam::444444444444:user/bootstrap"}`), nil
		case strings.HasPrefix(a, "iam simulate-principal-policy"):
			return nil, errors.New(refusal)
		}
		t.Errorf("unexpected call: %s", a)
		return nil, errors.New("unexpected")
	}
	f := auditProfile(credsConfig(), "aws", "bootstrap")
	if f.level != "WARN" || !f.unchecked() {
		t.Errorf("got %s, unchecked %v: %s", f.level, f.unchecked(), f.text)
	}
	for _, want := range []string{
		"aws profile bootstrap: arn:aws:iam::444444444444:user/bootstrap",
		"not checked, iam simulate-principal-policy failed",
		refusal,
		"grant the profile iam:SimulatePrincipalPolicy on itself, or check it by hand (docs/credentials.md)",
	} {
		if !strings.Contains(f.text, want) {
			t.Errorf("missing %q in: %s", want, f.text)
		}
	}
}
