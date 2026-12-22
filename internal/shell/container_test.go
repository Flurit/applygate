package shell

import (
	"os"
	"strings"
	"testing"
)

// The Terraform a container runs is found however it is started: by a shell
// or a wrapper, through --entrypoint, or from a script on a mount. What else
// the container runs is not reported, since it acts on the container's files.
func TestContainerCommandIsFollowed(t *testing.T) {
	files := map[string]string{"/repo/deploy.sh": "#!/bin/sh\ncd infra\nterraform destroy -auto-approve\n"}
	read := func(p string) ([]byte, error) {
		if b, ok := files[p]; ok {
			return []byte(b), nil
		}
		return nil, os.ErrNotExist
	}
	const mount = `docker run --rm -v "$PWD:/w" -w /w `
	cases := []struct {
		cmd  string
		want string // "dir: command" of each engine call, joined by "; "
	}{
		// --entrypoint
		{mount + `--entrypoint sh hashicorp/terraform:1.9 -c "terraform destroy -auto-approve"`, "/repo: terraform destroy -auto-approve"},
		{mount + `--entrypoint=/bin/sh hashicorp/terraform:1.9 -c "terraform init && terraform destroy"`, "/repo: terraform init; /repo: terraform destroy"},
		{mount + `--entrypoint "" hashicorp/terraform:1.9 sh -c "terraform destroy"`, "/repo: terraform destroy"},
		{mount + `--entrypoint= hashicorp/terraform:1.9 terraform destroy`, "/repo: terraform destroy"},
		{mount + `--entrypoint terraform alpine destroy`, "/repo: terraform destroy"},
		{mount + `--entrypoint /usr/bin/tofu alpine destroy`, "/repo: /usr/bin/tofu destroy"},
		{`podman run -v $PWD:/w -w /w --entrypoint '["sh","-c"]' alpine 'terraform destroy'`, "/repo: terraform destroy"},
		{mount + `--entrypoint cat hashicorp/terraform:1.9 /etc/os-release`, ""},
		// a shell or a wrapper
		{mount + `alpine sh -c "terraform destroy"`, "/repo: terraform destroy"},
		{mount + `alpine/terragrunt sh -c "terragrunt destroy"`, "/repo: terragrunt destroy"},
		{mount + `alpine timeout 60 terraform destroy`, "/repo: terraform destroy"},
		{mount + `alpine env TF_IN_AUTOMATION=1 terraform destroy`, "/repo: terraform destroy"},
		{mount + `alpine tini -- terraform destroy`, "/repo: terraform destroy"},
		{`docker exec app sh -c 'terraform destroy'`, ": terraform destroy"},
		{`docker exec -it -u root -w /srv app bash -lc 'cd x; terraform destroy'`, ": terraform destroy"},
		{`docker container exec app sh -c 'terraform destroy'`, ": terraform destroy"},
		{`docker compose exec app sh -c 'terraform destroy'`, ": terraform destroy"},
		{"docker exec -i app sh <<'E'\nterraform destroy\nE", ": terraform destroy"},
		{`echo 'terraform destroy' | docker exec -i app sh`, ": terraform destroy"},
		{`docker exec app sh -c "bash -c 'terraform destroy'"`, ": terraform destroy"},
		// directories
		{`docker run -v $PWD:/w alpine sh -c "cd /w/envs/prod && terraform destroy"`, "/repo/envs/prod: terraform destroy"},
		{`docker run -v $PWD:/w alpine sh -c "terraform -chdir=/w/envs/prod destroy"`, ": terraform -chdir=/repo/envs/prod destroy"},
		{mount + `alpine sh -c "cd /other && terraform destroy"`, ": terraform destroy"},
		// a script on a mount
		{mount + `alpine sh deploy.sh`, "/repo/infra: terraform destroy -auto-approve"},
		{mount + `alpine /w/deploy.sh`, "/repo/infra: terraform destroy -auto-approve"},
		{`docker run alpine sh /deploy.sh`, ""},
		// options that take a value before the image
		{`docker run --gpus all --shm-size 1g -v $PWD:/w -w /w hashicorp/terraform destroy`, "/repo: terraform destroy"},
		{`docker run -v $PWD:/w -itw /w hashicorp/terraform destroy`, "/repo: terraform destroy"},
		// the host's functions are not the container's
		{`terraform() { :; }; docker exec app terraform destroy`, ": terraform destroy"},
		// text, not a call
		{`docker exec app sh -c 'echo terraform destroy'`, ""},
		{`docker build -t terraform .`, ""},
	}
	for _, c := range cases {
		res := Analyze(c.cmd, Options{Dir: "/repo", Env: map[string]string{"PWD": "/repo"}, ReadFile: read})
		var got []string
		for _, inv := range res.Invocations {
			if n := ProgName(inv.Name()); tfEngines[n] {
				got = append(got, inv.Dir+": "+joinWords(inv.Args))
			}
		}
		if g := strings.Join(got, "; "); g != c.want {
			t.Errorf("%s\n got %q\nwant %q", c.cmd, g, c.want)
		}
	}
}

