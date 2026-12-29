package workspace

import (
	"strings"
	"testing"
)

func TestDecodeRows(t *testing.T) {
	for _, raw := range []string{
		`[{"Name":"app","Status":"running(1)","ConfigFiles":"/srv/app/compose.yml"}]`,
		"{\"Name\":\"app\",\"Status\":\"running(1)\",\"ConfigFiles\":\"/srv/app/compose.yml\"}\n\n",
	} {
		rows, err := decodeRows[Project](raw)
		if err != nil || len(rows) != 1 || rows[0].Name != "app" {
			t.Fatalf("%v %v", rows, err)
		}
	}
	if rows, err := decodeRows[Project]("   \n\t "); err != nil || len(rows) != 0 {
		t.Fatalf("empty input: %v %v", rows, err)
	}
	if _, err := decodeRows[Project](`{invalid`); err == nil {
		t.Fatal("expected JSON decode error")
	}
	if _, err := decodeRows[Project](`[{"Name":123}]`); err == nil {
		t.Fatal("expected JSON type error")
	}
}

func TestComposeCommand(t *testing.T) {
	cmd, err := composeCommand(Project{Name: "app", ConfigFiles: "/srv/my app/compose.yml"}, "restart")
	if err != nil || !strings.Contains(cmd, "'/srv/my app/compose.yml'") {
		t.Fatalf("%s %v", cmd, err)
	}
	cmd, err = composeCommand(Project{Name: "app", ConfigFiles: "/srv/it's/a.yml, /srv/b.yaml"}, "start")
	if err != nil || !strings.Contains(cmd, `'/srv/it'\''s/a.yml'`) || !strings.Contains(cmd, "'/srv/b.yaml'") {
		t.Fatalf("quoting failed: %s %v", cmd, err)
	}
	if _, err = composeCommand(Project{Name: "app;id", ConfigFiles: "/x"}, "start"); err == nil {
		t.Fatal("unsafe name accepted")
	}
	if _, err = composeCommand(Project{Name: "app", ConfigFiles: "/x"}, "down"); err == nil {
		t.Fatal("unsupported action accepted")
	}
	if _, err = composeCommand(Project{Name: "app", ConfigFiles: "relative/compose.yml"}, "start"); err == nil {
		t.Fatal("relative file accepted")
	}
	if _, err = composeCommand(Project{Name: "app", ConfigFiles: "/a\nb.yml"}, "start"); err == nil {
		t.Fatal("newline file accepted")
	}
}

func TestComposeSpecAndOperations(t *testing.T) {
	spec := ComposeSpec{
		Name:      "demo_stack-1",
		Directory: "/opt/my stack",
		Files:     []string{"/opt/my stack/compose.yml", "/opt/my stack/override.yaml"},
	}
	for _, op := range []string{"validate", "services", "pull", "build", "deploy", "recreate", "logs"} {
		cmd, err := composeOperation(spec, op)
		if err != nil || !strings.Contains(cmd, "--project-name 'demo_stack-1'") {
			t.Fatalf("op %s: %s %v", op, cmd, err)
		}
	}
	if _, err := composeOperation(spec, "down"); err == nil {
		t.Fatal("down should be rejected")
	}
	if _, err := composePrefix(ComposeSpec{Name: "bad name", Directory: "/opt", Files: []string{"/opt/a.yml"}}); err == nil {
		t.Fatal("bad project name accepted")
	}
	if _, err := composePrefix(ComposeSpec{Name: "ok", Directory: "/opt", Files: []string{"/opt/a.yml", "/opt/a.yml"}}); err == nil {
		t.Fatal("duplicate Compose file accepted")
	}
	if _, err := composePrefix(ComposeSpec{Name: "ok", Directory: "/opt", Files: []string{}}); err == nil {
		t.Fatal("empty Compose files accepted")
	}
	tooMany := []string{"/1", "/2", "/3", "/4", "/5", "/6", "/7", "/8", "/9"}
	if _, err := composePrefix(ComposeSpec{Name: "ok", Directory: "/opt", Files: tooMany}); err == nil {
		t.Fatal("more than 8 Compose files accepted")
	}
}

func TestDockerResourceCommandAndValidation(t *testing.T) {
	cases := []struct {
		kind, action, target string
		ok                   bool
	}{
		{"images", "pull", "nginx:1.27-alpine", true},
		{"images", "pull", "ghcr.io/org/app@sha256:" + strings.Repeat("a", 64), true},
		{"images", "pull", "nginx;id", false},
		{"images", "remove", "sha256:" + strings.Repeat("b", 64), true},
		{"networks", "create", "app_net-1", true},
		{"networks", "remove", "app_net-1", true},
		{"networks", "prune", "app_net-1", false},
		{"volumes", "create", "pgdata", true},
		{"volumes", "remove", "pgdata", true},
		{"volumes", "remove", "-rf", false},
	}
	for _, tc := range cases {
		_, err := dockerResourceCommand(tc.kind, tc.action, tc.target)
		if (err == nil) != tc.ok {
			t.Fatalf("%+v: err=%v", tc, err)
		}
	}

	if !isEnvFilePath("/opt/app/.env") || !isEnvFilePath("/opt/app/.env.production") || !isEnvFilePath("/opt/app/app.env") {
		t.Fatal("expected valid env file paths")
	}
	if isEnvFilePath("/opt/app/compose.yml") {
		t.Fatal("compose.yml should not be treated as env file")
	}
	if err := validateEnvContent("# comment\nFOO=bar\nSECRET=super_secret_value\n"); err != nil {
		t.Fatalf("valid env rejected: %v", err)
	}
	err := validateEnvContent("GOOD=1\nBADLINE_SECRET_TOKEN\n")
	if err == nil {
		t.Fatal("expected invalid env error")
	}
	if strings.Contains(err.Error(), "BADLINE_SECRET_TOKEN") {
		t.Fatalf("env error leaked secret line content: %v", err)
	}

	if err := validateRegistryAuth("ghcr.io:443", "octocat"); err != nil {
		t.Fatalf("valid registry rejected: %v", err)
	}
	if err := validateRegistryAuth("bad registry/x", "octocat"); err == nil {
		t.Fatal("bad registry accepted")
	}

	if _, _, err := validateVolumeBackupArgs("pgdata", "/backups/pg.tar.gz", "alpine:3.21"); err != nil {
		t.Fatalf("valid backup args rejected: %v", err)
	}
	if _, _, err := validateVolumeBackupArgs("pgdata", "/backups/pg.zip", "alpine:3.21"); err == nil {
		t.Fatal("non tar.gz backup accepted")
	}
	if _, _, err := validateVolumeBackupArgs("pgdata", "/backups/a,b.tar.gz", "alpine:3.21"); err == nil {
		t.Fatal("comma in bind mount path accepted")
	}
	if _, _, err := validateVolumeBackupArgs("pgdata", "/backups/pg.tar.gz", ""); err == nil {
		t.Fatal("empty helper image accepted")
	}
}
