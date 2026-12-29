package workspace

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/ssh"
)

const (
	maxOutputBytes     = 4 * 1024 * 1024
	sshPoolIdleTimeout = 5 * time.Minute
	sshKeepaliveEvery  = 30 * time.Second
)

type sshPoolKey struct {
	hostID       string
	credKey      string
	secretDigest string
}

type pooledSSHClient struct {
	key      sshPoolKey
	client   *ssh.Client
	mu       sync.Mutex
	lastUsed time.Time
	active   int
	closed   bool
	stopKA   chan struct{}
	once     sync.Once
}

func (p *pooledSSHClient) close() {
	p.once.Do(func() {
		p.mu.Lock()
		p.closed = true
		p.mu.Unlock()
		close(p.stopKA)
		_ = p.client.Close()
	})
}

type sshPool struct {
	salt    []byte
	mu      sync.Mutex
	clients map[sshPoolKey]*pooledSSHClient
	closing bool
	reaper  *time.Ticker
	done    chan struct{}
	once    sync.Once
}

func newSSHPool() *sshPool {
	salt := make([]byte, 32)
	_, _ = rand.Read(salt)
	p := &sshPool{
		salt:    salt,
		clients: map[sshPoolKey]*pooledSSHClient{},
		reaper:  time.NewTicker(time.Minute),
		done:    make(chan struct{}),
	}
	go p.reapLoop()
	return p
}

func (p *sshPool) makeKey(h Host, secret string) sshPoolKey {
	mac := hmac.New(sha256.New, p.salt)
	_, _ = mac.Write([]byte(secret))
	return sshPoolKey{
		hostID:       h.ID,
		credKey:      credentialKey(h),
		secretDigest: hex.EncodeToString(mac.Sum(nil)),
	}
}

func (p *sshPool) reapLoop() {
	for {
		select {
		case <-p.done:
			return
		case <-p.reaper.C:
			p.evictIdle(sshPoolIdleTimeout)
		}
	}
}

func (p *sshPool) evictIdle(maxIdle time.Duration) {
	now := time.Now()
	var victim []*pooledSSHClient
	p.mu.Lock()
	for k, entry := range p.clients {
		entry.mu.Lock()
		idle := entry.closed || (entry.active == 0 && now.Sub(entry.lastUsed) > maxIdle)
		entry.mu.Unlock()
		if idle {
			victim = append(victim, entry)
			delete(p.clients, k)
		}
	}
	p.mu.Unlock()
	for _, entry := range victim {
		entry.close()
	}
}

func (p *sshPool) keepaliveLoop(entry *pooledSSHClient) {
	ticker := time.NewTicker(sshKeepaliveEvery)
	defer ticker.Stop()
	for {
		select {
		case <-entry.stopKA:
			return
		case <-p.done:
			return
		case <-ticker.C:
			timer := time.AfterFunc(12*time.Second, func() { entry.close() })
			_, _, err := entry.client.SendRequest("keepalive@openssh.com", true, nil)
			timer.Stop()
			if err != nil {
				p.evictEntry(entry)
				entry.close()
				return
			}
		}
	}
}

func (p *sshPool) evictEntry(entry *pooledSSHClient) {
	p.mu.Lock()
	if cur := p.clients[entry.key]; cur == entry {
		delete(p.clients, entry.key)
	}
	p.mu.Unlock()
}

