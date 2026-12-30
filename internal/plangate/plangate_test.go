package plangate

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Flurit/applygate/internal/preflight"
)

type rc struct {
	addr, typ string
	acts      []string
	before    map[string]any
	after     map[string]any
}

func planJSON(changes ...rc) []byte {
	var list []map[string]any
	for _, c := range changes {
		list = append(list, map[string]any{"address": c.addr, "mode": "managed", "type": c.typ, "name": "x",
			"change": map[string]any{"actions": c.acts, "before": c.before, "after": c.after}})
	}
	b, _ := json.Marshal(map[string]any{"format_version": "1.2", "resource_changes": list})
	return b
}

func rules(t *testing.T, r *Result) map[string]preflight.Severity {
	t.Helper()
	out := map[string]preflight.Severity{}
	for _, f := range r.Findings {
		out[f.Rule] = f.Severity
	}
	return out
}

// evidence joins the evidence lines of the finding with the given rule.
func evidence(r *Result, rule string) string {
	for _, f := range r.Findings {
		if f.Rule == rule {
			return strings.Join(f.Evidence, "\n")
		}
	}
	return ""
}

// TestRealPlanUnsetDeletionProtection judges a plan made by Terraform 1.17.3
// with the AWS provider 6.75.0: an aws_db_instance with skip_final_snapshot
// and no deletion_protection, which the provider leaves null.
func TestRealPlanUnsetDeletionProtection(t *testing.T) {
	js, err := os.ReadFile("../../testdata/real_plan/create_db_unset_protection.show.json")
	if err != nil {
		t.Fatal(err)
	}
	res, err := Evaluate(Input{PlanJSON: js, MaxDestroy: 0}, DefaultRules())
	if err != nil {
		t.Fatal(err)
	}
	if s, ok := rules(t, res)["stateful-unprotected-create"]; !ok || s != preflight.High {
		t.Fatalf("want High stateful-unprotected-create, got %+v", res.Findings)
	}
	if _, ok := rules(t, res)["stateful-create-note"]; ok {
		t.Fatalf("the create must not be only noted: %+v", res.Findings)
	}
}

// TestRealPlanGCP reads a plan made by Terraform 1.17.3 with the google
// provider 8.12.0: a Cloud SQL instance with deletion protection turned
// off, a Redis instance with the setting removed (which the provider still
// treats as on) and a bucket with force_destroy destroyed.
func TestRealPlanGCP(t *testing.T) {
	js, err := os.ReadFile("../../testdata/real_plan/gcp_update_destroy.show.json")
	if err != nil {
		t.Fatal(err)
	}
	res, err := Evaluate(Input{PlanJSON: js, MaxDestroy: -1}, DefaultRules())
	if err != nil {
		t.Fatal(err)
	}
	if s := rules(t, res)["stateful-destroyed"]; s != preflight.Critical {
		t.Fatalf("want critical stateful-destroyed, got %+v", res.Findings)
	}
	ev := evidence(res, "protection-removed")
	for _, want := range []string{
		"google_sql_database_instance.orders: deletion protection turned off",
		"google_storage_bucket.assets: forced bucket destroy enabled",
	} {
		if !strings.Contains(ev, want) {
			t.Fatalf("want %q in %q", want, ev)
		}
	}
	if strings.Contains(ev, "google_redis_instance") {
		t.Fatalf("an unset Redis deletion_protection still protects: %q", ev)
	}
}

func TestAWSStatefulDestroy(t *testing.T) {
	R := DefaultRules()
	for _, typ := range []string{
		"aws_dsql_cluster", "aws_docdbelastic_cluster", "aws_lightsail_database",
		"aws_timestreaminfluxdb_db_instance", "aws_s3tables_table_bucket", "aws_s3tables_table",
	} {
		t.Run(typ, func(t *testing.T) {
			js := planJSON(rc{typ + ".data", typ, []string{"delete"}, map[string]any{}, nil})
			res, err := Evaluate(Input{PlanJSON: js, MaxDestroy: -1}, R)
			if err != nil {
				t.Fatal(err)
			}
			if s := rules(t, res)["stateful-destroyed"]; s != preflight.Critical {
				t.Fatalf("want critical stateful-destroyed, got %+v", res.Findings)
			}
		})
	}
}

