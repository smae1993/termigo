package workspace

import (
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"
)

func testFingerprint(label string) string {
	sum := sha256.Sum256([]byte(label))
	return "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:])
}

type fakeVault struct {
	data    map[string]string
	getErr  error
	setErr  error
	delErr  error
	deleted []string
}

func newFakeVault() *fakeVault {
	return &fakeVault{data: map[string]string{}}
}

func (f *fakeVault) Get(service, user string) (string, error) {
	if f.getErr != nil {
		return "", f.getErr
	}
	v, ok := f.data[service+"\x00"+user]
	if !ok {
		return "", keyring.ErrNotFound
	}
	return v, nil
}

func (f *fakeVault) Set(service, user, password string) error {
	if f.setErr != nil {
		return f.setErr
	}
	f.data[service+"\x00"+user] = password
	return nil
}

func (f *fakeVault) Delete(service, user string) error {
	if f.delErr != nil {
		return f.delErr
	}
	k := service + "\x00" + user
	if _, ok := f.data[k]; !ok {
		return keyring.ErrNotFound
	}
	f.deleted = append(f.deleted, user)
	delete(f.data, k)
	return nil
}

func TestHostSchemaMigrationAndPermissions(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "hosts.db")

	// Seed a legacy 6-column table without auth or key_path.
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE hosts(id TEXT PRIMARY KEY, name TEXT NOT NULL, address TEXT NOT NULL, port INTEGER NOT NULL, username TEXT NOT NULL, fingerprint TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	legacyID := strings.Repeat("a", 32)
	fp := testFingerprint("legacy")
	if _, err := db.Exec(`INSERT INTO hosts(id,name,address,port,username,fingerprint) VALUES(?,?,?,?,?,?)`, legacyID, "Legacy", "10.0.0.1", 22, "ops", fp); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	svc, err := openDBWithVault(dbPath, newFakeVault())
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	info, err := os.Stat(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("expected 0600 db permissions, got %o", info.Mode().Perm())
	}

	hosts, err := svc.Hosts()
	if err != nil || len(hosts) != 1 {
		t.Fatalf("hosts: %+v %v", hosts, err)
	}
	if hosts[0].Auth != "password" || hosts[0].KeyPath != "" || hosts[0].Fingerprint != fp {
		t.Fatalf("unexpected migrated host: %+v", hosts[0])
	}

	// Migration must be idempotent on reopen.
	if err := migrateHosts(svc.db); err != nil {
		t.Fatalf("idempotent migrate failed: %v", err)
	}
}

func TestValidateHost(t *testing.T) {
	fp := testFingerprint("valid")
	valid := Host{Name: "Box", Address: "127.0.0.1", Port: 22, User: "root", Fingerprint: fp, Auth: "password"}
	if err := validateHost(valid); err != nil {
		t.Fatalf("valid IPv4 rejected: %v", err)
	}
	ipv6 := valid
	ipv6.Address = "::1"
	if err := validateHost(ipv6); err != nil {
		t.Fatalf("valid IPv6 rejected: %v", err)
	}
	unverified := valid
	unverified.Fingerprint = ""
	if err := validateHost(unverified); err != nil {
		t.Fatalf("optional empty fingerprint should be allowed on host creation: %v", err)
	}
	for _, bad := range []Host{
		{Name: "x", Address: "[::1]", Port: 22, User: "root", Fingerprint: fp, Auth: "password"},
		{Name: "x", Address: "host name", Port: 22, User: "root", Fingerprint: fp, Auth: "password"},
		{Name: "x", Address: "user@host", Port: 22, User: "root", Fingerprint: fp, Auth: "password"},
		{Name: "x", Address: "127.0.0.1", Port: 0, User: "root", Fingerprint: fp, Auth: "password"},
		{Name: "x", Address: "127.0.0.1", Port: 22, User: "root\n", Fingerprint: fp, Auth: "password"},
		{Name: "x", Address: "127.0.0.1", Port: 22, User: "root", Fingerprint: "SHA256:bad", Auth: "password"},
		{Name: "x", Address: "127.0.0.1", Port: 22, User: "root", Fingerprint: fp, Auth: "key", KeyPath: "relative/id_ed25519"},
		{Name: "x", Address: "127.0.0.1", Port: 22, User: "root", Fingerprint: fp, Auth: "agent"},
	} {
		if err := validateHost(bad); err == nil {
			t.Fatalf("expected invalid host error for %+v", bad)
		}
	}
}

