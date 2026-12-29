//go:build integration

package workspace

import (
	"encoding/base64"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Run against a disposable isolated SSH + Docker/Compose Linux host only:
//
//	TERMIGO_IT_HOST=127.0.0.1 TERMIGO_IT_PORT=<port> TERMIGO_IT_USER=ops \
//	TERMIGO_IT_PASS=<pass> TERMIGO_IT_FP=SHA256:... TERMIGO_IT_KEY=/path/id_ed25519 \
//	TERMIGO_IT_KEY_PASS=<keypass> TERMIGO_IT_IMAGE=alpine:3.21 \
//	go test -tags integration -v -timeout 5m ./internal/workspace -run TestDisposableHostIntegration
func TestDisposableHostIntegration(t *testing.T) {
	hostAddr := os.Getenv("TERMIGO_IT_HOST")
	portStr := os.Getenv("TERMIGO_IT_PORT")
	user := os.Getenv("TERMIGO_IT_USER")
	pass := os.Getenv("TERMIGO_IT_PASS")
	fp := os.Getenv("TERMIGO_IT_FP")
	keyPath := os.Getenv("TERMIGO_IT_KEY")
	keyPass := os.Getenv("TERMIGO_IT_KEY_PASS")
	baseImage := os.Getenv("TERMIGO_IT_IMAGE")
	if baseImage == "" {
		baseImage = "alpine:3.21"
	}
	if hostAddr == "" || portStr == "" || user == "" || pass == "" || fp == "" {
		t.Skip("TERMIGO_IT_* environment variables not set")
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatal(err)
	}

	svc, err := openDB(filepath.Join(t.TempDir(), "hosts.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	// 1. Host key mismatch refusal.
	badHost, err := svc.SaveHost(Host{
		Name: "MismatchIT", Address: hostAddr, Port: port, User: user, Fingerprint: testFingerprint("wrong-it"), Auth: "password",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.HostOverview(badHost.ID, pass); err == nil || !strings.Contains(err.Error(), "mismatch") {
		t.Fatalf("expected host key mismatch refusal, got %v", err)
	}
	if err := svc.DeleteHost(badHost.ID); err != nil {
		t.Fatal(err)
	}

	// 2. Password host + real OS keyring save/load/has/delete.
	pwHost, err := svc.SaveHost(Host{
		Name: "DisposablePW", Address: hostAddr, Port: port, User: user, Fingerprint: fp, Auth: "password",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = svc.DeleteHost(pwHost.ID) }()

	if os.Getenv("TERMIGO_IT_VAULT") == "1" {
		if err := svc.StoreCredential(pwHost.ID, pass); err != nil {
			t.Fatalf("real OS vault StoreCredential failed: %v", err)
		}
		defer func() { _ = svc.ForgetCredential(pwHost.ID) }()
		has, err := svc.HasCredential(pwHost.ID)
		if err != nil || !has {
			t.Fatalf("real OS vault HasCredential: has=%v err=%v", has, err)
		}
		loaded, err := svc.LoadCredential(pwHost.ID)
		if err != nil || loaded != pass {
			t.Fatalf("real OS vault LoadCredential mismatch: err=%v", err)
		}
		if err := svc.ForgetCredential(pwHost.ID); err != nil {
			t.Fatalf("real OS vault ForgetCredential failed: %v", err)
		}
		has, err = svc.HasCredential(pwHost.ID)
		if err != nil || has {
			t.Fatalf("real OS vault credential still present after delete: has=%v err=%v", has, err)
		}
		t.Log("PASS: real OS keyring save/load/has/forget")
	}

	// 3. Encrypted SSH key auth.
	activeHost := pwHost
	activeSecret := pass
	if keyPath != "" {
		keyHost, err := svc.SaveHost(Host{
			Name: "DisposableKey", Address: hostAddr, Port: port, User: user, Fingerprint: fp, Auth: "key", KeyPath: keyPath,
		})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = svc.DeleteHost(keyHost.ID) }()
		if _, err := svc.HostOverview(keyHost.ID, keyPass); err != nil {
			t.Fatalf("encrypted key HostOverview failed: %v", err)
		}
		activeHost = keyHost
		activeSecret = keyPass
		t.Log("PASS: encrypted SSH key auth")
	}

	// 4. HostOverview.
	overview, err := svc.HostOverview(pwHost.ID, pass)
	if err != nil || !strings.Contains(overview, "HOST") || !strings.Contains(overview, "DOCKER") {
		t.Fatalf("HostOverview failed: %v\n%s", err, overview)
	}
	t.Log("PASS: HostOverview")

	// 5. Concurrent terminals + resize + output.
	t1, err := svc.OpenTerminal(activeHost.ID, activeSecret, 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.CloseTerminal(t1)
	t2, err := svc.OpenTerminal(pwHost.ID, pass, 100, 30)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.CloseTerminal(t2)
	if err := svc.ResizeTerminal(t1, 120, 40); err != nil {
		t.Fatal(err)
	}
	if err := svc.WriteTerminal(t1, "echo TERMIGO_T1_OK && stty size\n"); err != nil {
		t.Fatal(err)
	}
	if err := svc.WriteTerminal(t2, "echo TERMIGO_T2_OK\n"); err != nil {
		t.Fatal(err)
	}
	waitTerminalContains(t, svc, t1, "40 120")
	waitTerminalContains(t, svc, t2, "TERMIGO_T2_OK")
	t.Log("PASS: concurrent terminals and resize")

	// 6. SFTP create/read/edit/upload/download/rename + hard link metadata refusal.
	workDir := "/opt/termigo-test/run-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	if err := svc.MakeRemoteDirectory(activeHost.ID, activeSecret, workDir); err != nil {
		t.Fatal(err)
	}
	envPath := workDir + "/.env"
	if _, err := svc.CreateEnvFile(activeHost.ID, activeSecret, envPath, "SECRET_TEST_TOKEN=DO_NOT_LEAK\n"); err != nil {
		t.Fatal(err)
	}
	doc, err := svc.ReadRemoteFile(activeHost.ID, activeSecret, envPath)
	if err != nil || !doc.Metadata.Editable {
		t.Fatalf("ReadRemoteFile env: %+v %v", doc.Metadata, err)
	}
	if _, err := svc.SaveRemoteFile(activeHost.ID, activeSecret, envPath, doc.Revision, "SECRET_TEST_TOKEN=DO_NOT_LEAK\nEXTRA=1\n"); err != nil {
		t.Fatalf("SaveRemoteFile env: %v", err)
	}

	// Hard link must block editing.
	hlSrc := workDir + "/hl-a.txt"
	hlDst := workDir + "/hl-b.txt"
	if _, err := svc.run(activeHost.ID, activeSecret, "printf 'linked' > "+quote(hlSrc)+" && ln "+quote(hlSrc)+" "+quote(hlDst)); err != nil {
		t.Fatal(err)
	}
	hlDoc, err := svc.ReadRemoteFile(activeHost.ID, activeSecret, hlSrc)
	if err != nil {
		t.Fatal(err)
	}
	if hlDoc.Metadata.Editable || hlDoc.Metadata.HardLinks < 2 {
		t.Fatalf("expected hard link edit blocked, got %+v", hlDoc.Metadata)
	}
	if _, err := svc.SaveRemoteFile(activeHost.ID, activeSecret, hlSrc, hlDoc.Revision, "overwrite"); err == nil {
		t.Fatal("expected SaveRemoteFile to refuse hardlinked file")
	}

	localUp := filepath.Join(t.TempDir(), "upload.txt")
	if err := os.WriteFile(localUp, []byte("hello-sftp\n"), 0644); err != nil {
		t.Fatal(err)
	}
	remoteUp := workDir + "/upload.txt"
	if _, err := svc.UploadFile(activeHost.ID, activeSecret, localUp, remoteUp); err != nil {
		t.Fatal(err)
	}
	remoteRenamed := workDir + "/upload-renamed.txt"
	if err := svc.RenameRemoteFile(activeHost.ID, activeSecret, remoteUp, remoteRenamed); err != nil {
		t.Fatal(err)
	}
	localDown := filepath.Join(t.TempDir(), "download.txt")
	if _, err := svc.DownloadFile(activeHost.ID, activeSecret, remoteRenamed, localDown); err != nil {
		t.Fatal(err)
	}
	gotBytes, err := os.ReadFile(localDown)
	if err != nil || string(gotBytes) != "hello-sftp\n" {
		t.Fatalf("downloaded bytes mismatch: %q %v", string(gotBytes), err)
	}
	t.Log("PASS: SFTP create/read/edit/upload/rename/download and hardlink edit protection")

	// 7. Docker image pull, network create/remove, volume create/backup/restore/remove.
	if _, err := svc.DockerResourceAction(activeHost.ID, activeSecret, "images", "pull", baseImage); err != nil {
		t.Fatalf("pull image %s failed: %v", baseImage, err)
	}
	netName := "termigo_it_net"
	if _, err := svc.DockerResourceAction(activeHost.ID, activeSecret, "networks", "create", netName); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = svc.DockerResourceAction(activeHost.ID, activeSecret, "networks", "remove", netName) }()

	volName := "termigo_it_vol"
	if _, err := svc.DockerResourceAction(activeHost.ID, activeSecret, "volumes", "create", volName); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = svc.DockerResourceAction(activeHost.ID, activeSecret, "volumes", "remove", volName) }()

	if _, err := svc.run(activeHost.ID, activeSecret, "docker run --rm --mount type=volume,source="+volName+",target=/v "+quote(baseImage)+" sh -c 'echo backup-ok > /v/data.txt'"); err != nil {
		t.Fatal(err)
	}
	archivePath := workDir + "/vol-backup.tar.gz"
	if _, err := svc.BackupVolume(activeHost.ID, activeSecret, volName, archivePath, baseImage); err != nil {
		t.Fatalf("BackupVolume failed: %v", err)
	}
	if _, err := svc.RestoreVolume(activeHost.ID, activeSecret, volName, "wrong-name", archivePath, baseImage); err == nil {
		t.Fatal("RestoreVolume accepted mismatched confirmation")
	}
	if _, err := svc.run(activeHost.ID, activeSecret, "docker run --rm --mount type=volume,source="+volName+",target=/v "+quote(baseImage)+" rm /v/data.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RestoreVolume(activeHost.ID, activeSecret, volName, volName, archivePath, baseImage); err != nil {
		t.Fatalf("RestoreVolume failed: %v", err)
	}
	restored, err := svc.run(activeHost.ID, activeSecret, "docker run --rm --mount type=volume,source="+volName+",target=/v "+quote(baseImage)+" cat /v/data.txt")
	if err != nil || strings.TrimSpace(restored) != "backup-ok" {
		t.Fatalf("restored content mismatch: %q %v", restored, err)
	}
	t.Log("PASS: Docker image/network/volume lifecycle + backup/restore")

	// 8. Compose workspace: CreateComposeFile, validate, services, deploy, recreate, logs, stats, inspect, exec, tunnel, stop/start/restart.
	composePath := workDir + "/compose.yml"
	composeYAML := "services:\n" +
		"  web:\n" +
		"    image: " + baseImage + "\n" +
		"    command: [\"sh\", \"-c\", \"echo BOOT_OK && exec sleep 300\"]\n" +
		"    env_file: [\".env\"]\n" +
		"    restart: unless-stopped\n"
	if _, err := svc.CreateComposeFile(activeHost.ID, activeSecret, composePath, composeYAML); err != nil {
		t.Fatal(err)
	}
	spec := ComposeSpec{Name: "termigoit", Directory: workDir, Files: []string{composePath}}
	if _, err := svc.ComposeOperation(activeHost.ID, activeSecret, spec, "validate"); err != nil {
		t.Fatalf("compose validate failed: %v", err)
	}
	services, err := svc.ComposeOperation(activeHost.ID, activeSecret, spec, "services")
	if err != nil || !strings.Contains(services, "web") {
		t.Fatalf("compose services failed: %q %v", services, err)
	}
	if _, err := svc.ComposeOperation(activeHost.ID, activeSecret, spec, "deploy"); err != nil {
		t.Fatalf("compose deploy failed: %v", err)
	}
	defer func() {
		_, _ = svc.run(activeHost.ID, activeSecret, "cd "+quote(workDir)+" && docker compose --project-name termigoit down -v")
	}()

	discovered, err := svc.DiscoveredComposeSpec(activeHost.ID, activeSecret, "termigoit")
	if err != nil || discovered.Directory != workDir {
		t.Fatalf("DiscoveredComposeSpec mismatch: %+v %v", discovered, err)
	}
	containers, err := svc.ProjectContainers(activeHost.ID, activeSecret, "termigoit")
	if err != nil || len(containers) != 1 {
		t.Fatalf("ProjectContainers: %+v %v", containers, err)
	}
	cid := containers[0].ID

	// ContainerDetails must NOT expose SECRET_TEST_TOKEN.
	details, err := svc.ContainerDetails(activeHost.ID, activeSecret, cid)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(details, "DO_NOT_LEAK") || strings.Contains(details, "SECRET_TEST_TOKEN") {
		t.Fatalf("ContainerDetails leaked environment variable: %s", details)
	}

	// Logs snapshot + lossless live stream.
	snap, err := svc.ContainerLogs(activeHost.ID, activeSecret, cid)
	if err != nil || !strings.Contains(snap, "BOOT_OK") {
		t.Fatalf("ContainerLogs: %q %v", snap, err)
	}
	lsID, err := svc.OpenLogStream(activeHost.ID, activeSecret, cid, 50)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.CloseLogStream(lsID)
	deadline := time.Now().Add(5 * time.Second)
	foundStream := false
	for time.Now().Before(deadline) && !foundStream {
		ch, err := svc.ReadLogStream(lsID, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range ch.Lines {
			if strings.Contains(line, "BOOT_OK") {
				foundStream = true
			}
		}
		time.Sleep(150 * time.Millisecond)
	}
	if !foundStream {
		t.Fatal("live log stream did not yield BOOT_OK")
	}

	// Container exec terminal.
	execID, err := svc.OpenContainerTerminal(activeHost.ID, activeSecret, cid, "sh", 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.WriteTerminal(execID, "echo EXEC_OK\n"); err != nil {
		t.Fatal(err)
	}
	waitTerminalContains(t, svc, execID, "EXEC_OK")
	svc.CloseTerminal(execID)

	// Container stats / resources.
	for _, kind := range []string{"images", "networks", "volumes", "stats"} {
		tbl, err := svc.DockerResources(activeHost.ID, activeSecret, kind)
		if err != nil || len(tbl.Rows) == 0 {
			t.Fatalf("resource %s failed: %+v %v", kind, tbl, err)
		}
	}

	// Container pause/unpause/restart.
	if err := svc.ContainerAction(activeHost.ID, activeSecret, cid, "pause"); err != nil {
		t.Fatal(err)
	}
	if err := svc.ContainerAction(activeHost.ID, activeSecret, cid, "unpause"); err != nil {
		t.Fatal(err)
	}
	if err := svc.ProjectAction(activeHost.ID, activeSecret, "termigoit", "restart"); err != nil {
		t.Fatal(err)
	}

	// SSH tunnel to a temporary listener inside the container host.
	tunInfo, err := svc.StartTunnel(activeHost.ID, activeSecret, 0, "127.0.0.1", 22)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(tunInfo.Local, "127.0.0.1:") {
		t.Fatalf("tunnel not loopback-only: %s", tunInfo.Local)
	}
	tc, err := net.DialTimeout("tcp", tunInfo.Local, 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	banner := make([]byte, 4)
	_, err = io.ReadFull(tc, banner)
	_ = tc.Close()
	if err != nil || string(banner) != "SSH-" {
		t.Fatalf("tunnel failed to reach remote sshd: %q %v", string(banner), err)
	}
	svc.StopTunnel(tunInfo.ID)

	// Compose recreate.
	if _, err := svc.ComposeOperation(activeHost.ID, activeSecret, spec, "recreate"); err != nil {
		t.Fatalf("compose recreate failed: %v", err)
	}
	t.Log("PASS: full Docker, Compose, live log stream, exec, stats, and SSH tunnel integration checks")
}

func waitTerminalContains(t *testing.T, svc *Service, tid, substr string) {
	t.Helper()
	deadline := time.Now().Add(6 * time.Second)
	buf := ""
	for time.Now().Before(deadline) {
		r, err := svc.ReadTerminal(tid)
		if err != nil {
			t.Fatalf("ReadTerminal error: %v", err)
		}
		if r.Data != "" {
			b, err := base64.StdEncoding.DecodeString(r.Data)
			if err != nil {
				t.Fatal(err)
			}
			buf += string(b)
			if strings.Contains(buf, substr) {
				return
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("terminal did not contain %q; got %q", substr, buf)
}