func TestRules(t *testing.T) {
	R := DefaultRules()
	cases := []struct {
		name    string
		changes []rc
		in      Input
		want    []string
		not     []string
	}{
		{"create-only is clean", []rc{{"aws_s3_bucket.a", "aws_s3_bucket", []string{"create"}, nil, map[string]any{"bucket": "a", "force_destroy": false}}},
			Input{MaxDestroy: 0}, nil, []string{"destroy-count", "protection-removed", "stateful-destroyed"}},
		{"new bucket with force_destroy is not 'removed' protection", []rc{{"aws_s3_bucket.a", "aws_s3_bucket", []string{"create"}, nil, map[string]any{"force_destroy": true}}},
			Input{MaxDestroy: -1}, nil, []string{"protection-removed"}},
		{"stateless replace counts but is not stateful", []rc{{"aws_instance.a", "aws_instance", []string{"create", "delete"}, map[string]any{"disable_api_termination": false}, map[string]any{"disable_api_termination": false}}},
			Input{MaxDestroy: 0}, []string{"destroy-count"}, []string{"stateful-destroyed", "protection-removed"}},
		{"turning off termination protection on update", []rc{{"aws_instance.a", "aws_instance", []string{"update"}, map[string]any{"disable_api_termination": true}, map[string]any{"disable_api_termination": false}}},
			Input{MaxDestroy: -1}, []string{"protection-removed"}, nil},
		{"dynamodb delete", []rc{{"aws_dynamodb_table.t", "aws_dynamodb_table", []string{"delete"}, map[string]any{"name": "t"}, nil}},
			Input{MaxDestroy: -1}, []string{"stateful-destroyed"}, []string{"destroy-count"}},
		{"DSQL deletion protection off", []rc{{"aws_dsql_cluster.db", "aws_dsql_cluster", []string{"update"}, map[string]any{"deletion_protection_enabled": true}, map[string]any{"deletion_protection_enabled": false}}},
			Input{MaxDestroy: -1}, []string{"protection-removed"}, []string{"stateful-destroyed"}},
		{"DSQL force destroy enabled", []rc{{"aws_dsql_cluster.db", "aws_dsql_cluster", []string{"update"}, map[string]any{"force_destroy": false}, map[string]any{"force_destroy": true}}},
			Input{MaxDestroy: -1}, []string{"protection-removed"}, []string{"stateful-destroyed"}},
		{"Lightsail delete without final snapshot", []rc{{"aws_lightsail_database.db", "aws_lightsail_database", []string{"delete"}, map[string]any{"skip_final_snapshot": true}, nil}},
			Input{MaxDestroy: -1}, []string{"stateful-destroyed", "protection-removed"}, nil},
		{"S3 table bucket replaced with force destroy", []rc{{"aws_s3tables_table_bucket.b", "aws_s3tables_table_bucket", []string{"delete", "create"}, map[string]any{"force_destroy": true}, map[string]any{"force_destroy": false}}},
			Input{MaxDestroy: -1}, []string{"stateful-destroyed", "protection-removed"}, nil},
		{"backup retention to zero", []rc{{"aws_db_instance.d", "aws_db_instance", []string{"update"}, map[string]any{"backup_retention_period": 7.0}, map[string]any{"backup_retention_period": 0.0}}},
			Input{MaxDestroy: -1}, []string{"protection-removed"}, nil},
		{"ssh open via vpc ingress rule", []rc{{"aws_vpc_security_group_ingress_rule.s", "aws_vpc_security_group_ingress_rule", []string{"create"}, nil, map[string]any{"cidr_ipv4": "0.0.0.0/0", "from_port": 22.0, "to_port": 22.0, "ip_protocol": "tcp"}}},
			Input{MaxDestroy: -1}, []string{"exposure"}, nil},
		{"https open is fine", []rc{{"aws_security_group_rule.s", "aws_security_group_rule", []string{"create"}, nil, map[string]any{"type": "ingress", "cidr_blocks": []any{"0.0.0.0/0"}, "from_port": 443.0, "to_port": 443.0, "protocol": "tcp"}}},
			Input{MaxDestroy: -1}, nil, []string{"exposure"}},
		{"admin policy attachment", []rc{{"aws_iam_role_policy_attachment.a", "aws_iam_role_policy_attachment", []string{"create"}, nil, map[string]any{"policy_arn": "arn:aws:iam::aws:policy/AdministratorAccess"}}},
			Input{MaxDestroy: -1}, []string{"exposure"}, nil},
		{"resource * alone is not flagged", []rc{{"aws_iam_policy.p", "aws_iam_policy", []string{"create"}, nil, map[string]any{"policy": `{"Statement":[{"Effect":"Allow","Action":["logs:PutLogEvents"],"Resource":"*"}]}`}}},
			Input{MaxDestroy: -1}, nil, []string{"exposure"}},
		{"public bucket policy", []rc{{"aws_s3_bucket_policy.p", "aws_s3_bucket_policy", []string{"create"}, nil, map[string]any{"policy": `{"Statement":[{"Effect":"Allow","Principal":"*","Action":"s3:GetObject","Resource":"*"}]}`}}},
			Input{MaxDestroy: -1}, []string{"exposure"}, nil},
		{"lock table change", []rc{{"aws_dynamodb_table.lock", "aws_dynamodb_table", []string{"update"}, map[string]any{"name": "tf-locks"}, map[string]any{"name": "tf-locks"}}},
			Input{MaxDestroy: -1, Backend: &preflight.Backend{Type: "s3", Config: map[string]string{"bucket": "b", "dynamodb_table": "tf-locks"}}}, []string{"state-infrastructure"}, nil},
		{"out of scope", []rc{{"module.net.aws_vpc.v", "aws_vpc", []string{"update"}, map[string]any{}, map[string]any{}}},
			Input{MaxDestroy: -1, Scope: []string{"module.app.*"}}, []string{"out-of-scope"}, nil},
		{"in scope", []rc{{"module.app.aws_instance.a", "aws_instance", []string{"update"}, map[string]any{}, map[string]any{}}},
			Input{MaxDestroy: -1, Scope: []string{"module.app.*"}}, nil, []string{"out-of-scope"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := c.in
			in.PlanJSON = planJSON(c.changes...)
			r, err := Evaluate(in, R)
			if err != nil {
				t.Fatal(err)
			}
			got := rules(t, r)
			for _, w := range c.want {
				if _, ok := got[w]; !ok {
					t.Errorf("missing %s; got %v", w, got)
				}
			}
			for _, n := range c.not {
				if _, ok := got[n]; ok {
					t.Errorf("unexpected %s; got %+v", n, r.Findings)
				}
			}
		})
	}
}

// TestLargePlanLatency measures evaluation of a 1,000-resource plan against
// the spec's 1 second target.
func TestLargePlanLatency(t *testing.T) {
	var changes []rc
	for i := 0; i < 1000; i++ {
		typ := []string{"aws_instance", "aws_s3_bucket", "aws_security_group", "aws_iam_policy", "aws_db_instance"}[i%5]
		changes = append(changes, rc{fmt.Sprintf("module.m%d.%s.r", i%20, typ), typ, []string{"update"},
			map[string]any{"tags": map[string]any{"n": i}, "deletion_protection": true},
			map[string]any{"tags": map[string]any{"n": i + 1}, "deletion_protection": true, "ingress": []any{map[string]any{"from_port": 443.0, "to_port": 443.0, "cidr_blocks": []any{"10.0.0.0/8"}}},
				"policy": `{"Statement":[{"Effect":"Allow","Action":"s3:GetObject","Resource":"*"}]}`}})
	}
	js := planJSON(changes...)
	R := DefaultRules()
	start := time.Now()
	r, err := Evaluate(Input{PlanJSON: js, MaxDestroy: 0}, R)
	el := time.Since(start)
	if err != nil || r.Changes != 1000 {
		t.Fatalf("err %v changes %d", err, r.Changes)
	}
	t.Logf("1000-resource plan (%d KB JSON) evaluated in %s", len(js)/1024, el)
	if el > time.Second {
		t.Errorf("plan evaluation took %s, over the 1s target", el)
	}
}

