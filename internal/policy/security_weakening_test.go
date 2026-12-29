package policy

import (
	"testing"

	"github.com/Flurit/applygate/internal/classify"
	"github.com/Flurit/applygate/internal/config"
)

// A security-weakening call is a cloud write that a protected tier blocks:
// everywhere else the two classes get the same verdict.
func TestSecurityWeakeningTiers(t *testing.T) {
	if v := Table[classify.SecurityWeakening][config.Protected]; v != Block {
		t.Errorf("protected: %s, want block", v)
	}
	for _, tier := range []config.Tier{config.Standard, config.Disposable} {
		if got, want := Table[classify.SecurityWeakening][tier], Table[classify.CloudWrite][tier]; got != want {
			t.Errorf("%s: %s, want %s as for a cloud write", tier, got, want)
		}
	}
	if nextStep(classify.SecurityWeakening, "aws") == "" {
		t.Error("no next step")
	}
}
