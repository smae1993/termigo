package workspace

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

type testSSHServer struct {
	addr        string
	fingerprint string
	listener    net.Listener
	wg          sync.WaitGroup
	rootDir     string
	execHandler func(cmd string, ch ssh.Channel, stdin io.Reader) int
	mu          sync.Mutex
	conns       int
}

func startTestSSHServer(t *testing.T, password string, allowPubKey ssh.PublicKey) *testSSHServer {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{
		PasswordCallback: func(c ssh.ConnMetadata, pass []byte) (*ssh.Permissions, error) {
			if password != "" && string(pass) == password {
				return nil, nil
			}
			return nil, errors.New("bad password")
		},
		PublicKeyCallback: func(c ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if allowPubKey != nil && bytes.Equal(key.Marshal(), allowPubKey.Marshal()) {
				return nil, nil
			}
			return nil, errors.New("bad key")
		},
	}
	cfg.AddHostKey(signer)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &testSSHServer{
		addr:        ln.Addr().String(),
		fingerprint: ssh.FingerprintSHA256(signer.PublicKey()),
		listener:    ln,
		rootDir:     t.TempDir(),
	}
	srv.wg.Add(1)
	go func() {
		defer srv.wg.Done()
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			srv.mu.Lock()
			srv.conns++
			srv.mu.Unlock()
			srv.wg.Add(1)
			go func() {
				defer srv.wg.Done()
				srv.handleConn(nc, cfg)
			}()
		}
	}()
	t.Cleanup(func() {
		_ = ln.Close()
		srv.wg.Wait()
	})
	return srv
}

func (s *testSSHServer) handleConn(nc net.Conn, cfg *ssh.ServerConfig) {
	sc, chans, reqs, err := ssh.NewServerConn(nc, cfg)
	if err != nil {
		_ = nc.Close()
		return
	}
	defer sc.Close()
	go func() {
		for req := range reqs {
			if req.WantReply {
				_ = req.Reply(req.Type == "keepalive@openssh.com", nil)
			}
		}
	}()

	for newCh := range chans {
		switch newCh.ChannelType() {
		case "direct-tcpip":
			var msg struct {
				DestAddr string
				DestPort uint32
				OrigAddr string
				OrigPort uint32
			}
			if err := ssh.Unmarshal(newCh.ExtraData(), &msg); err != nil {
				_ = newCh.Reject(ssh.UnknownChannelType, "bad payload")
				continue
			}
			dest := net.JoinHostPort(msg.DestAddr, strconv.Itoa(int(msg.DestPort)))
			remote, err := net.DialTimeout("tcp", dest, 3*time.Second)
			if err != nil {
				_ = newCh.Reject(ssh.ConnectionFailed, err.Error())
				continue
			}
			ch, requests, err := newCh.Accept()
			if err != nil {
				_ = remote.Close()
				continue
			}
			go ssh.DiscardRequests(requests)
			go func() {
				defer ch.Close()
				defer remote.Close()
				done := make(chan struct{}, 2)
				go func() { _, _ = io.Copy(remote, ch); done <- struct{}{} }()
				go func() { _, _ = io.Copy(ch, remote); done <- struct{}{} }()
				<-done
			}()
		case "session":
			ch, requests, err := newCh.Accept()
			if err != nil {
				continue
			}
			go s.handleSession(ch, requests)
		default:
			_ = newCh.Reject(ssh.UnknownChannelType, "unsupported")
		}
	}
}

func sendExitStatus(ch ssh.Channel, code int) {
	var buf [4]byte
	binary.BigEndian.PutUint32(buf[:], uint32(code))
	_, _ = ch.SendRequest("exit-status", false, buf[:])
}

