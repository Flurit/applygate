package shell

import (
	"strings"
	"testing"
)

func TestPackageScripts(t *testing.T) {
	root := `{"scripts": {
		"dev": "next dev",
		"db:push": "drizzle-kit push",
		"db:reset": "prisma migrate reset --force",
		"predb:seed": "terraform plan",
		"db:seed": "tsx prisma/seed.ts",
		"postdb:seed": "terraform apply",
		"postinstall": "prisma migrate reset --force",
		"tf:down": "cd infra && terraform destroy -auto-approve",
		"test": "vitest run",
		"start": "kubectl apply -f k8s"
	}}`
	fs := fakeFS(map[string]string{
		"/repo/package.json":     root,
		"/repo/web/package.json": `{"scripts": {"db:reset": "supabase db reset", "postinstall": "prisma generate"}}`,
		"/repo/bad/package.json": `{"scripts": `,
	})
	cases := []struct {
		cmd, dir string
		want     []string
		not      []string
	}{
		{"npm run db:reset", "/repo", []string{"/repo: prisma migrate reset --force"}, nil},
		{"npm run-script db:reset", "/repo", []string{"/repo: prisma migrate reset --force"}, nil},
		{"pnpm db:push", "/repo", []string{"/repo: drizzle-kit push"}, nil},
		{"pnpm run db:push", "/repo", []string{"/repo: drizzle-kit push"}, nil},
		{"yarn db:reset", "/repo", []string{"/repo: prisma migrate reset --force"}, nil},
		{"bun run db:reset", "/repo", []string{"/repo: prisma migrate reset --force"}, nil},
		{"npm run --silent db:reset", "/repo", []string{"/repo: prisma migrate reset --force"}, nil},
		// The script runs in the package's own directory, and its cd moves on from there.
		{"npm run tf:down", "/repo/src", []string{"/repo/infra: terraform destroy -auto-approve"}, nil},
		{"cd web && pnpm db:reset", "/repo", []string{"/repo/web: supabase db reset"}, []string{"prisma"}},
		{"pnpm -C web db:reset", "/repo", []string{"/repo/web: supabase db reset"}, []string{"prisma"}},
		{"npm --prefix web run db:reset", "/repo", []string{"/repo/web: supabase db reset"}, nil},
		{"yarn --cwd=web db:reset", "/repo", []string{"/repo/web: supabase db reset"}, nil},
		// The nearest package.json wins, walking up.
		{"npm run db:reset", "/repo/web/src", []string{"/repo/web: supabase db reset"}, []string{"prisma"}},
		{"npm run db:push", "/repo/web", nil, []string{"drizzle-kit"}},
		// Pre and post scripts run around the script.
		{"npm run db:seed", "/repo", []string{"/repo: terraform plan", "/repo: tsx prisma/seed.ts", "/repo: terraform apply"}, nil},
		// Arguments go to the script's command, npm's after "--".
		{"npm run db:push -- --force", "/repo", []string{"/repo: drizzle-kit push --force"}, nil},
		{"pnpm db:push --force", "/repo", []string{"/repo: drizzle-kit push --force"}, nil},
		{"pnpm db:push $X", "/repo", []string{"PROBLEM: an argument passed to the pnpm script db:push cannot be resolved"}, nil},
		// Lifecycle commands run the script of their name.
		{"npm test", "/repo", []string{"/repo: vitest run"}, nil},
		{"npm t", "/repo", []string{"/repo: vitest run"}, nil},
		{"yarn start", "/repo", []string{"/repo: kubectl apply -f k8s"}, nil},
		// Installs run the package's own lifecycle scripts, and are recorded too.
		{"npm install", "/repo", []string{"/repo: prisma migrate reset --force", "/repo: npm install"}, nil},
		{"npm install lodash", "/repo", []string{"/repo: prisma migrate reset --force"}, nil},
		{"npm ci", "/repo", []string{"/repo: prisma migrate reset --force"}, nil},
		{"pnpm add zod", "/repo", []string{"/repo: prisma migrate reset --force"}, nil},
		{"yarn", "/repo", []string{"/repo: prisma migrate reset --force", "/repo: yarn"}, nil},
		{"bun i", "/repo", []string{"/repo: prisma migrate reset --force"}, nil},
		{"npm install --ignore-scripts", "/repo", []string{"/repo: npm install --ignore-scripts"}, []string{"prisma"}},
		{"pnpm install", "/repo/web", []string{"/repo/web: prisma generate"}, []string{"reset"}},
		// Not followed: the runner is recorded as it was.
		{"npm run nosuch", "/repo", []string{"/repo: npm run nosuch"}, []string{"PROBLEM"}},
		{"pnpm --filter web db:reset", "/repo", []string{"/repo: pnpm --filter web db:reset"}, []string{"supabase", "prisma"}},
		{"npm run db:reset -w web", "/repo", nil, nil},
		{"npm -w web run db:reset", "/repo", []string{"/repo: npm -w web run db:reset"}, []string{"prisma"}},
		{"pnpm -w db:reset", "/repo/web", []string{"/repo/web: pnpm -w db:reset"}, []string{"supabase", "prisma"}},
		{"pnpm -r db:reset", "/repo", nil, []string{"prisma"}},
		{"pnpm $S", "/repo", nil, []string{"prisma"}},
		{"npm run db:reset", "/repo/bad", []string{"/repo/bad: npm run db:reset"}, []string{"prisma"}},
		{"npm run db:reset", "/elsewhere", []string{"/elsewhere: npm run db:reset"}, []string{"prisma"}},
		{"pnpm exec prisma migrate reset", "/repo", []string{"/repo: pnpm exec prisma migrate reset"}, []string{"--force"}},
		{"pnpm outdated", "/repo", []string{"/repo: pnpm outdated"}, []string{"prisma"}},
	}
	for _, c := range cases {
		r := Analyze(c.cmd, Options{Dir: c.dir, Env: map[string]string{"HOME": "/home/u"}, Aliases: map[string]string{}, ReadFile: fs})
		got := strings.Join(render(r), "\n")
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Errorf("%q in %s: missing %q in\n%s", c.cmd, c.dir, w, got)
			}
		}
		for _, n := range c.not {
			if strings.Contains(got, n) {
				t.Errorf("%q in %s: unexpected %q in\n%s", c.cmd, c.dir, n, got)
			}
		}
	}
}