// TestPlanTooLarge checks the F7 size cap: an oversized plan is a critical
// finding (so protected tiers block) instead of being parsed for seconds.
func TestPlanTooLarge(t *testing.T) {
	big := make([]byte, maxPlanBytes+1)
	res, err := Evaluate(Input{PlanJSON: big, MaxDestroy: 0}, DefaultRules())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(res.Findings) != 1 || res.Findings[0].Rule != "plan-too-large" || res.Findings[0].Severity != preflight.Critical {
		t.Fatalf("want one critical plan-too-large finding, got %+v", res.Findings)
	}
}

func TestUnprotectedStatefulCreate(t *testing.T) {
	R := DefaultRules()

	// Narrowed F11: ask (High) only when a DB is created with BOTH deletion
	// protection off AND the final snapshot skipped — no safety net at all.
	res, _ := Evaluate(Input{MaxDestroy: -1, PlanJSON: planJSON(
		rc{"aws_db_instance.d", "aws_db_instance", []string{"create"}, nil,
			map[string]any{"deletion_protection": false, "skip_final_snapshot": true}},
	)}, R)
	sev := rules(t, res)
	if s, ok := sev["stateful-unprotected-create"]; !ok || s != preflight.High {
		t.Fatalf("want High stateful-unprotected-create, got findings %+v", res.Findings)
	}
	if _, ok := sev["stateful-destroyed"]; ok {
		t.Fatalf("create must not be a destroy: %+v", res.Findings)
	}

	// Protection off but a final snapshot kept: allowed, recorded as an Info
	// note (not the High ask).
	res2, _ := Evaluate(Input{MaxDestroy: -1, PlanJSON: planJSON(
		rc{"aws_db_instance.d", "aws_db_instance", []string{"create"}, nil,
			map[string]any{"deletion_protection": false, "skip_final_snapshot": false}},
	)}, R)
	sev2 := rules(t, res2)
	if _, ok := sev2["stateful-unprotected-create"]; ok {
		t.Fatalf("partial-protection create must not ask: %+v", res2.Findings)
	}
	if s, ok := sev2["stateful-create-note"]; !ok || s != preflight.Info {
		t.Fatalf("want an Info stateful-create-note, got %+v", res2.Findings)
	}

	// Fully protected create: clean, no finding at all.
	res3, _ := Evaluate(Input{MaxDestroy: -1, PlanJSON: planJSON(
		rc{"aws_db_instance.d", "aws_db_instance", []string{"create"}, nil,
			map[string]any{"deletion_protection": true, "skip_final_snapshot": false}},
	)}, R)
	sev3 := rules(t, res3)
	if _, ok := sev3["stateful-unprotected-create"]; ok {
		t.Fatalf("protected create should be clean: %+v", res3.Findings)
	}
	if _, ok := sev3["stateful-create-note"]; ok {
		t.Fatalf("protected create should not be noted: %+v", res3.Findings)
	}

	// Deletion protection left unset counts as off: the AWS provider sends
	// null, and AWS creates the database unprotected.
	for _, typ := range []string{"aws_db_instance", "aws_rds_cluster"} {
		unset, _ := Evaluate(Input{MaxDestroy: -1, PlanJSON: planJSON(
			rc{typ + ".d", typ, []string{"create"}, nil,
				map[string]any{"deletion_protection": nil, "skip_final_snapshot": true}},
		)}, R)
		if s, ok := rules(t, unset)["stateful-unprotected-create"]; !ok || s != preflight.High {
			t.Fatalf("%s: unset deletion protection with the snapshot skipped should ask: %+v", typ, unset.Findings)
		}
		if ev := evidence(unset, "stateful-unprotected-create"); !strings.Contains(ev, "deletion protection not set (off)") {
			t.Fatalf("%s: evidence should say the protection is not set: %q", typ, ev)
		}
	}
	absent, _ := Evaluate(Input{MaxDestroy: -1, PlanJSON: planJSON(
		rc{"aws_db_instance.d", "aws_db_instance", []string{"create"}, nil,
			map[string]any{"skip_final_snapshot": false}},
	)}, R)
	if s, ok := rules(t, absent)["stateful-create-note"]; !ok || s != preflight.Info {
		t.Fatalf("absent deletion protection with a final snapshot kept should be noted: %+v", absent.Findings)
	}
	if _, ok := rules(t, absent)["stateful-unprotected-create"]; ok {
		t.Fatalf("a final snapshot kept must not ask: %+v", absent.Findings)
	}

	// Known only after apply: neither on nor off, so no ask; the note says so.
	unknownPlan := []byte(`{"format_version":"1.2","resource_changes":[{"address":"aws_db_instance.d","mode":"managed","type":"aws_db_instance","name":"d",
		"change":{"actions":["create"],"before":null,"after":{"skip_final_snapshot":true},"after_unknown":{"deletion_protection":true}}}]}`)
	unknown, _ := Evaluate(Input{MaxDestroy: -1, PlanJSON: unknownPlan}, R)
	if _, ok := rules(t, unknown)["stateful-unprotected-create"]; ok {
		t.Fatalf("an unknown deletion protection must not count as off: %+v", unknown.Findings)
	}
	if ev := evidence(unknown, "stateful-create-note"); !strings.Contains(ev, "known only after apply") {
		t.Fatalf("note should say the protection is known only after apply: %q", ev)
	}

	// A non-database stateful resource (e.g. S3 with force_destroy) is no longer
	// flagged on create under the narrowed rule.
	res4, _ := Evaluate(Input{MaxDestroy: -1, PlanJSON: planJSON(
		rc{"aws_s3_bucket.b", "aws_s3_bucket", []string{"create"}, nil,
			map[string]any{"force_destroy": true}},
	)}, R)
	if _, ok := rules(t, res4)["stateful-unprotected-create"]; ok {
		t.Fatalf("non-DB create should not fire the narrowed rule: %+v", res4.Findings)
	}
}

