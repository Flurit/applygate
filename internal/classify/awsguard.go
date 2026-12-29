package classify

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"

	"github.com/Flurit/applygate/internal/plangate"
	"github.com/Flurit/applygate/internal/shell"
)

// awsStackTools maps the programs that manage CloudFormation stacks beside
// the aws CLI to the subcommand that deletes them.
var awsStackTools = map[string]string{"sam": "delete", "cdk": "destroy", "eksctl": "delete"}

// awsStackPackages maps the npm packages that install cdk to the program.
var awsStackPackages = map[string]string{"cdk": "cdk", "aws-cdk": "cdk"}

// Options that may come before the subcommand, with and without a value.
var (
	awsStackValueOpts = map[string]map[string]bool{
		"sam": toSet("--profile", "--region", "--config-env", "--config-file", "--stack-name", "--s3-bucket", "--s3-prefix"),
		"cdk": toSet("--app", "-a", "--build", "--ca-bundle-path", "--context", "-c", "--output", "-o", "--plugin", "-p", "--profile",
			"--proxy", "--role-arn", "-r", "--concurrency"),
		"eksctl": toSet("--profile", "-p", "--region", "-r", "--color", "-C", "--verbose", "-v", "--name", "-n", "--config-file", "-f",
			"--cluster", "--timeout"),
	}
	awsStackBoolOpts = map[string]map[string]bool{
		"sam": toSet("--debug", "--no-prompts", "--save-params", "--info", "--version"),
		"cdk": toSet("--all", "--asset-metadata", "--ci", "--debug", "--ec2creds", "-i", "--exclusively", "-e", "--force", "-f",
			"--ignore-errors", "--json", "-j", "--lookups", "--no-lookups", "--no-color", "--notices", "--no-notices", "--path-metadata",
			"--staging", "--no-staging", "--strict", "--trace", "--verbose", "-v", "-vv", "-vvv", "--version-reporting", "--no-version-reporting"),
		"eksctl": toSet("--dumpLogs", "-d", "--wait", "-w", "--force", "--approve"),
	}
)

// awsStackDelete classifies sam delete, cdk destroy (directly or through
// npx, npm exec, pnpm, yarn or bun) and eksctl delete: they delete the same
// resources aws cloudformation delete-stack does. Their other subcommands
// have no rules, and ok is false.
func awsStackDelete(base Action, name string, args []shell.Word) (Action, bool) {
	if p, rest, ok := runnerPackage(name, args); ok {
		name, args = awsStackPackages[p], rest
	}
	verb := awsStackTools[name]
	if verb == "" {
		return Action{}, false
	}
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
			case awsStackValueOpts[name][w.Text]:
				i++
			case strings.HasPrefix(w.Text, "-"):
			case w.Text != verb || asksHelp(args):
				return Action{}, false
			default:
				a.Sub = name + " " + verb
				a.Class, a.Why = CloudDestructive, name+" "+verb+" deletes stacks and the resources in them"
				return a, true
			}
		}
		return Action{}, false
	}
	a, ok := bothWays(one, base, args, awsStackValueOpts[name], awsStackBoolOpts[name], 1)
	if !ok {
		return a, false
	}
	a.Engine = "aws"
	flags := []string{"--profile"}
	if name == "eksctl" {
		flags = append(flags, "-p")
	}
	for _, f := range flags {
		if v := flagValue(args, f); v != "" {
			a.Profile = v
		}
	}
	if a.Profile == "" {
		a.Profile = a.Env["AWS_PROFILE"]
	}
	if f := flagUnresolved(args, flags...); f != "" {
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

// awsWeakens says how an aws call that deletes nothing opens the account up
// or blinds it, "" when it does neither as far as its command line shows. A
// value the line does not hold (file://policy.json, a variable) is not
// judged here: the call stays a cloud write.
func awsWeakens(svc, op string, args []shell.Word) string {
	switch svc + " " + op {
	case "cloudtrail stop-logging", "cloudtrail stop-event-data-store-ingestion":
		return "stops the audit log"
	case "iam attach-user-policy", "iam attach-role-policy", "iam attach-group-policy",
		"sso-admin attach-managed-policy-to-permission-set":
		for _, w := range args {
			if p := plangate.AdminPolicyIn(w.Text); p != "" {
				return "grants " + p
			}
		}
	case "iam create-policy-version":
		if !strings.Contains(" "+strings.Join(texts(args), " ")+" ", " --set-as-default ") {
			return "" // the version is not in force yet
		}
		return adminDocumentIn(args)
	case "iam put-user-policy", "iam put-role-policy", "iam put-group-policy", "sso-admin put-inline-policy-to-permission-set":
		return adminDocumentIn(args)
	case "ec2 authorize-security-group-ingress", "ec2 modify-security-group-rules":
		if what := opensPort(args); what != "" {
			return "opens " + what + " to the internet"
		}
	}
	return ""
}

func adminDocumentIn(args []shell.Word) string {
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