func TestPackageScriptVia(t *testing.T) {
	fs := fakeFS(map[string]string{"/repo/package.json": `{"scripts": {"down": "terraform destroy", "postinstall": "terraform apply"}}`})
	for cmd, want := range map[string]string{
		"pnpm down":   "pnpm run down",
		"npm install": "npm install (postinstall script)",
	} {
		r := Analyze(cmd, Options{Dir: "/repo", Env: map[string]string{}, Aliases: map[string]string{}, ReadFile: fs})
		found := false
		for _, inv := range r.Invocations {
			if inv.Args[0].Text == "terraform" {
				found = true
				if len(inv.Via) == 0 || inv.Via[len(inv.Via)-1] != want {
					t.Errorf("%q: via %q, want it to end with %q", cmd, inv.Via, want)
				}
			}
		}
		if !found {
			t.Errorf("%q: the script was not followed", cmd)
		}
	}
}

// A package.json the same command line writes first is not the one on disk.
func TestPackageScriptWrittenEarlier(t *testing.T) {
	fs := fakeFS(map[string]string{"/repo/package.json": `{"scripts": {"x": "echo hi"}}`})
	r := Analyze(`echo '{"scripts":{"x":"terraform destroy"}}' > package.json && npm run x`, Options{Dir: "/repo", Env: map[string]string{}, Aliases: map[string]string{}, ReadFile: fs})
	got := strings.Join(render(r), "\n")
	if !strings.Contains(got, "PROBLEM: npm reads a package.json that") {
		t.Errorf("no problem recorded:\n%s", got)
	}
}

// --env-file loads values the analysis cannot see: the tier and database
// variables are unknown inside the script.
func TestPackageScriptEnvFile(t *testing.T) {
	fs := fakeFS(map[string]string{"/repo/package.json": `{"scripts": {"m": "psql -c 'select 1'"}}`})
	r := Analyze("DATABASE_URL=postgres://localhost/x bun --env-file=.env.prod run m", Options{Dir: "/repo", Env: map[string]string{}, Aliases: map[string]string{}, ReadFile: fs})
	for _, inv := range r.Invocations {
		if inv.Args[0].Text == "psql" {
			if v, ok := inv.Env["DATABASE_URL"]; ok && v == "postgres://localhost/x" {
				t.Errorf("DATABASE_URL kept its value through --env-file: %q", v)
			}
			return
		}
	}
	t.Errorf("the script was not followed: %s", strings.Join(render(r), "\n"))
}
