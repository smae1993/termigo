package workspace

import (
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	_ "modernc.org/sqlite"
)

type Host struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Address     string `json:"address"`
	Port        int    `json:"port"`
	User        string `json:"user"`
	Fingerprint string `json:"fingerprint"`
	Auth        string `json:"auth"`
	KeyPath     string `json:"keyPath"`
}

type DialogHooks struct {
	PickOpenFile func(title string) (string, error)
	PickSaveFile func(title, defaultName string) (string, error)
}

type ConnectionInfo struct {
	HostID     string `json:"hostId"`
	PooledSSH  int    `json:"pooledSsh"`
	Terminals  int    `json:"terminals"`
	Tunnels    int    `json:"tunnels"`
	LogStreams int    `json:"logStreams"`
}

type Service struct {
	db      *sql.DB
	vault   credentialStore
	dialogs DialogHooks

	pool *sshPool
	ops  *operationTracker

	terminalsMu       sync.Mutex
	terminals         map[string]*terminal
	reservedTerminals int
	closing           bool

	tunnelsMu       sync.Mutex
	tunnels         map[string]*tunnel
	reservedTunnels int
	tunnelsClosing  bool

	transfersMu      sync.Mutex
	transfers        map[string]*transferEntry
	transfersOrder   []string
	transfersClosing bool
	transferSem      chan struct{}

	logStreamsMu      sync.Mutex
	logStreams        map[string]*logStream
	logStreamsClosing bool
}

func Open() (*Service, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	dir = filepath.Join(dir, "termigo")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	return openDB(filepath.Join(dir, "hosts.db"))
}

func openDB(path string) (*Service, error) {
	return openDBWithVault(path, osKeyringStore{})
}

func openDBWithVault(path string, vault credentialStore) (*Service, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	// Ensure database file is created owner-readable/writable only (0600).
	if f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600); err == nil {
		_ = f.Close()
	}
	_ = os.Chmod(path, 0600)

	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err = db.Exec("PRAGMA busy_timeout = 5000"); err != nil {
		db.Close()
		return nil, err
	}
	if _, err = db.Exec("CREATE TABLE IF NOT EXISTS hosts(id TEXT PRIMARY KEY, name TEXT NOT NULL, address TEXT NOT NULL, port INTEGER NOT NULL, username TEXT NOT NULL, fingerprint TEXT NOT NULL)"); err != nil {
		db.Close()
		return nil, err
	}
	if err := migrateHosts(db); err != nil {
		db.Close()
		return nil, err
	}
	if vault == nil {
		vault = osKeyringStore{}
	}
	return &Service{
		db:          db,
		vault:       vault,
		pool:        newSSHPool(),
		ops:         newOperationTracker(),
		terminals:   make(map[string]*terminal),
		tunnels:     make(map[string]*tunnel),
		transfers:   make(map[string]*transferEntry),
		transferSem: make(chan struct{}, maxConcurrentTransfers),
		logStreams:  make(map[string]*logStream),
	}, nil
}

func (s *Service) SetDialogHooks(hooks DialogHooks) {
	s.dialogs = hooks
}

func (s *Service) Close() error {
	s.ops.closeAll()
	s.closeTransfers()
	s.closeLogStreams()
	s.closeTunnels()
	s.terminalsMu.Lock()
	s.closing = true
	list := make([]*terminal, 0, len(s.terminals))
	for id, t := range s.terminals {
		list = append(list, t)
		delete(s.terminals, id)
	}
	s.terminalsMu.Unlock()
	for _, t := range list {
		t.close()
	}
	s.pool.closeAll()
	return s.db.Close()
}

func (s *Service) disconnectHost(hostID string, stopTunnels bool) {
	s.ops.cancelHost(hostID)
	s.stopHostTransfers(hostID)
	s.stopHostLogStreams(hostID)
	s.stopHostTerminals(hostID)
	if stopTunnels {
		s.stopHostTunnels(hostID)
	}
	s.pool.evictHost(hostID)
}

func (s *Service) DisconnectHost(id string, stopTunnels bool) error {
	if _, err := s.host(id); err != nil {
		return err
	}
	s.disconnectHost(id, stopTunnels)
	return nil
}

func (s *Service) Connections() []ConnectionInfo {
	counts := map[string]*ConnectionInfo{}
	ensure := func(hostID string) *ConnectionInfo {
		if counts[hostID] == nil {
			counts[hostID] = &ConnectionInfo{HostID: hostID}
		}
		return counts[hostID]
	}
	for hostID, n := range s.pool.countsByHost() {
		ensure(hostID).PooledSSH = n
	}
	s.terminalsMu.Lock()
	for _, t := range s.terminals {
		ensure(t.hostID).Terminals++
	}
	s.terminalsMu.Unlock()
	s.tunnelsMu.Lock()
	for _, t := range s.tunnels {
		ensure(t.info.HostID).Tunnels++
	}
	s.tunnelsMu.Unlock()
	s.logStreamsMu.Lock()
	for _, ls := range s.logStreams {
		ensure(ls.hostID).LogStreams++
	}
	s.logStreamsMu.Unlock()

	out := make([]ConnectionInfo, 0, len(counts))
	for _, info := range counts {
		out = append(out, *info)
	}
	return out
}

