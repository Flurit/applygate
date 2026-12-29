package classify

import "testing"

func TestCloudCredentialReads(t *testing.T) {
	for _, cmd := range []string{
		"aws redshift get-cluster-credentials --db-user admin --cluster-identifier prod",
		"aws redshift-serverless get-credentials --workgroup-name w",
		"aws lightsail get-relational-database-master-user-password --relational-database-name prod",
		"aws lightsail get-instance-access-details --instance-name i",
		"aws ec2 get-password-data --instance-id i-1",
		"aws codeartifact get-authorization-token --domain d --query authorizationToken --output text",
		"aws ecr-public get-login-password", "aws eks get-token --cluster-name c",
		"aws sso get-role-credentials --role-name r --account-id 1 --access-token t",
		"aws sts assume-role --role-arn arn:aws:iam::1:role/r --role-session-name s", "aws sts get-federation-token --name n",
		"aws ssm get-parameter-history --name /x --with-decryption",
		"aws apigateway get-api-key --api-key k --include-value", "aws apigateway get-api-keys --include-val",
		"aws dsql generate-db-connect-admin-auth-token --hostname h",
		"az storage account keys list -n acct -g rg", "az storage account keys list --output json --account-name acct",
		"az storage account show-connection-string -n acct", "az cosmosdb keys list -n db -g rg --type connection-strings",
		"az acr credential show -n reg", "az redis list-keys -n r -g rg", "az --output json functionapp keys list -n f -g rg",
		"az webapp deployment list-publishing-credentials -n w -g rg", "az webapp config connection-string list -n w -g rg",
		"az iot hub device-identity connection-string show --device-id d --hub-name h",
		"az search service admin-key show --service-name s -g rg", "az signalr key list -n s -g rg",
		"az containerapp secret list -n a -g rg --show-values", "az keyvault --debug secret show --name n --vault-name v",
		"az account --verbose get-access-token",
		"gcloud services api-keys get-key-string k", "gcloud redis instances get-auth-string r --region us-east1",
		"gcloud beta secrets versions access latest --secret s", "gcloud config config-helper --format=json", "gcloud sql generate-login-token",
		"gcloud vmware private-clouds vcenter credentials describe --private-cloud p",
	} {
		if a := first(classify(t, cmd, "/r/envs/dev", nil)); a.Class != CredentialAccess {
			t.Errorf("%s: got %s, want credential-access", cmd, a.Class)
		}
	}
	// Reads that name a credential without printing one.
	for _, cmd := range []string{
		"aws iam get-account-password-policy", "aws iam get-access-key-last-used --access-key-id a", "aws iam list-access-keys",
		"aws iam get-credential-report", "aws secretsmanager list-secrets", "aws secretsmanager describe-secret --secret-id s",
		"aws secretsmanager get-random-password", "aws kms list-keys", "aws waf get-change-token", "aws sts get-caller-identity",
		"aws sts get-access-key-info --access-key-id a", "aws ssm get-parameter-history --name /x", "aws apigateway get-api-keys",
		"aws managedblockchain-query get-token-balance --token-identifier t",
		"az keyvault secret list --vault-name v", "az keyvault key list --vault-name v", "az acr token list -r reg", "az ad app credential list --id i",
		"az containerapp secret list -n a -g rg", "az sql db show-connection-string -c ado.net", "az aks get-credentials -g rg -n c",
		"gcloud secrets list", "gcloud kms keys list --keyring k --location l", "gcloud redis instances describe r",
		"gcloud services api-keys list", "gcloud container clusters get-credentials c",
	} {
		if a := first(classify(t, cmd, "/r/envs/dev", nil)); a.Class != ReadOnly {
			t.Errorf("%s: got %s, want read-only", cmd, a.Class)
		}
	}
}

// Azure groups are named after verbs, so the last word of the path decides.
func TestAzureVerbIsTheLastWord(t *testing.T) {
	for cmd, want := range map[string]Class{
		"az search service create -n s -g rg --sku basic":                                  CloudWrite,
		"az search service update --name s --resource-group rg --partition-count 1":        CloudWrite,
		"az search service admin-key regenerate --service-name s -g rg --key-kind primary": CloudWrite,
		"az policy definition version create --name p --rules r.json":                      CloudWrite,
		"az sig gallery-application version create -g rg --gallery-name g":                 CloudWrite,
		"az monitor log-analytics query-pack query update -g rg --query-pack-name q":       CloudWrite,
		"az --output json search service create -n s -g rg":                                CloudWrite,
		"az --only-show-errors search --debug service create -n s -g rg":                   CloudWrite,
		"az search --subscription prod service create -n s":                                CloudWrite,
		"az search $VERB":                                        CloudWrite,
		"az search service delete -n s -g rg":                    CloudDestructive,
		"az account subscription cancel --subscription-id 1":     CloudWrite,
		"az vm frobnicate -n v":                                  CloudWrite,
		"az search service list -g rg":                           ReadOnly,
		"az policy definition version show --name p":             ReadOnly,
		"az lock list -g rg":                                     ReadOnly,
		"az tag list":                                            ReadOnly,
		"az vm show --ids /subscriptions/1/a /subscriptions/1/b": ReadOnly,
		"az vm list -d -o table":                                 ReadOnly,
		"az --subscription dev vm list":                          ReadOnly,
		"az config get core.output":                              ReadOnly,
		"az config set core.output=json":                         CloudWrite,
		"az account show":                                        ReadOnly,
		"az account clear":                                       ReadOnly,
		"az version":                                             ReadOnly,
		"az storage account check-name-availability --name a":    ReadOnly,
		"az vm run-command invoke -g rg -n v --command-id RunShellScript --scripts 'ls' 'cat'": CloudWrite,
	} {
		if a := first(classify(t, cmd, "/r/envs/dev", nil)); a.Class != want {
			t.Errorf("%s: got %s, want %s", cmd, a.Class, want)
		}
	}
}