func (p *sshPool) acquire(h Host, secret string) (*pooledSSHClient, bool, error) {
	key := p.makeKey(h, secret)
	p.mu.Lock()
	if p.closing {
		p.mu.Unlock()
		return nil, false, errors.New("application is closing")
	}
	if entry := p.clients[key]; entry != nil {
		entry.mu.Lock()
		if !entry.closed {
			entry.active++
			entry.lastUsed = time.Now()
			entry.mu.Unlock()
			p.mu.Unlock()
			return entry, true, nil
		}
		entry.mu.Unlock()
		delete(p.clients, key)
	}
	p.mu.Unlock()

	client, err := connect(h, secret)
	if err != nil {
		return nil, false, err
	}
	entry := &pooledSSHClient{
		key:      key,
		client:   client,
		lastUsed: time.Now(),
		active:   1,
		stopKA:   make(chan struct{}),
	}
	p.mu.Lock()
	if p.closing {
		p.mu.Unlock()
		entry.close()
		return nil, false, errors.New("application is closing")
	}
	if existing := p.clients[key]; existing != nil {
		existing.mu.Lock()
		if !existing.closed {
			existing.active++
			existing.lastUsed = time.Now()
			existing.mu.Unlock()
			p.mu.Unlock()
			entry.close()
			return existing, true, nil
		}
		existing.mu.Unlock()
	}
	p.clients[key] = entry
	p.mu.Unlock()

	go p.keepaliveLoop(entry)
	go func() {
		_ = client.Wait()
		p.evictEntry(entry)
		entry.close()
	}()
	return entry, false, nil
}

func (p *sshPool) release(entry *pooledSSHClient, broken bool) {
	entry.mu.Lock()
	if entry.active > 0 {
		entry.active--
	}
	entry.lastUsed = time.Now()
	entry.mu.Unlock()
	if broken {
		p.evictEntry(entry)
		entry.close()
	}
}

func (p *sshPool) evictHost(hostID string) {
	var victims []*pooledSSHClient
	p.mu.Lock()
	for k, entry := range p.clients {
		if k.hostID == hostID {
			victims = append(victims, entry)
			delete(p.clients, k)
		}
	}
	p.mu.Unlock()
	for _, entry := range victims {
		entry.close()
	}
}

func (p *sshPool) countsByHost() map[string]int {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := map[string]int{}
	for k, entry := range p.clients {
		entry.mu.Lock()
		alive := !entry.closed
		entry.mu.Unlock()
		if alive {
			out[k.hostID]++
		}
	}
	return out
}

func (p *sshPool) closeAll() {
	p.once.Do(func() {
		p.reaper.Stop()
		close(p.done)
		p.mu.Lock()
		p.closing = true
		victims := make([]*pooledSSHClient, 0, len(p.clients))
		for k, entry := range p.clients {
			victims = append(victims, entry)
			delete(p.clients, k)
		}
		p.mu.Unlock()
		for _, entry := range victims {
			entry.close()
		}
	})
}