// TestProtectedResources covers the protected_resources config: address
// globs whose destroy or replace is critical whatever the resource type.
func TestProtectedResources(t *testing.T) {
	R := DefaultRules()
	res, _ := Evaluate(Input{MaxDestroy: -1, Protected: []string{"aws_instance.bastion", "module.data.*"}, PlanJSON: planJSON(
		rc{"aws_instance.bastion", "aws_instance", []string{"create", "delete"}, map[string]any{}, map[string]any{}},
		rc{"module.data.aws_instance.x", "aws_instance", []string{"delete"}, map[string]any{}, nil},
		rc{"aws_instance.web", "aws_instance", []string{"delete"}, map[string]any{}, nil},
	)}, R)
	sev := rules(t, res)
	if s, ok := sev["protected-resource"]; !ok || s != preflight.Critical {
		t.Fatalf("want Critical protected-resource, got %+v", res.Findings)
	}
	for _, f := range res.Findings {
		if f.Rule == "protected-resource" {
			if len(f.Evidence) != 2 {
				t.Fatalf("want the bastion and module.data resources only, got %v", f.Evidence)
			}
		}
	}
	// An update to a protected resource is not a destroy.
	res2, _ := Evaluate(Input{MaxDestroy: -1, Protected: []string{"aws_instance.bastion"}, PlanJSON: planJSON(
		rc{"aws_instance.bastion", "aws_instance", []string{"update"}, map[string]any{}, map[string]any{}},
	)}, R)
	if _, ok := rules(t, res2)["protected-resource"]; ok {
		t.Fatalf("update must not fire protected-resource: %+v", res2.Findings)
	}
}

// TestCodeExecution covers spec scenario S12: a provisioner on a resource the
// plan creates, replaces or destroys, and an external data source whose read
// the plan defers to apply, are a High finding. Configuration that the apply
// does not run is not.
func TestCodeExecution(t *testing.T) {
	R := DefaultRules()
	change := func(addr, module, mode, typ, name string, acts ...string) map[string]any {
		return map[string]any{"address": addr, "module_address": module, "mode": mode, "type": typ, "name": name,
			"change": map[string]any{"actions": acts, "before": nil, "after": map[string]any{}}}
	}
	withProv := func(addr, mode, typ, name, prov string) map[string]any {
		r := map[string]any{"address": addr, "mode": mode, "type": typ, "name": name}
		if prov != "" {
			r["provisioners"] = []any{map[string]any{"type": prov}}
		}
		return r
	}
	plan := map[string]any{
		"format_version": "1.2",
		"resource_changes": []any{
			change("aws_instance.a", "", "managed", "aws_instance", "a", "create"),
			change("data.external.secrets", "", "data", "external", "secrets", "read"),
			// A module instance with a string key holding brackets and a dot.
			change(`module.db["a.b]"].null_resource.bootstrap[0]`, `module.db["a.b]"]`, "managed", "null_resource", "bootstrap", "create"),
			change("aws_instance.tainted", "", "managed", "aws_instance", "tainted", "create", "delete"),
			change("null_resource.old", "", "managed", "null_resource", "old", "delete"),
			change("aws_instance.same", "", "managed", "aws_instance", "same", "no-op"),
			change(`aws_instance.tagged["x"]`, "", "managed", "aws_instance", "tagged", "update"),
		},
		"configuration": map[string]any{"root_module": map[string]any{
			"resources": []any{
				withProv("aws_instance.a", "managed", "aws_instance", "a", "local-exec"),
				withProv("data.external.secrets", "data", "external", "secrets", ""),
				withProv("aws_instance.tainted", "managed", "aws_instance", "tainted", "local-exec"),
				withProv("null_resource.old", "managed", "null_resource", "old", "local-exec"),
				withProv("aws_instance.same", "managed", "aws_instance", "same", "local-exec"),
				withProv("aws_instance.tagged", "managed", "aws_instance", "tagged", "remote-exec"),
				// count = 0: in the configuration, no instance in the plan.
				withProv("null_resource.never", "managed", "null_resource", "never", "local-exec"),
				// Read during the plan, so not in resource_changes.
				withProv("data.external.at_plan", "data", "external", "at_plan", ""),
			},
			"module_calls": map[string]any{"db": map[string]any{"source": "./db", "module": map[string]any{
				"resources": []any{withProv("null_resource.bootstrap", "managed", "null_resource", "bootstrap", "remote-exec")},
			}}},
		}},
	}
	js, _ := json.Marshal(plan)
	res, err := Evaluate(Input{MaxDestroy: -1, PlanJSON: js}, R)
	if err != nil {
		t.Fatal(err)
	}
	f := finding(res, "code-execution")
	if f == nil || f.Severity != preflight.High {
		t.Fatalf("want High code-execution, got %+v", res.Findings)
	}
	want := []string{
		"aws_instance.a: provisioner local-exec",
		"aws_instance.tainted: provisioner local-exec",
		"data.external.secrets: external data source runs a program",
		`module.db["a.b]"].null_resource.bootstrap[0]: provisioner remote-exec`,
		"null_resource.old: provisioner local-exec",
	}
	if fmt.Sprint(f.Evidence) != fmt.Sprint(want) {
		t.Fatalf("evidence\n %q\nwant\n %q", f.Evidence, want)
	}
	// A plain plan has no code-execution finding.
	res2, _ := Evaluate(Input{MaxDestroy: -1, PlanJSON: planJSON(rc{"aws_instance.a", "aws_instance", []string{"create"}, nil, map[string]any{}})}, R)
	if _, ok := rules(t, res2)["code-execution"]; ok {
		t.Fatalf("unexpected code-execution: %+v", res2.Findings)
	}
}

