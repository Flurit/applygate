package boundary

import (
	"context"
)

// ReplaceCloud swaps what the credential audit asks the cloud CLIs and Google
// Cloud's permission test, and returns a function that puts the real calls
// back. It is for tests of the audit and of the reports that include it.
func ReplaceCloud(
	run func(ctx context.Context, bin string, args ...string) ([]byte, error),
	perms func(ctx context.Context, token, project string, perms []string) ([]string, error),
) (restore func()) {
	oldRun, oldPerms := runCLI, gcpTestPermissions
	runCLI, gcpTestPermissions = run, perms
	return func() { runCLI, gcpTestPermissions = oldRun, oldPerms }
}