func authMethod(h Host, secret string) (ssh.AuthMethod, error) {
	if h.Auth == "" || h.Auth == "password" {
		return ssh.Password(secret), nil
	}
	if h.Auth != "key" {
		return nil, errors.New("unsupported authentication method")
	}
	file, err := os.Open(h.KeyPath)
	if err != nil {
		return nil, fmt.Errorf("open private key: %w", err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > 1024*1024 {
		return nil, errors.New("invalid private key file")
	}
	data, err := io.ReadAll(io.LimitReader(file, 1024*1024+1))
	if err != nil {
		return nil, err
	}
	if len(data) > 1024*1024 {
		clear(data)
		return nil, errors.New("private key too large")
	}
	defer clear(data)

	signer, err := ssh.ParsePrivateKey(data)
	var required *ssh.PassphraseMissingError
	if errors.As(err, &required) {
		pass := []byte(secret)
		signer, err = ssh.ParsePrivateKeyWithPassphrase(data, pass)
		clear(pass)
	}
	if err != nil {
		return nil, fmt.Errorf("parse private key: %w", err)
	}
	return ssh.PublicKeys(signer), nil
}

var errProbeCaptured = errors.New("host key captured")

var preferredHostKeyAlgorithms = []string{
	ssh.KeyAlgoED25519,
	ssh.KeyAlgoECDSA256,
	ssh.KeyAlgoECDSA384,
	ssh.KeyAlgoECDSA521,
	ssh.KeyAlgoRSASHA512,
	ssh.KeyAlgoRSASHA256,
}

type HostKeyInfo struct {
	KeyType     string `json:"keyType"`
	Fingerprint string `json:"fingerprint"`
}

// ProbeHostFingerprint connects only until the server presents its host key,
// never sending any credentials, so the user can explicitly confirm and pin it.
func (s *Service) ProbeHostFingerprint(address string, port int) (HostKeyInfo, error) {
	addrHost := strings.TrimSpace(address)
	if addrHost == "" || strings.ContainsAny(addrHost, "\x00\r\n\t /@[]") || port < 1 || port > 65535 {
		return HostKeyInfo{}, errors.New("valid address and port required")
	}
	addr := net.JoinHostPort(addrHost, strconv.Itoa(port))
	conn, err := net.DialTimeout("tcp", addr, 10*time.Second)
	if err != nil {
		return HostKeyInfo{}, err
	}
	defer conn.Close()
	if err = conn.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		return HostKeyInfo{}, err
	}
	var info HostKeyInfo
	cfg := &ssh.ClientConfig{
		User:              "probe",
		Auth:              nil,
		Timeout:           10 * time.Second,
		HostKeyAlgorithms: preferredHostKeyAlgorithms,
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			info = HostKeyInfo{
				KeyType:     key.Type(),
				Fingerprint: ssh.FingerprintSHA256(key),
			}
			return errProbeCaptured
		},
	}
	c, _, _, err := ssh.NewClientConn(conn, addr, cfg)
	if c != nil {
		_ = c.Close()
	}
	if info.Fingerprint != "" && errors.Is(err, errProbeCaptured) {
		return info, nil
	}
	if err != nil {
		return HostKeyInfo{}, err
	}
	return HostKeyInfo{}, errors.New("server did not present a host key")
}

func connect(h Host, secret string) (*ssh.Client, error) {
	if strings.TrimSpace(h.Fingerprint) == "" {
		return nil, errors.New("SSH host key is not verified yet; click Verify host key to confirm and pin the server fingerprint before connecting")
	}
	auth, err := authMethod(h, secret)
	if err != nil {
		return nil, err
	}
	addr := net.JoinHostPort(h.Address, strconv.Itoa(h.Port))
	conn, err := net.DialTimeout("tcp", addr, 10*time.Second)
	if err != nil {
		return nil, err
	}
	if err = conn.SetDeadline(time.Now().Add(15 * time.Second)); err != nil {
		conn.Close()
		return nil, err
	}
	cfg := &ssh.ClientConfig{
		User:              h.User,
		Auth:              []ssh.AuthMethod{auth},
		Timeout:           10 * time.Second,
		HostKeyAlgorithms: preferredHostKeyAlgorithms,
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			actual := ssh.FingerprintSHA256(key)
			if actual != h.Fingerprint {
				return fmt.Errorf("SSH host key mismatch (%s): received %s; verify independently", key.Type(), actual)
			}
			return nil
		},
	}
	c, ch, req, err := ssh.NewClientConn(conn, addr, cfg)
	if err != nil {
		conn.Close()
		return nil, err
	}
	if err = conn.SetDeadline(time.Time{}); err != nil {
		c.Close()
		return nil, err
	}
	return ssh.NewClient(c, ch, req), nil
}

type limitedBuffer struct {
	mu       sync.Mutex
	b        bytes.Buffer
	overflow bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	left := maxOutputBytes - b.b.Len()
	if len(p) > left {
		b.overflow = true
		if left > 0 {
			b.b.Write(p[:left])
		}
	} else {
		b.b.Write(p)
	}
	return len(p), nil
}

func (b *limitedBuffer) snapshot() (string, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String(), b.overflow
}