func (s *testSSHServer) handleSession(ch ssh.Channel, requests <-chan *ssh.Request) {
	defer ch.Close()
	for req := range requests {
		switch req.Type {
		case "pty-req":
			_ = req.Reply(true, nil)
		case "window-change":
			_ = req.Reply(true, nil)
		case "signal":
			_ = req.Reply(true, nil)
		case "shell":
			_ = req.Reply(true, nil)
			go func() {
				_, _ = io.WriteString(ch, "READY\n")
				buf := make([]byte, 4096)
				for {
					n, err := ch.Read(buf)
					if n > 0 {
						_, _ = ch.Write(buf[:n])
						if bytes.Contains(buf[:n], []byte("FLOOD")) {
							chunk := bytes.Repeat([]byte("X"), 64*1024)
							for i := 0; i < 20; i++ {
								if _, werr := ch.Write(chunk); werr != nil {
									return
								}
							}
						}
						if bytes.Contains(buf[:n], []byte("EXIT")) {
							sendExitStatus(ch, 0)
							_ = ch.Close()
							return
						}
					}
					if err != nil {
						return
					}
				}
			}()
		case "subsystem":
			if len(req.Payload) >= 4 && string(req.Payload[4:]) == "sftp" {
				_ = req.Reply(true, nil)
				srv, err := sftp.NewServer(ch)
				if err != nil {
					_ = ch.Close()
					return
				}
				go func() {
					_ = srv.Serve()
					_ = ch.Close()
				}()
				continue
			}
			_ = req.Reply(false, nil)
		case "exec":
			var msg struct{ Command string }
			_ = ssh.Unmarshal(req.Payload, &msg)
			_ = req.Reply(true, nil)
			go func(cmd string) {
				code := 0
				if s.execHandler != nil {
					code = s.execHandler(cmd, ch, ch)
				} else if strings.Contains(cmd, "__STAT__") {
					_, _ = io.WriteString(ch, "__STAT__\n1 1000 1000 644\n__LS__\n-rw-r--r--\n__ACL__\nuser::rw-\ngroup::r--\nother::r--\n__XATTR__\nOK_EMPTY\n__ATTR__\n--------------\n")
				} else if strings.Contains(cmd, "FAIL_STDOUT") {
					_, _ = io.WriteString(ch, "compose error details on stdout\n")
					code = 1
				} else {
					_, _ = io.WriteString(ch, "ok:"+cmd)
				}
				sendExitStatus(ch, code)
				_ = ch.Close()
			}(msg.Command)
		default:
			if req.WantReply {
				_ = req.Reply(false, nil)
			}
		}
	}
}