func TestVaultUnavailableAndCredentialBinding(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "hosts.db")
	unavailErr := errors.New("The name org.freedesktop.secrets was not provided by any .service files")
	vault := &fakeVault{setErr: unavailErr, getErr: unavailErr, delErr: unavailErr}
	svc, err := openDBWithVault(dbPath, vault)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	h, err := svc.SaveHost(Host{Name: "Lab", Address: "127.0.0.1", Port: 2222, User: "lab", Fingerprint: testFingerprint("lab"), Auth: "password"})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.StoreCredential(h.ID, "super-secret-value"); !errors.Is(err, ErrVaultUnavailable) {
		t.Fatalf("expected ErrVaultUnavailable on store, got %v", err)
	}
	if _, err := svc.LoadCredential(h.ID); !errors.Is(err, ErrVaultUnavailable) {
		t.Fatalf("expected ErrVaultUnavailable on load, got %v", err)
	}
	if _, err := svc.HasCredential(h.ID); !errors.Is(err, ErrVaultUnavailable) {
		t.Fatalf("expected ErrVaultUnavailable on has, got %v", err)
	}

	// Ensure no plaintext credential was persisted into SQLite.
	rawDB, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawDB), "super-secret-value") {
		t.Fatal("plaintext credential found in SQLite database")
	}

	// Deleting host when vault backend is absent must still succeed cleanly.
	if err := svc.DeleteHost(h.ID); err != nil {
		t.Fatalf("DeleteHost should succeed when keyring service is absent: %v", err)
	}
	if hosts, _ := svc.Hosts(); len(hosts) != 0 {
		t.Fatalf("expected host deleted, got %+v", hosts)
	}
}

func TestVaultLifecycleAndIdentityChangeClearsSecret(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "hosts.db")
	vault := newFakeVault()
	svc, err := openDBWithVault(dbPath, vault)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	h, err := svc.SaveHost(Host{Name: "Lab", Address: "127.0.0.1", Port: 22, User: "ops", Fingerprint: testFingerprint("fp1"), Auth: "password"})
	if err != nil {
		t.Fatal(err)
	}
	if has, err := svc.HasCredential(h.ID); err != nil || has {
		t.Fatalf("expected no credential, got has=%v err=%v", has, err)
	}
	if err := svc.StoreCredential(h.ID, "secret-1"); err != nil {
		t.Fatal(err)
	}
	if has, err := svc.HasCredential(h.ID); err != nil || !has {
		t.Fatalf("expected saved credential, got has=%v err=%v", has, err)
	}
	got, err := svc.LoadCredential(h.ID)
	if err != nil || got != "secret-1" {
		t.Fatalf("load mismatch: %q %v", got, err)
	}

	// Changing host fingerprint changes identity and must evict stored credential.
	updated := h
	updated.Fingerprint = testFingerprint("fp2")
	if _, err := svc.SaveHost(updated); err != nil {
		t.Fatal(err)
	}
	if len(vault.deleted) != 1 {
		t.Fatalf("expected old credential deleted, deleted=%v", vault.deleted)
	}
	if has, err := svc.HasCredential(updated.ID); err != nil || has {
		t.Fatalf("old credential survived identity change: has=%v err=%v", has, err)
	}

	// Unexpected non-unavailable vault Delete error must block DeleteHost so secret isn't silently orphaned.
	if err := svc.StoreCredential(updated.ID, "secret-2"); err != nil {
		t.Fatal(err)
	}
	vault.delErr = errors.New("keyring locked by user")
	if err := svc.DeleteHost(updated.ID); err == nil {
		t.Fatal("expected DeleteHost to fail when vault is locked")
	}
	vault.delErr = nil
	if err := svc.DeleteHost(updated.ID); err != nil {
		t.Fatalf("DeleteHost failed: %v", err)
	}
	if len(vault.data) != 0 {
		t.Fatalf("expected vault emptied, got %v", vault.data)
	}
}
