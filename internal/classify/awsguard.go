package classify

import (
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Flurit/applygate/internal/plangate"
	"github.com/Flurit/applygate/internal/shell"
)

// awsChecks are the checks rules/aws.json names.
var awsChecks = map[string]check{
	"admin-policy": func(_ []string, args []shell.Word) string {
		for _, w := range args {
			if p := plangate.AdminPolicyIn(w.Text); p != "" {
				return "grants " + p
			}
		}
		return ""
	},
	"admin-document": adminDocumentIn,
	"admin-document-in-force": func(operands []string, args []shell.Word) string {
		if !strings.Contains(" "+strings.Join(texts(args), " ")+" ", " --set-as-default ") {
			return "" // the version is not in force yet
		}
		return adminDocumentIn(operands, args)
	},
	"open-port": func(_ []string, args []shell.Word) string {
		if what := opensPort(args); what != "" {
			return "opens " + what + " to the internet"
		}
		return ""
	},
	// The destination is the last path, but an option's value may sit among
	// the paths, so any s3:// word after the source counts.
	"s3-upload": func(operands []string, _ []shell.Word) string {
		if len(operands) > 1 && slices.ContainsFunc(operands[1:], func(p string) bool { return strings.HasPrefix(p, "s3://") }) {
			return "uploads objects"
		}
		return ""
	},
	"secret-setting": func(operands []string, _ []shell.Word) string {
		if len(operands) > 0 && isSecretEnv(strings.ToUpper(operands[0])) {
			return "prints credentials"
		}
		return ""
	},
}

// awsStackDelete classifies sam delete, cdk destroy (directly or through
// npx, npm exec, pnpm, yarn or bun) and eksctl delete: they delete the same
// resources aws cloudformation delete-stack does. Their other subcommands
// have no rules, and ok is false.
func awsStackDelete(base Action, name string, args []shell.Word) (Action, bool) {
	tool, args := awsRules.tool(name, args)
	if tool == nil {
		return Action{}, false
	}
	name = tool.Program
	one := func(base Action, args []shell.Word) (Action, bool) {
		a := base
		a.Engine = "aws"
		for i := 0; i < len(args); i++ {
			w := args[i]
			switch {
			case !w.Resolved && strings.HasPrefix(w.Prefix, "-"):
			case !w.Resolved:
				a.Class, a.Why = Dynamic, name+"'s subcommand is not known when the command is checked"
				return a, true
			case tool.Flags.Value[w.Text]:
				i++
			case strings.HasPrefix(w.Text, "-"):
			case w.Text != tool.Delete || asksHelp(args):
				return Action{}, false
			default:
				a.Sub = name + " " + tool.Delete
				a.Class, a.Why = CloudDestructive, a.Sub+" "+tool.Why
				return a, true
			}
		}
		return Action{}, false
	}
	a, ok := bothWays(one, base, args, tool.Flags.Value, tool.Flags.Bool, 1)
	if !ok {
		return a, false
	}
	a.Engine = "aws"
	for _, f := range tool.Profile {
		if v := flagValue(args, f); v != "" {
			a.Profile = v
		}
	}
	if a.Profile == "" {
		a.Profile = a.Env["AWS_PROFILE"]
	}
	if f := flagUnresolved(args, tool.Profile...); f != "" {
		a.TargetUnknown = name + " " + f + " cannot be resolved statically, so the account it acts on is unknown"
	}
	return a, true
}

// asksHelp reports a --help or -h that cannot be another option's value:
// the tool then prints its help and does nothing else.
func asksHelp(args []shell.Word) bool {
	for i, w := range args {
		if w.Text == "--" || !w.Resolved {
			return false
		}
		if (w.Text == "--help" || w.Text == "-h") && (i == 0 || !strings.HasPrefix(args[i-1].Text, "-")) {
			return true
		}
	}
	return false
}

