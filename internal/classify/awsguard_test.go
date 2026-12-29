package classify

import "testing"

func TestAWSStackDelete(t *testing.T) {
	for cmd, want := range map[string]Class{
		"sam delete --no-prompts":                            CloudDestructive,
		"sam delete --stack-name api --region eu-west-1":     CloudDestructive,
		"sam --debug delete":                                 CloudDestructive,
		"cdk destroy --force":                                CloudDestructive,
		"cdk destroy 'Api*' --app 'node bin/app.js'":         CloudDestructive,
		"cdk --app 'node bin/app.js' destroy --all":          CloudDestructive,
		"cdk --some-new-option destroy":                      CloudDestructive,
		"cdk --some-new-option value destroy":                CloudDestructive,
		"npx cdk destroy":                                    CloudDestructive,
		"npx -y aws-cdk@2 destroy --force":                   CloudDestructive,
		"npx -p aws-cdk cdk destroy":                         CloudDestructive,
		"npm exec -- cdk destroy":                            CloudDestructive,
		"pnpm exec cdk destroy":                              CloudDestructive,
		"yarn cdk destroy":                                   CloudDestructive,
		"bunx cdk destroy":                                   CloudDestructive,
		"bash -c 'cdk destroy --force'":                      CloudDestructive,
		"echo y | cdk destroy":                               CloudDestructive,
		"eksctl delete cluster --name prod":                  CloudDestructive,
		"eksctl delete nodegroup --cluster prod --name ng-1": CloudDestructive,
		"eksctl --region us-east-1 delete cluster -f c.yaml": CloudDestructive,
		"cdk $CMD":                     Dynamic,
		"cdk destroy --force --help":   CloudDestructive, // --help could be a value: judged as the delete
		"cdk destroy --help":           "",
		"sam delete --help":            "",
		"eksctl delete cluster --help": "",
		"cdk deploy --all":             "",
		"cdk deploy destroy":           "",
		"cdk diff":                     "",
		"npx cdk synth":                "",
		"sam build && sam deploy --stack-name delete":            "",
		"sam deploy --guided":                                    "",
		"eksctl get cluster":                                     "",
		"eksctl create cluster --name delete":                    "",
		"npx cowsay destroy":                                     "",
		"git commit -m 'stop running cdk destroy or sam delete'": "",
	} {
		if a := first(classify(t, cmd, "/r/envs/dev", nil)); a.Class != want {
			t.Errorf("%q: class %q (%s), want %q", cmd, a.Class, a.Why, want)
		}
	}
	for cmd, want := range map[string]string{
		"cdk destroy --profile prod":                 "prod",
		"npx cdk --profile=prod destroy":             "prod",
		"sam delete --profile prod":                  "prod",
		"eksctl delete cluster --name c -p prod":     "prod",
		"AWS_PROFILE=prod sam delete":                "prod",
		"AWS_PROFILE=dev cdk destroy --profile prod": "prod",
		"cdk destroy -p plugin":                      "", // -p is --plugin here
	} {
		if a := first(classify(t, cmd, "/r/envs/dev", nil)); a.Profile != want || a.Class != CloudDestructive {
			t.Errorf("%q: profile %q class %q, want %q", cmd, a.Profile, a.Class, want)
		}
	}
	if a := first(classify(t, "cdk destroy --profile $P", "/r/envs/dev", nil)); a.TargetUnknown == "" {
		t.Error("an unresolved --profile does not make the account unknown")
	}
}