func TestStripKeys(t *testing.T) {
	for in, want := range map[string]string{
		"module.a":                      "module.a",
		"module.a[0].module.b":          "module.a.module.b",
		`module.a["x"].module.b["y"]`:   "module.a.module.b",
		`module.a["a.b]c"].module.b[2]`: "module.a.module.b",
		`module.a["q\"]"].module.b`:     "module.a.module.b",
		`module.a["[nested]"]`:          "module.a",
	} {
		if got := stripKeys(in); got != want {
			t.Errorf("stripKeys(%s) = %s, want %s", in, got, want)
		}
	}
}

// TestExposureOnUpdate: an update is flagged only for exposure it adds; a
// create or replace is flagged for everything its planned value exposes.
func TestExposureOnUpdate(t *testing.T) {
	R := DefaultRules()
	ssh := map[string]any{"from_port": 22.0, "to_port": 22.0, "protocol": "tcp", "cidr_blocks": []any{"0.0.0.0/0"}}
	rdp := map[string]any{"from_port": 3389.0, "to_port": 3389.0, "protocol": "tcp", "cidr_blocks": []any{"0.0.0.0/0"}}
	sg := func(tag string, rules ...any) map[string]any {
		return map[string]any{"ingress": rules, "tags": map[string]any{"env": tag}}
	}
	cases := []struct {
		name   string
		acts   []string
		before map[string]any
		after  map[string]any
		want   []string
	}{
		{"tag-only update over an open group", []string{"update"}, sg("a", ssh), sg("b", ssh), nil},
		{"update opens a new port", []string{"update"}, sg("a", ssh), sg("a", ssh, rdp), []string{"aws_security_group.s: ingress from the internet on port 3389"}},
		{"update closes a port", []string{"update"}, sg("a", ssh, rdp), sg("a", ssh), nil},
		{"replace keeps an open port", []string{"delete", "create"}, sg("a", ssh), sg("b", ssh), []string{"aws_security_group.s: ingress from the internet on port 22"}},
		{"create", []string{"create"}, nil, sg("a", ssh), []string{"aws_security_group.s: ingress from the internet on port 22"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res, err := Evaluate(Input{MaxDestroy: -1, PlanJSON: planJSON(rc{"aws_security_group.s", "aws_security_group", c.acts, c.before, c.after})}, R)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			if f := finding(res, "exposure"); f != nil {
				got = f.Evidence
			}
			if fmt.Sprint(got) != fmt.Sprint(c.want) {
				t.Fatalf("exposure %q, want %q", got, c.want)
			}
		})
	}
	// A policy that already granted a wildcard is not re-flagged on update,
	// and a new wildcard is.
	pol := func(actions string) map[string]any {
		return map[string]any{"policy": `{"Statement":[{"Effect":"Allow","Action":` + actions + `,"Resource":"*"}]}`}
	}
	res, _ := Evaluate(Input{MaxDestroy: -1, PlanJSON: planJSON(rc{"aws_iam_policy.p", "aws_iam_policy", []string{"update"}, pol(`"s3:*"`), pol(`["s3:*","ec2:*"]`)})}, R)
	f := finding(res, "exposure")
	if f == nil || fmt.Sprint(f.Evidence) != "[aws_iam_policy.p: IAM policy allows wildcard action ec2:*]" {
		t.Fatalf("want only the new ec2:* wildcard, got %+v", res.Findings)
	}
}

// TestFPStudyPlans replays trimmed plans from the plan-gate false-positive
// study (review/fp-study): real terraform show -json output from public
// examples applied to LocalStack. Day-2 plans (a no-op re-plan, a default-tag
// change) must not raise code-execution or exposure for configuration the
// apply does not run or exposure that was already there; the create plans
// still must.
func TestFPStudyPlans(t *testing.T) {
	R := DefaultRules()
	cases := []struct {
		file string
		rule string
		want []string
	}{
		{"lambda-simple-create.json", "code-execution", []string{"module.lambda_function.null_resource.archive[0]: provisioner local-exec"}},
		{"lambda-simple-noop.json", "code-execution", nil},
		{"lambda-simple-tags.json", "code-execution", nil},
		{"ec2-complete-create.json", "exposure", []string{
			`module.ec2_complete.aws_iam_role_policy_attachment.this["AdministratorAccess"]: attaches AdministratorAccess`,
			"module.security_group.aws_security_group_rule.ingress_rules[1]: ingress from the internet on all ports",
		}},
		{"ec2-complete-tags.json", "exposure", nil},
	}
	for _, c := range cases {
		t.Run(c.file, func(t *testing.T) {
			js, err := os.ReadFile(filepath.Join("testdata", "fpstudy", c.file))
			if err != nil {
				t.Fatal(err)
			}
			res, err := Evaluate(Input{MaxDestroy: -1, PlanJSON: js}, R)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			if f := finding(res, c.rule); f != nil {
				if f.Severity != preflight.High {
					t.Errorf("%s severity %s, want high", c.rule, f.Severity)
				}
				got = f.Evidence
			}
			if fmt.Sprint(got) != fmt.Sprint(c.want) {
				t.Fatalf("%s evidence %q, want %q", c.rule, got, c.want)
			}
		})
	}
}

func finding(r *Result, rule string) *preflight.Finding {
	for i := range r.Findings {
		if r.Findings[i].Rule == rule {
			return &r.Findings[i]
		}
	}
	return nil
}

// State JSON is not a plan: judging it as an empty one allowed anything
// (finding 2T21).
func TestStateJSONIsNotAPlan(t *testing.T) {
	state := []byte(`{"format_version":"1.0","terraform_version":"1.9.0","values":{"root_module":{"resources":[]}}}`)
	if _, err := Evaluate(Input{PlanJSON: state}, DefaultRules()); err == nil {
		t.Fatal("state JSON was evaluated as a plan")
	}
}

