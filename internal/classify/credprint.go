package classify

import (
	"slices"
	"strings"
)

// The calls below read, as their verb says, and what they print is a
// credential. Commands that only name one (a key's ID, a secret's name) or
// store it for a client (aks get-credentials writes the kubeconfig) are not
// listed. Those of the aws CLI are in rules/aws.json.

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
