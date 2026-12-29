package plangate

import (
	"strings"
	"sync"
)

// The checks below let the command rules (internal/classify) judge a direct
// AWS call by the same lists and the same reading of a CIDR, a port range
// and an IAM policy as a Terraform plan.

var defaultRules = sync.OnceValue(DefaultRules)

// AdminPolicyIn returns the AWS managed admin policy whose ARN text holds,
// "" when it holds none.
func AdminPolicyIn(text string) string {
	for _, p := range defaultRules().AdminPolicies {
		_, rest, ok := strings.Cut(text, ":policy/"+p)
		// AdministratorAccess-Amplify is another, narrower policy.
		if ok && (rest == "" || !strings.ContainsRune("-_+=,.@/", rune(rest[0])) && !isAlnum(rest[0])) {
			return p
		}
	}
	return ""
}

func isAlnum(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// AdminDocument reports whether an IAM policy document allows every action,
// every IAM action, or every action but a few, on every resource: whoever
// holds it is an administrator or can become one.
func AdminDocument(doc string) bool {
	every := func(v string) bool { return v != "" && strings.Contains(v, "*") && strings.Trim(v, "*?:") == "" }
	for _, s := range statements(doc) {
		if s.Effect != "Allow" {
			continue
		}
		all := false
		for _, r := range stringsOf(s.Resource) {
			all = all || every(r)
		}
		if !all {
			continue
		}
		if len(s.NotAction) > 0 {
			return true
		}
		for _, a := range stringsOf(s.Action) {
			svc, act, _ := strings.Cut(a, ":")
			if every(a) || strings.EqualFold(svc, "iam") && every(act) {
				return true
			}
		}
	}
	return false
}

// OpenAdminPort names the admin or database ports a security group rule
// opens to the internet, "" when it opens none.
func OpenAdminPort(protocol string, from, to int, cidrs []string) string {
	switch strings.ToLower(protocol) {
	case "icmp", "icmpv6", "1", "58":
		return "" // from and to are an ICMP type and code
	}
	open := cidrsWide(cidrs)
	for _, c := range cidrs {
		open = open || wideCIDR(c)
	}
	if !open {
		return ""
	}
	what, _ := defaultRules().portHit(from, to, strings.ToLower(protocol))
	return what
}