// Action invocations run provider operations the resource changes do not
// describe (finding 2T5).
func TestPlanActions(t *testing.T) {
	plan := []byte(`{"format_version":"1.2","planned_values":{},"resource_changes":[],"action_invocations":[{"address":"action.aws_lambda_invoke.wipe"}]}`)
	res, err := Evaluate(Input{PlanJSON: plan}, DefaultRules())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Findings) != 1 || res.Findings[0].Rule != "plan-actions" || res.Findings[0].Severity != preflight.High {
		t.Fatalf("findings %+v", res.Findings)
	}
}

// Equivalent forms of an exposure are exposures too (findings 2T16, 2T19).
func TestExposureEquivalents(t *testing.T) {
	create := []string{"create"}
	cases := []struct {
		name    string
		rc      rc
		exposed bool
	}{
		{"NotAction", rc{"aws_iam_policy.p", "aws_iam_policy", create, nil, map[string]any{"policy": `{"Statement":[{"Effect":"Allow","NotAction":"iam:DeleteRole","Resource":"*"}]}`}}, true},
		{"principal list", rc{"aws_s3_bucket_policy.p", "aws_s3_bucket_policy", create, nil, map[string]any{"policy": `{"Statement":[{"Effect":"Allow","Principal":{"AWS":["arn:aws:iam::1:root","*"]},"Action":"s3:GetObject"}]}`}}, true},
		{"empty condition", rc{"aws_s3_bucket_policy.p", "aws_s3_bucket_policy", create, nil, map[string]any{"policy": `{"Statement":[{"Effect":"Allow","Principal":"*","Action":"s3:GetObject","Condition":{}}]}`}}, true},
		{"real condition", rc{"aws_s3_bucket_policy.p", "aws_s3_bucket_policy", create, nil, map[string]any{"policy": `{"Statement":[{"Effect":"Allow","Principal":"*","Action":"s3:GetObject","Condition":{"StringEquals":{"aws:SourceVpce":"vpce-1"}}}]}`}}, false},
		{"split CIDR", rc{"aws_security_group_rule.r", "aws_security_group_rule", create, nil, map[string]any{"type": "ingress", "cidr_blocks": []any{"0.0.0.0/1", "128.0.0.0/1"}, "from_port": 22.0, "to_port": 22.0, "protocol": "tcp"}}, true},
		{"office CIDR", rc{"aws_security_group_rule.r", "aws_security_group_rule", create, nil, map[string]any{"type": "ingress", "cidr_blocks": []any{"203.0.113.0/24"}, "from_port": 22.0, "to_port": 22.0, "protocol": "tcp"}}, false},
		{"default security group", rc{"aws_default_security_group.d", "aws_default_security_group", create, nil, map[string]any{"ingress": []any{map[string]any{"cidr_blocks": []any{"0.0.0.0/0"}, "from_port": 0.0, "to_port": 0.0, "protocol": "-1"}}}}, true},
		{"role managed policy", rc{"aws_iam_role.r", "aws_iam_role", create, nil, map[string]any{"managed_policy_arns": []any{"arn:aws:iam::aws:policy/AdministratorAccess"}}}, true},
		{"role trust any principal", rc{"aws_iam_role.r", "aws_iam_role", create, nil, map[string]any{"assume_role_policy": `{"Statement":[{"Effect":"Allow","Principal":{"AWS":"*"},"Action":"sts:AssumeRole"}]}`}}, true},
		{"publicly accessible", rc{"aws_db_instance.db", "aws_db_instance", []string{"update"}, map[string]any{"publicly_accessible": false}, map[string]any{"publicly_accessible": true}}, true},
		{"AllUsers grant", rc{"aws_s3_bucket_acl.a", "aws_s3_bucket_acl", create, nil, map[string]any{"access_control_policy": []any{map[string]any{"grant": []any{map[string]any{"grantee": []any{map[string]any{"uri": "http://acs.amazonaws.com/groups/global/AllUsers"}}}}}}}}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r, err := Evaluate(Input{PlanJSON: planJSON(c.rc), MaxDestroy: -1}, DefaultRules())
			if err != nil {
				t.Fatal(err)
			}
			if _, got := rules(t, r)["exposure"]; got != c.exposed {
				t.Fatalf("exposure %v, want %v: %+v", got, c.exposed, r.Findings)
			}
		})
	}
}

// Action lists show -json never writes still count (finding 3T3).
func TestNonCanonicalActions(t *testing.T) {
	for _, acts := range [][]string{{"Delete"}, {"delete", "delete"}, {"update", "delete"}, {"forget"}} {
		r, err := Evaluate(Input{PlanJSON: planJSON(rc{"aws_db_instance.db", "aws_db_instance", acts, map[string]any{"identifier": "db"}, nil}), MaxDestroy: -1}, DefaultRules())
		if err != nil {
			t.Fatal(err)
		}
		if len(r.Deletes)+len(r.Replaces) == 0 {
			t.Errorf("%v: no delete or replace", acts)
		}
	}
}

// Every attribute the exposure rules read is flagged when the plan knows it
// only after apply (4H14).
func TestUnknownWatchedTypes(t *testing.T) {
	for typ, attr := range map[string]string{
		"aws_iam_role":                   "assume_role_policy",
		"aws_iam_role_policy_attachment": "policy_arn",
		"aws_default_security_group":     "ingress",
		"aws_db_instance":                "publicly_accessible",
	} {
		list := []map[string]any{{"address": typ + ".x", "mode": "managed", "type": typ, "name": "x",
			"change": map[string]any{"actions": []string{"create"}, "before": nil, "after": map[string]any{}, "after_unknown": map[string]any{attr: true}}}}
		b, _ := json.Marshal(map[string]any{"format_version": "1.2", "resource_changes": list})
		res, err := Evaluate(Input{MaxDestroy: -1, PlanJSON: b}, DefaultRules())
		if err != nil {
			t.Fatal(err)
		}
		if f := finding(res, "unknown-watched"); f == nil {
			t.Errorf("%s.%s unknown: not flagged (%+v)", typ, attr, res.Findings)
		}
	}
}

