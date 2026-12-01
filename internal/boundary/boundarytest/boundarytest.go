// Package boundarytest holds the fake cloud the tests of the credential audit
// and of the reports that include it answer with. It is used by tests only
// and does not import the audit.
package boundarytest

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

// Cloud answers the CLI calls the credential audit makes, by profile and
// context, for tests of the audit and of what reports it.
func Cloud(t *testing.T) func(ctx context.Context, bin string, args ...string) ([]byte, error) {
	t.Helper()
	return func(_ context.Context, bin string, args ...string) ([]byte, error) {
		a := strings.Join(args, " ")
		switch filepath.Base(bin) {
		case "gcloud":
			return fakeGCloud(t, a)
		case "az":
			return fakeAz(t, a)
		}
		profile := ""
		if i := strings.Index(a, "--profile "); i >= 0 {
			profile = strings.Fields(a[i+len("--profile "):])[0]
		}
		switch {
		case strings.HasPrefix(a, "configure list-profiles"):
			return []byte("prod-readonly\nprod-admin\nsandbox\nbroken\nmystery\n"), nil
		case strings.HasPrefix(a, "sts get-caller-identity"):
			switch profile {
			case "prod-readonly":
				return []byte(`{"Account":"111111111111","Arn":"arn:aws:sts::111111111111:assumed-role/ReadOnly/s"}`), nil
			case "prod-admin":
				return []byte(`{"Account":"111111111111","Arn":"arn:aws:iam::111111111111:user/admin"}`), nil
			case "sandbox":
				return []byte(`{"Account":"222222222222","Arn":"arn:aws:iam::222222222222:root"}`), nil
			case "mystery":
				return []byte(`{"Account":"333333333333","Arn":"arn:aws:iam::333333333333:user/ci"}`), nil
			}
			return nil, errors.New("The SSO session associated with this profile has expired")
		case strings.HasPrefix(a, "iam get-role --role-name ReadOnly"):
			return []byte(`{"Role":{"Arn":"arn:aws:iam::111111111111:role/team/ReadOnly"}}`), nil
		case strings.HasPrefix(a, "iam simulate-principal-policy"):
			if !strings.Contains(a, "aws:MultiFactorAuthPresent,ContextKeyValues=false") {
				t.Errorf("simulated without MFA absent: %s", a)
			}
			switch {
			case strings.Contains(a, "role/team/ReadOnly"):
				return []byte(`{"EvaluationResults":[{"EvalActionName":"ec2:TerminateInstances","EvalDecision":"implicitDeny"},{"EvalActionName":"s3:DeleteBucket","EvalDecision":"explicitDeny"}]}`), nil
			case strings.Contains(a, "user/admin"), strings.Contains(a, "user/ci"):
				return []byte(`{"EvaluationResults":[{"EvalActionName":"ec2:TerminateInstances","EvalDecision":"allowed"},{"EvalActionName":"s3:DeleteBucket","EvalDecision":"implicitDeny"}]}`), nil
			}
		case strings.HasPrefix(a, "config get-contexts"):
			return []byte("eks-blue\nkind-dev\n"), nil
		case strings.HasPrefix(a, "auth can-i"):
			if strings.Contains(a, "--context eks-blue") && strings.Contains(a, "delete namespaces") {
				return []byte("yes\n"), nil
			}
			return []byte("no\n"), errors.New("exit status 1")
		}
		t.Errorf("unexpected call: %s %s", bin, a)
		return nil, errors.New("unexpected")
	}
}

// fakeGCloud answers gcloud: four credentialed accounts, the active one an
// admin on the production project.
func fakeGCloud(t *testing.T, a string) ([]byte, error) {
	t.Helper()
	switch a {
	case "auth list --format=json":
		return []byte(`[{"account":"admin@acme.com","status":"ACTIVE"},{"account":"viewer@acme.com","status":""},{"account":"expired@acme.com","status":""},{"account":"ci@acme.com","status":""}]`), nil
	case "config list --format=json":
		return []byte(`{"core":{"account":"admin@acme.com","project":"acme-prod"}}`), nil
	case "config configurations list --format=json":
		return []byte(`[{"name":"default","is_active":true,"properties":{"core":{"account":"admin@acme.com","project":"acme-prod"}}},
{"name":"viewer","properties":{"core":{"account":"viewer@acme.com","project":"acme-prod"}}},
{"name":"old","properties":{"core":{"account":"expired@acme.com","project":"acme-prod"}}},
{"name":"ci","properties":{"core":{"account":"ci@acme.com","project":"zeta-42"}}},
{"name":"gone","properties":{"core":{"account":"nobody@acme.com","project":"acme-prod"}}}]`), nil
	case "auth print-access-token --account=admin@acme.com":
		return []byte("ya29.ADMIN-SECRET\n"), nil
	case "auth print-access-token --account=viewer@acme.com":
		return []byte("ya29.VIEWER-SECRET\n"), nil
	case "auth print-access-token --account=ci@acme.com":
		return []byte("ya29.CI-SECRET\n"), nil
	case "auth print-access-token --account=expired@acme.com":
		return nil, errors.New("ERROR: (gcloud.auth.print-access-token) Reauthentication failed")
	}
	t.Errorf("unexpected gcloud call: %s", a)
	return nil, errors.New("unexpected")
}