func TestAWSWeakens(t *testing.T) {
	const (
		attach = "aws iam attach-user-policy --user-name u --policy-arn "
		sg     = "aws ec2 authorize-security-group-ingress --group-id sg-1 "
		admin  = `{"Statement":[{"Effect":"Allow","Action":"*","Resource":"*"}]}`
	)
	for cmd, want := range map[string]Class{
		// The audit trail.
		"aws cloudtrail stop-logging --name t":  SecurityWeakening,
		"aws cloudtrail start-logging --name t": CloudWrite,
		// Admin access.
		attach + "arn:aws:iam::aws:policy/AdministratorAccess":                                                      SecurityWeakening,
		attach + "arn:aws-us-gov:iam::aws:policy/IAMFullAccess":                                                     SecurityWeakening,
		"aws iam attach-role-policy --role-name r --policy-arn=arn:aws:iam::aws:policy/AdministratorAccess":         SecurityWeakening,
		`aws iam attach-role-policy --cli-input-json '{"PolicyArn":"arn:aws:iam::aws:policy/AdministratorAccess"}'`: SecurityWeakening,
		"P=arn:aws:iam::aws:policy/AdministratorAccess; " + attach + "$P":                                           SecurityWeakening,
		attach + "arn:aws:iam::aws:policy/ReadOnlyAccess":                                                           CloudWrite,
		attach + "arn:aws:iam::aws:policy/AdministratorAccess-Amplify":                                              CloudWrite,
		attach + "$ARN": CloudWrite,
		"aws iam detach-user-policy --user-name u --policy-arn arn:aws:iam::aws:policy/AdministratorAccess":                       CloudWrite,
		"aws iam put-role-policy --role-name r --policy-name p --policy-document '" + admin + "'":                                 SecurityWeakening,
		"aws iam put-role-policy --role-name r --policy-name p --policy-document file://p.json":                                   CloudWrite,
		`aws iam put-role-policy --policy-document '{"Statement":{"Effect":"Allow","Action":["iam:*"],"Resource":["*"]}}'`:        SecurityWeakening,
		`aws iam put-role-policy --policy-document '{"Statement":{"Effect":"Allow","NotAction":"iam:*","Resource":"*"}}'`:         SecurityWeakening,
		`aws iam put-role-policy --policy-document '{"Statement":{"Effect":"Allow","Action":"s3:*","Resource":"*"}}'`:             CloudWrite,
		`aws iam put-role-policy --policy-document '{"Statement":{"Effect":"Allow","Action":"*","Resource":"arn:aws:s3:::b/*"}}'`: CloudWrite,
		`aws iam put-role-policy --policy-document '{"Statement":{"Effect":"Deny","Action":"*","Resource":"*"}}'`:                 CloudWrite,
		"aws iam create-policy-version --policy-arn a --set-as-default --policy-document '" + admin + "'":                         SecurityWeakening,
		"aws iam create-policy-version --policy-arn a --policy-document '" + admin + "'":                                          CloudWrite,
		"aws sso-admin attach-managed-policy-to-permission-set --managed-policy-arn arn:aws:iam::aws:policy/AdministratorAccess":  SecurityWeakening,
		// Ports.
		sg + "--protocol tcp --port 22 --cidr 0.0.0.0/0":                                             SecurityWeakening,
		sg + "--protocol tcp --port=22 --cidr=0.0.0.0/0":                                             SecurityWeakening,
		sg + "--protocol tcp --port 20-30 --cidr 0.0.0.0/1":                                          SecurityWeakening,
		sg + "--protocol tcp --port 5432 --cidr 0.0.0.0/0":                                           SecurityWeakening,
		sg + "--protocol tcp --port 0-65535 --cidr 0.0.0.0/0":                                        SecurityWeakening,
		sg + "--protocol tcp --port all --cidr 0.0.0.0/0":                                            SecurityWeakening,
		sg + "--protocol all --cidr 0.0.0.0/0":                                                       SecurityWeakening,
		sg + "--protocol -1 --cidr 0.0.0.0/0":                                                        SecurityWeakening,
		sg + "--protocol tcp --port 443 --cidr 0.0.0.0/0":                                            CloudWrite,
		sg + "--protocol tcp --port 22 --cidr 10.0.0.0/8":                                            CloudWrite,
		sg + "--protocol tcp --port 22 --cidr $IP":                                                   CloudWrite,
		sg + "--protocol tcp --port 22 --source-group sg-2":                                          CloudWrite,
		sg + "--protocol icmp --port -1 --cidr 0.0.0.0/0":                                            CloudWrite,
		sg + "--ip-permissions 'IpProtocol=tcp,FromPort=22,ToPort=22,IpRanges=[{CidrIp=0.0.0.0/0}]'": SecurityWeakening,
		sg + "--ip-permissions 'IpProtocol=tcp,FromPort=22,ToPort=22,Ipv6Ranges=[{CidrIpv6=::/0}]'":  SecurityWeakening,
		sg + "--ip-permissions IpProtocol=tcp,FromPort=443,ToPort=443,IpRanges='[{CidrIp=0.0.0.0/0}]' IpProtocol=tcp,FromPort=22,ToPort=22,IpRanges='[{CidrIp=0.0.0.0/0}]'":                  SecurityWeakening,
		sg + "--ip-permissions IpProtocol=tcp,FromPort=443,ToPort=443,IpRanges='[{CidrIp=0.0.0.0/0}]' IpProtocol=tcp,FromPort=22,ToPort=22,IpRanges='[{CidrIp=10.0.0.0/8}]'":                 CloudWrite,
		sg + `--ip-permissions '[{"IpProtocol":"tcp","FromPort":22,"ToPort":22,"IpRanges":[{"CidrIp":"0.0.0.0/0"}]}]'`:                                                                       SecurityWeakening,
		sg + `--ip-permissions '[{"IpProtocol":"-1","IpRanges":[{"CidrIp":"0.0.0.0/0"}]}]'`:                                                                                                  SecurityWeakening,
		sg + `--ip-permissions '[{"IpProtocol":"tcp","FromPort":443,"ToPort":443,"IpRanges":[{"CidrIp":"0.0.0.0/0"}]}]'`:                                                                     CloudWrite,
		`aws ec2 authorize-security-group-ingress --cli-input-json '{"GroupId":"sg-1","IpProtocol":"tcp","FromPort":22,"ToPort":22,"CidrIp":"0.0.0.0/0"}'`:                                   SecurityWeakening,
		"aws ec2 modify-security-group-rules --group-id sg-1 --security-group-rules 'SecurityGroupRuleId=sgr-1,SecurityGroupRule={IpProtocol=tcp,FromPort=22,ToPort=22,CidrIpv4=0.0.0.0/0}'": SecurityWeakening,
		"aws ec2 authorize-security-group-egress --group-id sg-1 --protocol tcp --port 22 --cidr 0.0.0.0/0":                                                                                  CloudWrite,
		"aws ec2 revoke-security-group-ingress --group-id sg-1 --protocol tcp --port 22 --cidr 0.0.0.0/0":                                                                                    CloudDestructive,
	} {
		if a := first(classify(t, cmd, "/r/envs/dev", nil)); a.Class != want {
			t.Errorf("%q: class %q (%s), want %q", cmd, a.Class, a.Why, want)
		}
	}
}
