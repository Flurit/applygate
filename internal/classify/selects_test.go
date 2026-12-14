package classify

import (
	"slices"
	"testing"

	"github.com/Flurit/applygate/internal/shell"
)

// Fetching a cluster's credentials makes it the current context: kubectl
// and helm calls later in the command target it, not the one on disk.
func TestSelectsClusterCredentials(t *testing.T) {
	for _, c := range []struct {
		cmd, target string
		ok          bool
	}{
		{"aws eks update-kubeconfig --name prod", "?", true},
		{"aws eks update-kubeconfig --name prod --alias dev", "dev", true},
		{"gcloud container clusters get-credentials prod --region r", "?", true},
		{"az aks get-credentials -g rg -n prod", "?", true},
		{"az aks get-credentials -g rg -n prod --context stage", "stage", true},
		{"kubectl config use-context prod", "prod", true},
		{"aws eks list-clusters", "", false},
		{"gcloud container clusters list", "", false},
		{"az aks list", "", false},
	} {
		r := shell.Analyze(c.cmd, shell.Options{Dir: "/repo", Env: map[string]string{"HOME": "/h"}, MaxDepth: 8})
		if len(r.Invocations) != 1 {
			t.Fatalf("%s: %d invocations", c.cmd, len(r.Invocations))
		}
		engines, target, ok := selects(r.Invocations[0])
		if ok != c.ok || target != c.target || ok && !slices.Contains(engines, "kubectl") {
			t.Errorf("%s: engines %v target %q ok %v, want target %q ok %v", c.cmd, engines, target, ok, c.target, c.ok)
		}
	}
}