func truncateUTF8(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

func tailUTF8(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	start := len(s) - maxBytes
	for start < len(s) && !utf8.RuneStart(s[start]) {
		start++
	}
	return s[start:]
}

func runOnClient(ctx context.Context, c *ssh.Client, command string, stdinData []byte, closeClientOnCancel bool) (stdoutStr string, err error) {
	session, err := c.NewSession()
	if err != nil {
		return "", err
	}
	defer session.Close()

	var stdout, stderr limitedBuffer
	session.Stdout = &stdout
	session.Stderr = &stderr
	if stdinData != nil {
		session.Stdin = bytes.NewReader(stdinData)
	}

	done := make(chan struct{})
	var stopCancel func()
	go func() {
		select {
		case <-done:
			return
		case <-ctx.Done():
			_ = session.Signal(ssh.SIGTERM)
			grace := time.NewTimer(1500 * time.Millisecond)
			select {
			case <-done:
				grace.Stop()
				return
			case <-grace.C:
				_ = session.Signal(ssh.SIGKILL)
				_ = session.Close()
				if closeClientOnCancel {
					_ = c.Close()
				}
			}
		}
	}()
	stopCancel = func() { close(done) }

	runErr := session.Run(command)
	stopCancel()

	outText, outOver := stdout.snapshot()
	errText, errOver := stderr.snapshot()
	if outOver || errOver {
		return "", errors.New("remote output exceeds 4 MiB limit")
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if runErr != nil {
		detail := strings.TrimSpace(errText)
		if detail == "" {
			// Commands using `2>&1` send failure details to stdout.
			detail = strings.TrimSpace(tailUTF8(outText, 2048))
		} else {
			detail = truncateUTF8(detail, 2048)
		}
		if detail == "" {
			return "", fmt.Errorf("remote command failed: %w", runErr)
		}
		return "", fmt.Errorf("remote command failed: %w: %s", runErr, detail)
	}
	return outText, nil
}

func (s *Service) run(id, password, command string) (string, error) {
	return s.runTimed(id, password, command, 45*time.Second)
}

func (s *Service) runTimed(id, password, command string, timeout time.Duration) (string, error) {
	return s.runWithContext(context.Background(), id, password, command, timeout, timeout > 2*time.Minute)
}

func (s *Service) runWithContext(parent context.Context, id, password, command string, timeout time.Duration, dedicated bool) (string, error) {
	h, err := s.host(id)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()

	if dedicated {
		c, err := connect(h, password)
		if err != nil {
			return "", err
		}
		defer c.Close()
		return runOnClient(ctx, c, command, nil, true)
	}

	for attempt := 0; attempt < 2; attempt++ {
		entry, reused, err := s.pool.acquire(h, password)
		if err != nil {
			return "", err
		}
		out, err := runOnClient(ctx, entry.client, command, nil, false)
		broken := err != nil && (errors.Is(ctx.Err(), context.DeadlineExceeded) || (ctx.Err() == nil && isTransportError(err)))
		s.pool.release(entry, broken)
		if broken && reused && attempt == 0 {
			continue
		}
		return out, err
	}
	return "", errors.New("SSH connection failed after retry")
}

func (s *Service) runWithStdin(parent context.Context, id, password, command string, stdinData []byte, timeout time.Duration) (string, error) {
	h, err := s.host(id)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()

	c, err := connect(h, password)
	if err != nil {
		return "", err
	}
	defer c.Close()
	buf := make([]byte, len(stdinData))
	copy(buf, stdinData)
	defer clear(buf)
	return runOnClient(ctx, c, command, buf, true)
}

func isTransportError(err error) bool {
	if err == nil {
		return false
	}
	// ExitError means the remote command ran and exited non-zero — transport is healthy.
	var exitErr *ssh.ExitError
	if errors.As(err, &exitErr) {
		return false
	}
	if errors.Is(err, io.EOF) || errors.Is(err, net.ErrClosed) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "eof") ||
		strings.Contains(msg, "broken pipe") ||
		strings.Contains(msg, "connection reset") ||
		strings.Contains(msg, "use of closed network connection")
}
