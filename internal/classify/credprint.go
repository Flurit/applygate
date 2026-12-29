package classify

import (
	"slices"
	"strings"
)

// The calls below read, as their verb says, and what they print is a
// credential. Commands that only name one (a key's ID, a secret's name) or
// store it for a client (aks get-credentials writes the kubeconfig) are not
// listed.

// awsCredentialReads are the calls whose name does not follow a pattern
// awsPrintsCredential knows.
var awsCredentialReads = toSet(
	"secretsmanager get-secret-value", "secretsmanager batch-get-secret-value",
	"sts assume-role", "sts assume-role-with-saml", "sts assume-role-with-web-identity", "sts assume-root",
	"rds generate-db-auth-token", "dsql generate-db-connect-auth-token", "dsql generate-db-connect-admin-auth-token",
	"iam create-access-key", "iam create-login-profile",
	"cognito-idp get-tokens-from-refresh-token",
	"lightsail get-instance-access-details", "storagegateway describe-chap-credentials",
	"ivs get-stream-key", "ivs batch-get-stream-key",
	"location describe-key", "appsync list-api-keys", "bedrock-agentcore get-resource-api-key",
)

// awsNotCredentials are the calls that only look like one.
var awsNotCredentials = toSet(
	"iam get-account-password-policy",    // the rules a password must meet
	"secretsmanager get-random-password", // made up on the spot, no one's yet
	"waf get-change-token", "waf-regional get-change-token",
)

// awsPrintsCredential reports an aws call that prints a secret, a password, a
// token or keys. all is the call's arguments as one string.
func awsPrintsCredential(svc, op, all string) bool {
	name := svc + " " + op
	switch {
	case awsNotCredentials[name]:
		return false
	case awsCredentialReads[name]:
		return true
	case svc == "ssm" && (op == "get-parameter" || op == "get-parameters" || op == "get-parameters-by-path" || op == "get-parameter-history"):
		return strings.Contains(all, "--with-decryption") || abbrevOpt(strings.Fields(all), "--with-decryption", 7)
	case svc == "apigateway" && (op == "get-api-key" || op == "get-api-keys"):
		return abbrevOpt(strings.Fields(all), "--include-values", 5)
	}
	// get-session-token, get-cluster-credentials, get-login-password and
	// their like.
	return strings.HasPrefix(op, "get-") &&
		(strings.Contains(op, "credentials") || strings.Contains(op, "password") ||
			strings.HasSuffix(op, "-token") || strings.Contains(op, "-token-for-"))
}

// azCredentialReads are az commands whose last word does not say it.
var azCredentialReads = toSet(
	"keyvault secret show", "keyvault secret download", "account get-access-token",
	"acr credential show", "appconfig credential list", "hdinsight credentials show", "ml online-endpoint get-credentials",
	"containerapp secret show", "containerapp job secret show", "staticwebapp secrets list", "lab secret list", "lab secret show",
	"search service admin-key list", "search service admin-key show", "search service query-key list",
	"eventgrid domain key list", "eventgrid topic key list", "eventgrid partner namespace key list",
	"signalr key list", "webpubsub key show", "network vpn-connection shared-key show",
)

// azPrintsCredential reports an az command that prints a secret, a password,
// a token or keys. path is the command without its options; showsValues says
// that --show-values is among them.
func azPrintsCredential(path []string, showsValues bool) bool {
	n := len(path)
	if n < 2 {
		return false
	}
	name, before, last := strings.Join(path, " "), path[n-2], path[n-1]
	switch {
	case azCredentialReads[name], slices.Contains(path, "get-access-token"):
		return true
	case name == "containerapp secret list" || name == "containerapp job secret list":
		return showsValues
	case last == "show-connection-string":
		// For a database this is a template with {password} in it.
		return !slices.Contains([]string{"sql", "mysql", "postgres", "mariadb", "synapse"}, path[0])
	}
	switch last {
	case "list-keys", "list-read-only-keys", "list-connection-strings", "list-publishing-credentials", "list-publishing-profiles",
		"list-credentials", "list-auth-key", "list-content-keys", "get-encryption-key", "get-shared-keys", "show-secret", "show-rdp-password":
		return true
	case "list", "show":
		// storage account keys list, iot hub connection-string show
		return before == "connection-string" || before == "keys" && last == "list"
	}
	return false
}

// gcloudPrintsCredential reports a gcloud command that prints a secret, a
// token or keys. path is the command without its options.
func gcloudPrintsCredential(path []string) bool {
	if len(path) > 0 && (path[0] == "alpha" || path[0] == "beta" || path[0] == "preview") {
		path = path[1:]
	}
	if len(path) < 2 {
		return false
	}
	for _, p := range path {
		switch p {
		case "print-access-token", "print-identity-token", "print-refresh-token", "get-key-string", "get-auth-string",
			"generate-login-token", "generate-provider-access-token", "fetch-read-token", "fetch-read-write-token":
			return true
		}
	}
	has := func(words ...string) bool { return len(path) >= len(words) && slices.Equal(path[:len(words)], words) }
	return has("secrets", "versions", "access") || has("config", "config-helper") || has("auth", "git-helper") || has("auth", "docker-helper") ||
		(has("vmware", "private-clouds", "nsx", "credentials") || has("vmware", "private-clouds", "vcenter", "credentials")) && slices.Contains(path, "describe") ||
		slices.Contains(path, "auth-tokens") && (slices.Contains(path, "describe") || slices.Contains(path, "list"))
}
