package boundary

import (
	"github.com/Flurit/applygate/internal/config"
	"github.com/Flurit/applygate/internal/scan"
)

// Exposure makes the boundary checks of applygate doctor --boundary for the
// report of applygate scan. With audit false it asks nothing of the cloud or
// the clusters.
func Exposure(cfg *config.Config, audit bool) *scan.Exposure {
	r := evalBoundaryWith(cfg, audit)
	x := &scan.Exposure{Audited: r.audited, Level: r.reached, CredsOK: r.credsOK, CredsFail: r.credsFail, CredsUnchecked: r.credsUnchecked, CredsUnplaced: r.credsUnplaced,
		Steps: nextSteps(r, stepTarget(cfg.Boundary.Require))}
	for _, c := range r.checks {
		if c.level > 0 {
			x.Checks = append(x.Checks, scan.Check{Level: c.level, Status: c.status, Text: c.text})
		}
	}
	return x
}
