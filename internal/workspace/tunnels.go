package workspace

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

const (
	maxTunnels           = 16
	maxTunnelConnections = 32
)

type TunnelInfo struct {
	ID     string `json:"id"`
	HostID string `json:"hostId"`
	Local  string `json:"local"`
	Remote string `json:"remote"`
}

type tunnel struct {
	info        TunnelInfo
	listener    net.Listener
	client      *ssh.Client
	once        sync.Once
	mu          sync.Mutex
	closed      bool
	connections map[net.Conn]struct{}
	slots       chan struct{}
}

func (t *tunnel) close() {
	t.once.Do(func() {
		t.mu.Lock()
		t.closed = true
		for c := range t.connections {
			_ = c.Close()
		}
		t.mu.Unlock()
		_ = t.listener.Close()
		_ = t.client.Close()
	})
}

func (t *tunnel) track(c net.Conn) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		_ = c.Close()
		return false
	}
	t.connections[c] = struct{}{}
	return true
}

func (t *tunnel) untrack(c net.Conn) {
	t.mu.Lock()
	delete(t.connections, c)
	t.mu.Unlock()
	_ = c.Close()
}

func (t *tunnel) proxy(local net.Conn) {
	defer func() {
		<-t.slots
		t.untrack(local)
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	remote, err := t.client.DialContext(ctx, "tcp", t.info.Remote)
	if err != nil {
		return
	}
	if !t.track(remote) {
		return
	}
	defer t.untrack(remote)

	done := make(chan struct{}, 2)
	copyHalf := func(dst, src net.Conn) {
		_, _ = io.Copy(dst, src)
		if c, ok := dst.(interface{ CloseWrite() error }); ok {
			_ = c.CloseWrite()
		} else {
			_ = dst.Close()
		}
		done <- struct{}{}
	}
	go copyHalf(remote, local)
	go copyHalf(local, remote)
	<-done
	<-done
}

func validateTunnelEndpoint(localPort int, remoteHost string, remotePort int) error {
	if localPort < 0 || localPort > 65535 || remotePort < 1 || remotePort > 65535 {
		return errors.New("invalid tunnel port")
	}
	if strings.TrimSpace(remoteHost) == "" || strings.ContainsAny(remoteHost, "\x00\r\n\t /@[]") {
		return errors.New("invalid tunnel destination host")
	}
	return nil
}

func (s *Service) StartTunnel(id, secret string, localPort int, remoteHost string, remotePort int) (TunnelInfo, error) {
	if err := validateTunnelEndpoint(localPort, remoteHost, remotePort); err != nil {
		return TunnelInfo{}, err
	}
	h, err := s.host(id)
	if err != nil {
		return TunnelInfo{}, err
	}

	// Reserve a slot before dialing SSH or opening a local listener.
	s.tunnelsMu.Lock()
	if s.tunnelsClosing || len(s.tunnels)+s.reservedTunnels >= maxTunnels {
		s.tunnelsMu.Unlock()
		return TunnelInfo{}, errors.New("tunnel limit reached or app closing")
	}
	s.reservedTunnels++
	s.tunnelsMu.Unlock()
	released := false
	releaseReservation := func() {
		if !released {
			released = true
			s.tunnelsMu.Lock()
			s.reservedTunnels--
			s.tunnelsMu.Unlock()
		}
	}
	defer releaseReservation()

	c, err := connect(h, secret)
	if err != nil {
		return TunnelInfo{}, err
	}
	l, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(localPort)))
	if err != nil {
		_ = c.Close()
		return TunnelInfo{}, err
	}
	if tcpAddr, ok := l.Addr().(*net.TCPAddr); !ok || !tcpAddr.IP.IsLoopback() {
		_ = l.Close()
		_ = c.Close()
		return TunnelInfo{}, errors.New("tunnel listener must bind to loopback only")
	}
	var random [16]byte
	if _, err = rand.Read(random[:]); err != nil {
		_ = l.Close()
		_ = c.Close()
		return TunnelInfo{}, err
	}
	info := TunnelInfo{
		ID:     hex.EncodeToString(random[:]),
		HostID: id,
		Local:  l.Addr().String(),
		Remote: net.JoinHostPort(remoteHost, strconv.Itoa(remotePort)),
	}
	t := &tunnel{
		info:        info,
		listener:    l,
		client:      c,
		connections: map[net.Conn]struct{}{},
		slots:       make(chan struct{}, maxTunnelConnections),
	}
	s.tunnelsMu.Lock()
	released = true
	s.reservedTunnels--
	if s.tunnelsClosing || len(s.tunnels) >= maxTunnels {
		s.tunnelsMu.Unlock()
		t.close()
		return TunnelInfo{}, errors.New("tunnel limit reached or app closing")
	}
	s.tunnels[info.ID] = t
	s.tunnelsMu.Unlock()

	go func() {
		defer s.StopTunnel(info.ID)
		for {
			local, err := l.Accept()
			if err != nil {
				return
			}
			select {
			case t.slots <- struct{}{}:
				if t.track(local) {
					go t.proxy(local)
				} else {
					<-t.slots
				}
			default:
				_ = local.Close()
			}
		}
	}()
	go func() {
		_ = c.Wait()
		s.StopTunnel(info.ID)
	}()
	return info, nil
}

func (s *Service) Tunnels() []TunnelInfo {
	s.tunnelsMu.Lock()
	defer s.tunnelsMu.Unlock()
	result := make([]TunnelInfo, 0, len(s.tunnels))
	for _, t := range s.tunnels {
		result = append(result, t.info)
	}
	return result
}

func (s *Service) StopTunnel(id string) {
	s.tunnelsMu.Lock()
	t := s.tunnels[id]
	delete(s.tunnels, id)
	s.tunnelsMu.Unlock()
	if t != nil {
		t.close()
	}
}

func (s *Service) stopHostTunnels(hostID string) {
	s.tunnelsMu.Lock()
	ids := []string{}
	for id, t := range s.tunnels {
		if t.info.HostID == hostID {
			ids = append(ids, id)
		}
	}
	s.tunnelsMu.Unlock()
	for _, id := range ids {
		s.StopTunnel(id)
	}
}

func (s *Service) closeTunnels() {
	s.tunnelsMu.Lock()
	s.tunnelsClosing = true
	list := s.tunnels
	s.tunnels = map[string]*tunnel{}
	s.tunnelsMu.Unlock()
	for _, t := range list {
		t.close()
	}
}