// A replace is routine only for a listed type that the plan deletes and
// creates, with nothing else said about it.
func TestRoutineReplaces(t *testing.T) {
	R := DefaultRules()
	replace := []string{"delete", "create"}
	sgOpen := map[string]any{"type": "ingress", "cidr_blocks": []any{"0.0.0.0/0"}, "from_port": 22.0, "to_port": 22.0, "protocol": "tcp"}
	sgOffice := map[string]any{"type": "ingress", "cidr_blocks": []any{"203.0.113.0/24"}, "from_port": 22.0, "to_port": 22.0, "protocol": "tcp"}
	cases := []struct {
		name      string
		rc        rc
		protected []string
		routine   bool
	}{
		{"launch template", rc{"aws_launch_template.app", "aws_launch_template", replace, map[string]any{}, map[string]any{}}, nil, true},
		{"create before destroy", rc{"aws_ecs_task_definition.app", "aws_ecs_task_definition", []string{"create", "delete"}, map[string]any{}, map[string]any{}}, nil, true},
		{"in a module", rc{`module.svc["a"].aws_launch_configuration.lc[0]`, "aws_launch_configuration", replace, map[string]any{}, map[string]any{}}, nil, true},
		{"rule to an office range", rc{"aws_security_group_rule.r", "aws_security_group_rule", replace, sgOffice, sgOffice}, nil, true},
		{"instance: not listed", rc{"aws_instance.web", "aws_instance", replace, map[string]any{}, map[string]any{}}, nil, false},
		{"autoscaling group: not listed", rc{"aws_autoscaling_group.g", "aws_autoscaling_group", replace, map[string]any{}, map[string]any{}}, nil, false},
		{"unknown type", rc{"google_compute_instance_template.t", "google_compute_instance_template", replace, map[string]any{}, map[string]any{}}, nil, false},
		{"database", rc{"aws_db_instance.db", "aws_db_instance", replace, map[string]any{}, map[string]any{}}, nil, false},
		{"delete of a listed type", rc{"aws_launch_template.app", "aws_launch_template", []string{"delete"}, map[string]any{}, nil}, nil, false},
		{"update of a listed type", rc{"aws_launch_template.app", "aws_launch_template", []string{"update"}, map[string]any{}, map[string]any{}}, nil, false},
		{"unknown action beside a create", rc{"aws_launch_template.app", "aws_launch_template", []string{"forget", "create"}, map[string]any{}, map[string]any{}}, nil, false},
		{"three actions", rc{"aws_launch_template.app", "aws_launch_template", []string{"delete", "create", "update"}, map[string]any{}, map[string]any{}}, nil, false},
		{"listed in protected_resources", rc{"aws_launch_template.app", "aws_launch_template", replace, map[string]any{}, map[string]any{}}, []string{"aws_launch_template.app"}, false},
		{"protected_resources by type glob", rc{"aws_launch_template.app", "aws_launch_template", replace, map[string]any{}, map[string]any{}}, []string{"aws_launch_template.*"}, false},
		{"protected_resources by type glob, in a module", rc{`module.svc["a"].aws_launch_configuration.lc[0]`, "aws_launch_configuration", replace, map[string]any{}, map[string]any{}}, []string{"*aws_launch_configuration.*"}, false},
		{"a type glob without the star does not reach into a module", rc{"module.svc.aws_launch_configuration.lc", "aws_launch_configuration", replace, map[string]any{}, map[string]any{}}, []string{"aws_launch_configuration.*"}, true},
		{"rule opened to the internet", rc{"aws_security_group_rule.r", "aws_security_group_rule", replace, sgOffice, sgOpen}, nil, false},
		{"rule that was already open", rc{"aws_security_group_rule.r", "aws_security_group_rule", replace, sgOpen, sgOpen}, nil, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r, err := Evaluate(Input{PlanJSON: planJSON(c.rc), MaxDestroy: -1, Protected: c.protected}, R)
			if err != nil {
				t.Fatal(err)
			}
			if got := len(r.RoutineReplaces) == 1; got != c.routine {
				t.Fatalf("routine %v, want %v: replaces %v, routine %v, findings %+v", got, c.routine, r.Replaces, r.RoutineReplaces, r.Findings)
			}
			// What is routine is still counted as a replace.
			if c.routine && (len(r.Replaces) != 1 || r.Replaces[0] != r.RoutineReplaces[0]) {
				t.Fatalf("replaces %v, routine %v", r.Replaces, r.RoutineReplaces)
			}
		})
	}
}

// A replaced resource whose provisioner would run is not routine, and one
// in data mode never is.
func TestRoutineReplaceRunsNoCode(t *testing.T) {
	change := func(addr, mode, typ, name string) map[string]any {
		return map[string]any{"address": addr, "mode": mode, "type": typ, "name": name,
			"change": map[string]any{"actions": []string{"delete", "create"}, "before": map[string]any{}, "after": map[string]any{}}}
	}
	plan := map[string]any{
		"format_version": "1.2",
		"resource_changes": []any{
			change("null_resource.deploy", "managed", "null_resource", "deploy"),
			change("null_resource.marker", "managed", "null_resource", "marker"),
			change("data.null_resource.odd", "data", "null_resource", "odd"),
		},
		"configuration": map[string]any{"root_module": map[string]any{"resources": []any{
			map[string]any{"address": "null_resource.deploy", "mode": "managed", "type": "null_resource", "name": "deploy", "provisioners": []any{map[string]any{"type": "local-exec"}}},
			map[string]any{"address": "null_resource.marker", "mode": "managed", "type": "null_resource", "name": "marker"},
		}}},
	}
	b, _ := json.Marshal(plan)
	r, err := Evaluate(Input{PlanJSON: b, MaxDestroy: -1}, DefaultRules())
	if err != nil {
		t.Fatal(err)
	}
	if len(r.RoutineReplaces) != 1 || r.RoutineReplaces[0] != "null_resource.marker" {
		t.Fatalf("routine %v, want only null_resource.marker; findings %+v", r.RoutineReplaces, r.Findings)
	}
	if _, ok := rules(t, r)["code-execution"]; !ok {
		t.Fatalf("no code-execution finding: %+v", r.Findings)
	}
}