func migrateHosts(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	rows, err := tx.Query("PRAGMA table_info(hosts)")
	if err != nil {
		return err
	}
	present := map[string]bool{}
	for rows.Next() {
		var cid, notnull, pk int
		var name, typ string
		var defaultValue sql.NullString
		if err = rows.Scan(&cid, &name, &typ, &notnull, &defaultValue, &pk); err != nil {
			rows.Close()
			return err
		}
		present[name] = true
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	if !present["auth"] {
		if _, err = tx.Exec("ALTER TABLE hosts ADD COLUMN auth TEXT NOT NULL DEFAULT 'password'"); err != nil {
			return err
		}
	}
	if !present["key_path"] {
		if _, err = tx.Exec("ALTER TABLE hosts ADD COLUMN key_path TEXT NOT NULL DEFAULT ''"); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func validateHost(h Host) error {
	if h.Auth != "password" && h.Auth != "key" {
		return errors.New("invalid SSH authentication method")
	}
	if h.Auth == "key" && (!filepath.IsAbs(h.KeyPath) || strings.ContainsAny(h.KeyPath, "\x00\r\n")) {
		return errors.New("absolute private key path required")
	}
	if strings.TrimSpace(h.Name) == "" || strings.TrimSpace(h.Address) == "" || strings.TrimSpace(h.User) == "" || h.Port < 1 || h.Port > 65535 {
		return errors.New("name, address, username and valid port required")
	}
	if strings.ContainsAny(h.Address, "\x00\r\n\t /@[]") || strings.ContainsAny(h.User, "\x00\r\n\t ") {
		return errors.New("invalid address or username")
	}
	if h.Fingerprint != "" {
		raw, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(h.Fingerprint, "SHA256:"))
		if !strings.HasPrefix(h.Fingerprint, "SHA256:") || err != nil || len(raw) != 32 {
			return errors.New("invalid SHA256 SSH fingerprint (expected SHA256:… or leave blank to verify on first connect)")
		}
	}
	return nil
}

func validateFingerprint(fp string) error {
	raw, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(fp, "SHA256:"))
	if !strings.HasPrefix(fp, "SHA256:") || err != nil || len(raw) != 32 {
		return errors.New("verified SHA256 SSH fingerprint required (expected SHA256:…)")
	}
	return nil
}

func (s *Service) PinHostFingerprint(id, fingerprint string) (Host, error) {
	fp := strings.TrimSpace(fingerprint)
	if err := validateFingerprint(fp); err != nil {
		return Host{}, err
	}
	h, err := s.host(id)
	if err != nil {
		return Host{}, err
	}
	h.Fingerprint = fp
	return s.SaveHost(h)
}

func (s *Service) SaveHost(h Host) (Host, error) {
	if h.Auth == "" {
		h.Auth = "password"
	}
	if h.Auth == "password" {
		h.KeyPath = ""
	}
	h.Name = strings.TrimSpace(h.Name)
	h.Address = strings.TrimSpace(h.Address)
	h.User = strings.TrimSpace(h.User)
	h.Fingerprint = strings.TrimSpace(h.Fingerprint)
	h.KeyPath = strings.TrimSpace(h.KeyPath)
	if err := validateHost(h); err != nil {
		return Host{}, err
	}
	if h.ID == "" {
		var b [16]byte
		if _, err := rand.Read(b[:]); err != nil {
			return Host{}, err
		}
		h.ID = hex.EncodeToString(b[:])
	}
	h.ID = strings.ToLower(h.ID)
	if len(h.ID) != 32 {
		return Host{}, errors.New("invalid host ID")
	}
	if _, err := hex.DecodeString(h.ID); err != nil {
		return Host{}, errors.New("invalid host ID")
	}
	if old, e := s.host(h.ID); e == nil && credentialKey(old) != credentialKey(h) {
		if err := s.forgetCredential(old); err != nil && !isVaultUnavailable(err) {
			return Host{}, fmt.Errorf("remove old credential: %w", err)
		}
		s.disconnectHost(old.ID, true)
	}
	_, err := s.db.Exec(
		"INSERT INTO hosts(id,name,address,port,username,fingerprint,auth,key_path) VALUES(?,?,?,?,?,?,?,?) "+
			"ON CONFLICT(id) DO UPDATE SET name=excluded.name,address=excluded.address,port=excluded.port,username=excluded.username,fingerprint=excluded.fingerprint,auth=excluded.auth,key_path=excluded.key_path",
		h.ID, h.Name, h.Address, h.Port, h.User, h.Fingerprint, h.Auth, h.KeyPath,
	)
	return h, err
}

func (s *Service) Hosts() ([]Host, error) {
	rows, err := s.db.Query("SELECT id,name,address,port,username,fingerprint,auth,key_path FROM hosts ORDER BY name,id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Host{}
	for rows.Next() {
		var h Host
		if err := rows.Scan(&h.ID, &h.Name, &h.Address, &h.Port, &h.User, &h.Fingerprint, &h.Auth, &h.KeyPath); err != nil {
			return nil, err
		}
		result = append(result, h)
	}
	return result, rows.Err()
}

func (s *Service) DeleteHost(id string) error {
	h, err := s.host(id)
	if err != nil {
		return err
	}
	if err = s.forgetCredential(h); err != nil && !isVaultUnavailable(err) {
		return wrapVaultError(err)
	}
	s.disconnectHost(id, true)
	_, err = s.db.Exec("DELETE FROM hosts WHERE id=?", id)
	return err
}

func (s *Service) host(id string) (Host, error) {
	var h Host
	err := s.db.QueryRow(
		"SELECT id,name,address,port,username,fingerprint,auth,key_path FROM hosts WHERE id=?",
		id,
	).Scan(&h.ID, &h.Name, &h.Address, &h.Port, &h.User, &h.Fingerprint, &h.Auth, &h.KeyPath)
	if err != nil {
		return Host{}, fmt.Errorf("host lookup: %w", err)
	}
	return h, nil
}