// GCPPermissions answers testIamPermissions by token.
func GCPPermissions(t *testing.T) func(ctx context.Context, token, project string, perms []string) ([]string, error) {
	return func(_ context.Context, token, project string, perms []string) ([]string, error) {
		if len(perms) == 0 {
			t.Error("asked about no permissions")
		}
		switch token {
		case "ya29.ADMIN-SECRET":
			return []string{"compute.instances.delete", "iam.serviceAccounts.actAs"}, nil
		case "ya29.VIEWER-SECRET":
			return nil, nil
		case "ya29.CI-SECRET":
			if project != "zeta-42" {
				t.Errorf("ci checked on %s", project)
			}
			return []string{"storage.buckets.delete"}, nil
		}
		t.Errorf("unexpected token for %s", project)
		return nil, errors.New("unexpected")
	}
}

// fakeAz answers az: Owner on production, Reader elsewhere, a custom role
// that deletes VMs, and a subscription whose assignments cannot be listed.
func fakeAz(t *testing.T, a string) ([]byte, error) {
	t.Helper()
	sub := ""
	if i := strings.Index(a, "--subscription "); i >= 0 {
		sub = strings.Fields(a[i+len("--subscription "):])[0]
	}
	switch {
	case a == "account list --all --output json":
		return []byte(`[{"id":"sub-read","name":"Acme Readers","isDefault":false,"user":{"name":"me@acme.com","type":"user"}},
{"id":"sub-prod","name":"Acme Prod","isDefault":true,"user":{"name":"me@acme.com","type":"user"}},
{"id":"sub-custom","name":"Acme Custom","isDefault":false,"user":{"name":"11111111-aaaa","type":"servicePrincipal"}},
{"id":"sub-err","name":"Acme Broken","isDefault":false,"user":{"name":"me@acme.com","type":"user"}}]`), nil
	case strings.HasPrefix(a, "role assignment list"):
		for _, f := range []string{"--all", "--include-inherited", "--include-groups"} {
			if !strings.Contains(a, f) {
				t.Errorf("role assignment list without %s: %s", f, a)
			}
		}
		switch sub {
		case "sub-prod":
			return []byte(`[{"roleDefinitionName":"Reader","scope":"/subscriptions/sub-prod"},{"roleDefinitionName":"Owner","scope":"/subscriptions/sub-prod"}]`), nil
		case "sub-read":
			return []byte(`[{"roleDefinitionName":"Reader","scope":"/subscriptions/sub-read"},{"roleDefinitionName":"VM Starter","scope":"/subscriptions/sub-read"}]`), nil
		case "sub-custom":
			if !strings.Contains(a, "--assignee 11111111-aaaa") {
				t.Errorf("service principal not passed by appId: %s", a)
			}
			return []byte(`[{"roleDefinitionName":"VM Cleaner","scope":"/subscriptions/sub-custom/resourceGroups/rg1"}]`), nil
		}
		return nil, errors.New("AuthorizationFailed: no access")
	case strings.HasPrefix(a, "role definition list --name VM Starter"):
		return []byte(`[{"roleName":"VM Starter","permissions":[{"actions":["Microsoft.Compute/virtualMachines/start/action","Microsoft.Compute/*/read","Microsoft.Storage/*"],"notActions":["Microsoft.Storage/*"],"dataActions":[],"notDataActions":[]}]}]`), nil
	case strings.HasPrefix(a, "role definition list --name VM Cleaner"):
		return []byte(`[{"roleName":"VM Cleaner","permissions":[{"actions":["Microsoft.Compute/virtualMachines/read","Microsoft.Compute/virtualMachines/delete"],"notActions":[],"dataActions":[],"notDataActions":[]}]}]`), nil
	}
	t.Errorf("unexpected az call: %s", a)
	return nil, errors.New("unexpected")
}