// The routine list says what is known to hold no data: it shares nothing
// with the stateful list, and the types left off on purpose stay off.
func TestRoutineReplaceTypesData(t *testing.T) {
	R := DefaultRules()
	if len(R.RoutineReplaceTypes) == 0 {
		t.Fatal("no routine_replace_types in the rules")
	}
	for _, typ := range R.RoutineReplaceTypes {
		if R.stateful[typ] {
			t.Errorf("%s is on both the stateful and the routine list", typ)
		}
	}
	for _, typ := range []string{"aws_instance", "aws_autoscaling_group", "aws_api_gateway_deployment", "aws_lb_target_group_attachment", "aws_autoscaling_attachment", "aws_iam_policy_attachment"} {
		if R.routine[typ] {
			t.Errorf("%s is on the routine list: replacing it can cause an outage, or detaches a policy from everything it was attached to", typ)
		}
	}
}

// TestGCPRules covers the Google Cloud stateful types and protections in
// rules/gcp.json, which load next to the AWS ones.
func TestGCPRules(t *testing.T) {
	R := DefaultRules()
	eval := func(changes ...rc) *Result {
		t.Helper()
		res, err := Evaluate(Input{MaxDestroy: -1, PlanJSON: planJSON(changes...)}, R)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	sqlState := map[string]any{"name": "orders", "deletion_protection": false,
		"settings": []any{map[string]any{"retain_backups_on_delete": false}}}

	// A Cloud SQL instance destroyed: a stateful destroy, and its backups go with it.
	res := eval(rc{"google_sql_database_instance.orders", "google_sql_database_instance", []string{"delete"}, sqlState, nil})
	if s := rules(t, res)["stateful-destroyed"]; s != preflight.Critical {
		t.Fatalf("want critical stateful-destroyed, got %+v", res.Findings)
	}
	if ev := evidence(res, "protection-removed"); !strings.Contains(ev, "backups deleted with the instance while it is being deleted") {
		t.Fatalf("want the lost backups named, got %q", ev)
	}

	// deletion_protection turned off on an update.
	res = eval(rc{"google_sql_database_instance.orders", "google_sql_database_instance", []string{"update"},
		map[string]any{"deletion_protection": true}, map[string]any{"deletion_protection": false}})
	if ev := evidence(res, "protection-removed"); !strings.Contains(ev, "deletion protection turned off") {
		t.Fatalf("want deletion protection turned off, got %+v", res.Findings)
	}

	// Removing a protection the provider keeps when unset is not a finding...
	res = eval(rc{"google_redis_instance.cache", "google_redis_instance", []string{"update"},
		map[string]any{"deletion_protection": true}, map[string]any{"deletion_protection": nil}})
	if _, ok := rules(t, res)["protection-removed"]; ok {
		t.Fatalf("unset deletion_protection on a Redis instance still protects it: %+v", res.Findings)
	}
	// ...but removing one whose default is off is.
	res = eval(rc{"google_secret_manager_secret.db", "google_secret_manager_secret", []string{"update"},
		map[string]any{"deletion_protection": true}, map[string]any{"deletion_protection": nil}})
	if ev := evidence(res, "protection-removed"); !strings.Contains(ev, "the setting is removed") {
		t.Fatalf("a removed secret deletion_protection should be a finding: %+v", res.Findings)
	}

	// A bucket destroyed with force_destroy set, and a dataset set to drop its tables.
	res = eval(rc{"google_storage_bucket.assets", "google_storage_bucket", []string{"delete"},
		map[string]any{"name": "assets", "force_destroy": true}, nil})
	if s := rules(t, res)["stateful-destroyed"]; s != preflight.Critical {
		t.Fatalf("want critical stateful-destroyed for a bucket, got %+v", res.Findings)
	}
	if ev := evidence(res, "protection-removed"); !strings.Contains(ev, "forced bucket destroy enabled") {
		t.Fatalf("want forced destroy named, got %q", ev)
	}
	res = eval(rc{"google_bigquery_dataset.events", "google_bigquery_dataset", []string{"update"},
		map[string]any{"delete_contents_on_destroy": false}, map[string]any{"delete_contents_on_destroy": true}})
	if ev := evidence(res, "protection-removed"); !strings.Contains(ev, "tables deleted with the dataset") {
		t.Fatalf("want delete_contents_on_destroy named, got %+v", res.Findings)
	}

	// String-valued protections.
	res = eval(rc{"google_bigtable_table.t", "google_bigtable_table", []string{"update"},
		map[string]any{"deletion_protection": "PROTECTED"}, map[string]any{"deletion_protection": "UNPROTECTED"}})
	if _, ok := rules(t, res)["protection-removed"]; !ok {
		t.Fatalf("want UNPROTECTED flagged, got %+v", res.Findings)
	}
	res = eval(rc{"google_project.p", "google_project", []string{"update"},
		map[string]any{"deletion_policy": "PREVENT"}, map[string]any{"deletion_policy": "DELETE"}})
	if _, ok := rules(t, res)["protection-removed"]; !ok {
		t.Fatalf("want deletion_policy DELETE flagged, got %+v", res.Findings)
	}

	// A type the rules do not list is counted, not judged as stateful.
	res = eval(rc{"google_compute_network.vpc", "google_compute_network", []string{"delete"}, map[string]any{"name": "vpc"}, nil})
	if _, ok := rules(t, res)["stateful-destroyed"]; ok {
		t.Fatalf("a VPC is not stateful: %+v", res.Findings)
	}
}