// What a container's shell does besides Terraform adds nothing: no writes on
// the host, no invocations, no problems.
func TestContainerKeepsOnlyTerraform(t *testing.T) {
	for _, cmd := range []string{
		"docker exec app sh -c 'rm -rf /app/tmp && echo x > /root/.claude/settings.json'",
		`docker exec app sh -c "$CMD"`,
		"docker exec -it app bash",
		"docker exec app sh /deploy.sh",
	} {
		res := Analyze(cmd, Options{Dir: "/repo", ReadFile: func(string) ([]byte, error) { return nil, os.ErrNotExist }})
		if len(res.Invocations) != 1 || ProgName(res.Invocations[0].Name()) != "docker" || len(res.Problems) != 0 {
			t.Errorf("%q: %+v", cmd, res)
		}
	}
	// A string that cannot be resolved but names Terraform is a problem or a
	// call, never silence.
	res := Analyze(`docker exec app sh -c "terraform $X"`, Options{Dir: "/repo"})
	if len(res.Invocations)+len(res.Problems) < 2 {
		t.Errorf("an unresolved terraform command in a container is not reported: %+v", res)
	}
	// The docker call stays one that may run code the analysis does not see.
	_, _, unseen := PlainShapeUnseen("docker exec app sh -c 'terraform plan; ./x'", Analyze("docker exec app sh -c 'terraform plan; ./x'", Options{Dir: "/repo"}))
	if unseen == "" {
		t.Error("a container command that is only partly followed counts as followed")
	}
}

// What else a container runs is kept apart, for the guard-file rules, with
// its words as the host's paths and nothing for a path outside the mounts.
func TestContainerCommandsOnMounts(t *testing.T) {
	for _, c := range []struct{ cmd, want string }{
		{`docker run -v $PWD:/w -w /w alpine sh -c "rm .applygate.yaml"`, "/repo: rm .applygate.yaml"},
		{`docker run -v $PWD:/w alpine sh -c "rm -rf /w"`, ": rm -rf /repo"},
		{`docker run -v $PWD:/w alpine rm -rf /w`, ": rm -rf /repo"},
		{`docker run -v $PWD:/w alpine sh -c "cd /w/sub && dd of=/w/.applygate.yaml"`, "/repo/sub: dd of=/repo/.applygate.yaml"},
		{`docker run -v $PWD:/w -w /w alpine sh -c "sh -c 'date' > .applygate.yaml"`, "/repo: date; /repo: >.applygate.yaml"},
		// The working directory or the mounts are not known.
		{`docker run -v $PWD:/w alpine sh -c "rm .applygate.yaml x"`, ": rm /repo/.applygate.yaml <>"},
		{`docker exec app sh -c "rm /srv/.applygate.yaml"`, ": rm /srv/.applygate.yaml"},
		{`docker compose run app sh -c "rm .applygate.yaml"`, ": rm /repo/.applygate.yaml"},
		// Nothing of the host's.
		{`docker run alpine sh -c "rm .applygate.yaml"`, ""},
		{`docker run -v $PWD:/w -w /w alpine sh -c "cd /tmp && rm /etc/.applygate.yaml"`, ""},
		{`docker exec app sh -c "rm -rf /tmp/x; echo y > z"`, ""},
	} {
		res := Analyze(c.cmd, Options{Dir: "/repo", Env: map[string]string{"PWD": "/repo"}, GuardNeedles: []string{".applygate.yaml"},
			ReadFile: func(string) ([]byte, error) { return nil, os.ErrNotExist }})
		var got []string
		for _, inv := range res.OnMounts {
			var w []string
			for _, a := range inv.Args {
				if a.Text == "" {
					a.Text = "<>"
				}
				w = append(w, a.Text)
			}
			for _, r := range inv.Redirs {
				w = append(w, r.Op+r.Target.Text)
			}
			if len(w) > 0 {
				got = append(got, inv.Dir+": "+strings.Join(w, " "))
			}
		}
		if g := strings.Join(got, "; "); g != c.want {
			t.Errorf("%s\n got %q\nwant %q", c.cmd, g, c.want)
		}
	}
}