func testHostFromServer(t *testing.T, svc *Service, srv *testSSHServer, auth, keyPath string) Host {
	t.Helper()
	host, portStr, _ := net.SplitHostPort(srv.addr)
	port, _ := strconv.Atoi(portStr)
	h, err := svc.SaveHost(Host{
		Name:        "TestSSH",
		Address:     host,
		Port:        port,
		User:        "tester",
		Fingerprint: srv.fingerprint,
		Auth:        auth,
		KeyPath:     keyPath,
	})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestHostKeyMismatchAndEncryptedKeyAuth(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sshPub, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	pemBlock, err := ssh.MarshalPrivateKeyWithPassphrase(priv, "test", []byte("key-passphrase"))
	if err != nil {
		t.Fatal(err)
	}
	keyFile := filepath.Join(t.TempDir(), "id_ed25519")
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(pemBlock), 0600); err != nil {
		t.Fatal(err)
	}

	srv := startTestSSHServer(t, "pw-secret", sshPub)
	svc, err := openDBWithVault(filepath.Join(t.TempDir(), "hosts.db"), newFakeVault())
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	// Wrong fingerprint must be refused.
	host, portStr, _ := net.SplitHostPort(srv.addr)
	port, _ := strconv.Atoi(portStr)
	badHost, err := svc.SaveHost(Host{
		Name: "Mismatch", Address: host, Port: port, User: "tester", Fingerprint: testFingerprint("wrong"), Auth: "password",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.run(badHost.ID, "pw-secret", "echo hi"); err == nil || !strings.Contains(err.Error(), "mismatch") {
		t.Fatalf("expected host key mismatch error, got %v", err)
	}

	// Host saved without fingerprint must refuse sending credentials until explicitly probed & pinned.
	unverified, err := svc.SaveHost(Host{
		Name: "Unverified", Address: host, Port: port, User: "tester", Fingerprint: "", Auth: "password",
	})
	if err != nil {
		t.Fatalf("saving host without fingerprint failed: %v", err)
	}
	if _, err := svc.run(unverified.ID, "pw-secret", "echo hi"); err == nil || !strings.Contains(err.Error(), "not verified") {
		t.Fatalf("expected unverified host key refusal, got %v", err)
	}
	probed, err := svc.ProbeHostFingerprint(host, port)
	if err != nil || probed.Fingerprint != srv.fingerprint || probed.KeyType != "ssh-ed25519" {
		t.Fatalf("ProbeHostFingerprint mismatch: %+v %v", probed, err)
	}
	if _, err := svc.PinHostFingerprint(unverified.ID, "SHA256:bad"); err == nil {
		t.Fatal("expected invalid pin fingerprint rejected")
	}
	pinned, err := svc.PinHostFingerprint(unverified.ID, probed.Fingerprint)
	if err != nil || pinned.Fingerprint != srv.fingerprint {
		t.Fatalf("PinHostFingerprint failed: %+v %v", pinned, err)
	}
	if out, err := svc.run(pinned.ID, "pw-secret", "verified"); err != nil || out != "ok:verified" {
		t.Fatalf("post-pin run failed: %q %v", out, err)
	}
	if err := svc.DisconnectHost(pinned.ID, false); err != nil {
		t.Fatal(err)
	}

	// Encrypted key succeeds with correct passphrase and reuses pooled connection.
	keyHost := testHostFromServer(t, svc, srv, "key", keyFile)
	if _, err := svc.run(keyHost.ID, "wrong-pass", "echo hi"); err == nil {
		t.Fatal("expected bad passphrase error")
	}
	before := srv.conns
	out1, err := svc.run(keyHost.ID, "key-passphrase", "first")
	if err != nil || out1 != "ok:first" {
		t.Fatalf("first run: %q %v", out1, err)
	}
	out2, err := svc.run(keyHost.ID, "key-passphrase", "second")
	if err != nil || out2 != "ok:second" {
		t.Fatalf("second run: %q %v", out2, err)
	}
	if srv.conns != before+1 {
		t.Fatalf("expected pooled connection reuse (1 dial), got %d dials", srv.conns-before)
	}
	if conns := svc.Connections(); len(conns) != 1 || conns[0].PooledSSH != 1 {
		t.Fatalf("unexpected Connections(): %+v", conns)
	}

	// Stdout failure details must not be swallowed for `2>&1` commands.
	if _, err := svc.run(keyHost.ID, "key-passphrase", "FAIL_STDOUT 2>&1"); err == nil || !strings.Contains(err.Error(), "compose error details on stdout") {
		t.Fatalf("expected stdout error detail preserved, got %v", err)
	}

	// Explicit disconnect clears pool.
	if err := svc.DisconnectHost(keyHost.ID, false); err != nil {
		t.Fatal(err)
	}
	if conns := svc.Connections(); len(conns) != 0 {
		t.Fatalf("expected 0 connections after disconnect, got %+v", conns)
	}
}

func TestTerminalLifecycleLimitsAndBufferOverflow(t *testing.T) {
	srv := startTestSSHServer(t, "pw", nil)
	svc, err := openDBWithVault(filepath.Join(t.TempDir(), "hosts.db"), newFakeVault())
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	h := testHostFromServer(t, svc, srv, "password", "")

	if _, err := svc.OpenTerminal(h.ID, "pw", 1, 24); err == nil {
		t.Fatal("expected invalid size error")
	}

	tid, err := svc.OpenTerminal(h.ID, "pw", 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.ResizeTerminal(tid, 100, 30); err != nil {
		t.Fatal(err)
	}
	if err := svc.WriteTerminal(tid, "hello"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	collected := ""
	for time.Now().Before(deadline) && !strings.Contains(collected, "hello") {
		r, err := svc.ReadTerminal(tid)
		if err != nil {
			t.Fatal(err)
		}
		if len(r.Data) > 0 {
			decoded, err := base64.StdEncoding.DecodeString(r.Data)
			if err != nil {
				t.Fatal(err)
			}
			collected += string(decoded)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !strings.Contains(collected, "READY") || !strings.Contains(collected, "hello") {
		t.Fatalf("unexpected terminal output: %q", collected)
	}

	// Enforce maxTerminals before dialing.
	ids := []string{tid}
	for i := 1; i < maxTerminals; i++ {
		id, err := svc.OpenTerminal(h.ID, "pw", 80, 24)
		if err != nil {
			t.Fatalf("terminal %d failed: %v", i, err)
		}
		ids = append(ids, id)
	}
	connsBefore := srv.conns
	if _, err := svc.OpenTerminal(h.ID, "pw", 80, 24); err == nil {
		t.Fatal("expected maxTerminals error")
	}
	if srv.conns != connsBefore {
		t.Fatal("should not dial SSH once maxTerminals is reached")
	}
	for _, id := range ids[1:] {
		svc.CloseTerminal(id)
	}

	// Buffer overflow must close session promptly with clear error.
	if err := svc.WriteTerminal(tid, "FLOOD"); err != nil {
		t.Fatal(err)
	}
	var lastErr string
	closed := false
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && !closed {
		r, err := svc.ReadTerminal(tid)
		if err != nil {
			break
		}
		closed = r.Closed
		if r.Error != "" {
			lastErr = r.Error
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !closed || !strings.Contains(lastErr, "buffer") {
		t.Fatalf("expected buffer overflow close, closed=%v err=%q", closed, lastErr)
	}
}

func TestDeleteHostClosesTerminalsAndLimitedBufferRace(t *testing.T) {
	// Concurrent Write/snapshot race check on limitedBuffer.
	var lb limitedBuffer
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				_, _ = lb.Write([]byte("abcdef"))
			}
		}()
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				_, _ = lb.snapshot()
			}
		}()
	}
	wg.Wait()

	// Deleting a host closes active terminals for that host.
	srv := startTestSSHServer(t, "pw", nil)
	svc, err := openDBWithVault(filepath.Join(t.TempDir(), "hosts.db"), newFakeVault())
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	h := testHostFromServer(t, svc, srv, "password", "")
	tid, err := svc.OpenTerminal(h.ID, "pw", 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteHost(h.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ReadTerminal(tid); err == nil {
		t.Fatal("expected terminal closed after DeleteHost")
	}
}

func TestSFTPMetadataProtectionAndTransfers(t *testing.T) {
	srv := startTestSSHServer(t, "pw", nil)
	svc, err := openDBWithVault(filepath.Join(t.TempDir(), "hosts.db"), newFakeVault())
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	h := testHostFromServer(t, svc, srv, "password", "")

	// Path validation & transfer limit test.
	if _, err := remotePath("relative/path"); err == nil {
		t.Fatal("expected relative remote path rejected")
	}
	if _, err := remotePath("/bad\npath"); err == nil {
		t.Fatal("expected newline remote path rejected")
	}

	// Metadata probe parsing.
	tmpFile := filepath.Join(t.TempDir(), "sample.txt")
	if err := os.WriteFile(tmpFile, []byte("hello"), 0640); err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Stat(tmpFile)
	aclMeta := parseMetadataProbe("__STAT__\n1 1000 1000 640\n__LS__\n-rw-r-----+\n__ACL__\nuser:alice:r--\n__XATTR__\nOK_EMPTY\n__ATTR__\n--------------\n", fi)
	if aclMeta.Editable || !aclMeta.HasACL {
		t.Fatalf("expected ACL file blocked: %+v", aclMeta)
	}
	xattrMeta := parseMetadataProbe("__STAT__\n1 1000 1000 640\n__LS__\n-rw-r-----.\n__ACL__\nuser::rw-\n__XATTR__\nsecurity.selinux\n__ATTR__\n--------------\n", fi)
	if xattrMeta.Editable || !xattrMeta.HasXattr {
		t.Fatalf("expected xattr file blocked: %+v", xattrMeta)
	}
	linkMeta := parseMetadataProbe("__STAT__\n2 1000 1000 640\n__LS__\n-rw-r-----\n__ACL__\nuser::rw-\n__XATTR__\nOK_EMPTY\n__ATTR__\n--------------\n", fi)
	if linkMeta.Editable || linkMeta.HardLinks != 2 {
		t.Fatalf("expected hardlinked file blocked: %+v", linkMeta)
	}
	immMeta := parseMetadataProbe("__STAT__\n1 1000 1000 640\n__LS__\n-rw-r-----\n__ACL__\nuser::rw-\n__XATTR__\nOK_EMPTY\n__ATTR__\n----i---------\n", fi)
	if immMeta.Editable || !immMeta.Immutable {
		t.Fatalf("expected immutable file blocked: %+v", immMeta)
	}

	// Real SFTP upload/read/save/revision-conflict/rename/download.
	remoteDir := t.TempDir()
	localSrc := filepath.Join(t.TempDir(), "src.txt")
	if err := os.WriteFile(localSrc, []byte("alpha\nbeta\n"), 0644); err != nil {
		t.Fatal(err)
	}
	remoteFile := filepath.Join(remoteDir, "dest.txt")

	n, err := svc.UploadFile(h.ID, "pw", localSrc, remoteFile)
	if err != nil || n != int64(len("alpha\nbeta\n")) {
		t.Fatalf("upload: %d %v", n, err)
	}
	// Never overwrite destination.
	if _, err := svc.UploadFile(h.ID, "pw", localSrc, remoteFile); err == nil {
		t.Fatal("expected overwrite refusal on upload")
	}

	doc, err := svc.ReadRemoteFile(h.ID, "pw", remoteFile)
	if err != nil || doc.Text != "alpha\nbeta\n" || !doc.Metadata.Editable {
		t.Fatalf("read: %+v %v", doc, err)
	}
	// Wrong revision rejected.
	if _, err := svc.SaveRemoteFile(h.ID, "pw", remoteFile, "deadbeef", "changed"); err == nil {
		t.Fatal("expected revision mismatch refusal")
	}
	newRev, err := svc.SaveRemoteFile(h.ID, "pw", remoteFile, doc.Revision, "alpha\ngamma\n")
	if err != nil || newRev == doc.Revision {
		t.Fatalf("save: %q %v", newRev, err)
	}
	// Non-destructive rename.
	renamed := filepath.Join(remoteDir, "renamed.txt")
	if err := svc.RenameRemoteFile(h.ID, "pw", remoteFile, renamed); err != nil {
		t.Fatalf("rename: %v", err)
	}
	// Download refuses existing local destination.
	localDst := filepath.Join(t.TempDir(), "out.txt")
	if _, err := svc.DownloadFile(h.ID, "pw", renamed, localDst); err != nil {
		t.Fatalf("download: %v", err)
	}
	if _, err := svc.DownloadFile(h.ID, "pw", renamed, localDst); err == nil {
		t.Fatal("expected overwrite refusal on download")
	}
	data, _ := os.ReadFile(localDst)
	if string(data) != "alpha\ngamma\n" {
		t.Fatalf("unexpected downloaded content: %q", string(data))
	}
	dlInfo, _ := os.Stat(localDst)
	if dlInfo.Mode().Perm() != 0600 {
		t.Fatalf("expected 0600 downloaded file, got %o", dlInfo.Mode().Perm())
	}

	// Queued transfer succeeds and records progress.
	queuedDst := filepath.Join(t.TempDir(), "queued.txt")
	tr, err := svc.StartDownload(h.ID, "pw", renamed, queuedDst)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		items := svc.Transfers()
		if len(items) > 0 && items[0].ID == tr.ID && items[0].Status == "completed" {
			if items[0].Bytes != int64(len("alpha\ngamma\n")) {
				t.Fatalf("unexpected transfer bytes: %+v", items[0])
			}
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if items := svc.Transfers(); len(items) == 0 || items[0].Status != "completed" {
		t.Fatalf("queued transfer did not complete: %+v", items)
	}
}

func TestForwardingLoopbackAndCleanup(t *testing.T) {
	// Start a local echo TCP server simulating a remote service behind SSH.
	echoLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer echoLn.Close()
	go func() {
		for {
			c, err := echoLn.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				_, _ = io.Copy(c, c)
			}()
		}
	}()
	echoHost, echoPortStr, _ := net.SplitHostPort(echoLn.Addr().String())
	echoPort, _ := strconv.Atoi(echoPortStr)

	srv := startTestSSHServer(t, "pw", nil)
	svc, err := openDBWithVault(filepath.Join(t.TempDir(), "hosts.db"), newFakeVault())
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	h := testHostFromServer(t, svc, srv, "password", "")

	if _, err := svc.StartTunnel(h.ID, "pw", 0, "[::1]", echoPort); err == nil {
		t.Fatal("expected bracketed destination rejected")
	}
	ti, err := svc.StartTunnel(h.ID, "pw", 0, echoHost, echoPort)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(ti.Local, "127.0.0.1:") {
		t.Fatalf("tunnel must bind to 127.0.0.1 only, got %s", ti.Local)
	}
	conn, err := net.DialTimeout("tcp", ti.Local, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	reply := make([]byte, 4)
	if _, err := io.ReadFull(conn, reply); err != nil || string(reply) != "ping" {
		t.Fatalf("echo mismatch: %q %v", string(reply), err)
	}

	// Stopping tunnel closes listener and active connection.
	svc.StopTunnel(ti.ID)
	if got := svc.Tunnels(); len(got) != 0 {
		t.Fatalf("expected 0 tunnels after stop, got %+v", got)
	}
	if _, err := net.DialTimeout("tcp", ti.Local, 300*time.Millisecond); err == nil {
		t.Fatal("expected closed tunnel listener")
	}

	// Deleting host stops host tunnels too.
	ti2, err := svc.StartTunnel(h.ID, "pw", 0, echoHost, echoPort)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteHost(h.ID); err != nil {
		t.Fatal(err)
	}
	if got := svc.Tunnels(); len(got) != 0 {
		t.Fatalf("expected tunnel %s stopped on host delete, got %+v", ti2.ID, got)
	}
}

func TestOperationsDuplicateGuardAndLogStreamRing(t *testing.T) {
	tracker := newOperationTracker()
	id, ctx, finish, err := tracker.begin(context.Background(), "h1", "compose", "app", "deploy", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := tracker.begin(context.Background(), "h1", "compose", "app", "recreate", true); err == nil {
		t.Fatal("expected duplicate mutating compose op rejected")
	}
	if err := tracker.cancel(id); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("expected cancelled context")
	}
	finish(ctx.Err(), "")
	list := tracker.list()
	if len(list) != 1 || list[0].Status != "cancelled" {
		t.Fatalf("unexpected operation status: %+v", list)
	}

	ls := &logStream{}
	for i := 1; i <= maxLogStreamLines+5; i++ {
		ls.appendLine("line-" + strconv.Itoa(i))
	}
	chunk := ls.readAfter(0)
	if chunk.Dropped != 5 || len(chunk.Lines) != maxLogStreamLines || chunk.Lines[0] != "line-6" {
		t.Fatalf("unexpected ring buffer chunk: dropped=%d len=%d first=%q", chunk.Dropped, len(chunk.Lines), chunk.Lines[0])
	}
	next := ls.readAfter(chunk.NextSeq)
	if len(next.Lines) != 0 || next.Dropped != 0 {
		t.Fatalf("expected empty incremental read, got %+v", next)
	}
}