// The checks that weaken an account read only what the command line shows. A
// value the line does not hold (file://policy.json, a variable) is not
// judged: the call stays a cloud write.

func adminDocumentIn(_ []string, args []shell.Word) string {
	for _, w := range args {
		if plangate.AdminDocument(optionValue(w.Text)) {
			return "grants a policy that allows every action, or every IAM action"
		}
	}
	return ""
}

// optionValue is the value in --name=VALUE, or the word itself.
func optionValue(t string) string {
	if _, v, ok := strings.Cut(t, "="); ok && strings.HasPrefix(t, "--") {
		return v
	}
	return t
}

var (
	ruleField = regexp.MustCompile(`\b(IpProtocol|FromPort|ToPort)\s*=\s*"?([^",}\]\s]+)`)
	ruleCIDR  = regexp.MustCompile(`\bCidrI(?:p|pv4|pv6)\s*=\s*"?([^",}\]\s]+)`)
)

// opensPort names the admin or database ports a security group call opens to
// the internet: from --protocol, --port and --cidr, and from the rules given
// in the CLI's shorthand or as JSON.
func opensPort(args []shell.Word) string {
	port := flagValue(args, "--port")
	from, to, isRange := strings.Cut(port, "-")
	if port == "-1" || port == "all" {
		from, isRange = "-1", false
	}
	if !isRange {
		to = from
	}
	if what := openRule(flagValue(args, "--protocol"), from, to, []string{flagValue(args, "--cidr")}); what != "" {
		return what
	}
	for _, w := range args {
		v := optionValue(w.Text)
		var doc any
		if json.Unmarshal([]byte(v), &doc) == nil {
			if what := openInJSON(doc); what != "" {
				return what
			}
			continue
		}
		f := map[string]string{}
		for _, m := range ruleField.FindAllStringSubmatch(v, -1) {
			f[m[1]] = m[2]
		}
		var cidrs []string
		for _, m := range ruleCIDR.FindAllStringSubmatch(v, -1) {
			cidrs = append(cidrs, m[1])
		}
		if what := openRule(f["IpProtocol"], f["FromPort"], f["ToPort"], cidrs); what != "" {
			return what
		}
	}
	return ""
}

// openInJSON looks for the rule objects, which name an IpProtocol, anywhere
// in a JSON value.
func openInJSON(v any) string {
	switch t := v.(type) {
	case []any:
		for _, e := range t {
			if what := openInJSON(e); what != "" {
				return what
			}
		}
	case map[string]any:
		if proto, ok := t["IpProtocol"].(string); ok {
			port := func(k string) string {
				if n, ok := t[k].(float64); ok {
					return strconv.Itoa(int(n))
				}
				return ""
			}
			return openRule(proto, port("FromPort"), port("ToPort"), jsonCIDRs(t))
		}
		for _, e := range t {
			if what := openInJSON(e); what != "" {
				return what
			}
		}
	}
	return ""
}

func jsonCIDRs(v any) []string {
	var out []string
	switch t := v.(type) {
	case []any:
		for _, e := range t {
			out = append(out, jsonCIDRs(e)...)
		}
	case map[string]any:
		for k, e := range t {
			if s, ok := e.(string); ok && (k == "CidrIp" || k == "CidrIpv4" || k == "CidrIpv6") {
				out = append(out, s)
				continue
			}
			out = append(out, jsonCIDRs(e)...)
		}
	}
	return out
}

// openRule judges one rule. Every port is open when the protocol is all, and
// for tcp or udp when the port is -1; a port that is missing or cannot be
// read opens nothing here.
func openRule(proto, from, to string, cidrs []string) string {
	f, err1 := strconv.Atoi(from)
	t, err2 := strconv.Atoi(to)
	if err1 != nil || err2 != nil {
		if proto != "-1" && proto != "all" {
			return ""
		}
	}
	return plangate.OpenAdminPort(proto, f, t, cidrs)
}
