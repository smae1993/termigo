package workspace

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"

	"github.com/zalando/go-keyring"
)

const vaultService = "Termigo SSH"

type credentialStore interface {
	Get(service, user string) (string, error)
	Set(service, user, password string) error
	Delete(service, user string) error
}

type osKeyringStore struct{}

func (osKeyringStore) Get(service, user string) (string, error) {
	return keyring.Get(service, user)
}

func (osKeyringStore) Set(service, user, password string) error {
	return keyring.Set(service, user, password)
}

func (osKeyringStore) Delete(service, user string) error {
	return keyring.Delete(service, user)
}

type VaultInfo struct {
	Available bool   `json:"available"`
	Backend   string `json:"backend"`
	Message   string `json:"message"`
}

var ErrVaultUnavailable = errors.New("OS credential vault is unavailable; use session-only credentials")

func isVaultUnavailable(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrVaultUnavailable) {
		return true
	}
	msg := strings.ToLower(err.Error())
	for _, marker := range []string{
		"org.freedesktop.secrets",
		"org.freedesktop.dbus.error.serviceunknown",
		"org.freedesktop.dbus.error.spawn",
		"dbus_session_bus_address",
		"secret service",
		"no such interface",
		"not provided by any .service",
		"cannot autolaunch d-bus",
		"failed to connect to bus",
		"vault is unavailable",
	} {
		if strings.Contains(msg, marker) {
			return true
		}
	}
	return false
}

func wrapVaultError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, keyring.ErrNotFound) {
		return errors.New("no saved credential for this host")
	}
	if isVaultUnavailable(err) {
		return fmt.Errorf("%w (%v)", ErrVaultUnavailable, err)
	}
	return err
}

func credentialKey(h Host) string {
	// Bind a saved secret to the exact host identity and authentication configuration.
	raw, _ := json.Marshal([]any{h.ID, h.Address, h.Port, h.User, h.Fingerprint, h.Auth, h.KeyPath})
	digest := sha256.Sum256(raw)
	return hex.EncodeToString(digest[:])
}

func (s *Service) VaultStatus() VaultInfo {
	switch runtime.GOOS {
	case "linux":
		if strings.TrimSpace(os.Getenv("DBUS_SESSION_BUS_ADDRESS")) == "" {
			return VaultInfo{
				Available: false,
				Backend:   "Secret Service",
				Message:   "No D-Bus session bus detected; saved credentials are disabled. Use session-only credentials.",
			}
		}
		return VaultInfo{
			Available: true,
			Backend:   "Secret Service",
			Message:   "OS keyring integration enabled (availability verified on explicit save/load). No plaintext fallback.",
		}
	case "darwin":
		return VaultInfo{
			Available: true,
			Backend:   "macOS Keychain",
			Message:   "OS keyring integration enabled (availability verified on explicit save/load). No plaintext fallback.",
		}
	case "windows":
		return VaultInfo{
			Available: true,
			Backend:   "Windows Credential Manager",
			Message:   "OS keyring integration enabled (availability verified on explicit save/load). No plaintext fallback.",
		}
	default:
		return VaultInfo{
			Available: false,
			Backend:   "OS keyring",
			Message:   "Unsupported OS keyring backend; use session-only credentials.",
		}
	}
}

func (s *Service) StoreCredential(id, secret string) error {
	h, err := s.host(id)
	if err != nil {
		return err
	}
	if secret == "" || len(secret) > 16384 {
		return errors.New("invalid or empty credential")
	}
	return wrapVaultError(s.vault.Set(vaultService, credentialKey(h), secret))
}

func (s *Service) LoadCredential(id string) (string, error) {
	h, err := s.host(id)
	if err != nil {
		return "", err
	}
	secret, err := s.vault.Get(vaultService, credentialKey(h))
	if err != nil {
		return "", wrapVaultError(err)
	}
	return secret, nil
}

func (s *Service) HasCredential(id string) (bool, error) {
	h, err := s.host(id)
	if err != nil {
		return false, err
	}
	_, err = s.vault.Get(vaultService, credentialKey(h))
	if err == nil {
		return true, nil
	}
	if errors.Is(err, keyring.ErrNotFound) {
		return false, nil
	}
	return false, wrapVaultError(err)
}

func (s *Service) forgetCredential(h Host) error {
	err := s.vault.Delete(vaultService, credentialKey(h))
	if errors.Is(err, keyring.ErrNotFound) {
		return nil
	}
	return err
}

func (s *Service) ForgetCredential(id string) error {
	h, err := s.host(id)
	if err != nil {
		return err
	}
	return wrapVaultError(s.forgetCredential(h))
}
