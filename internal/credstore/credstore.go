// Package credstore stores host tokens in the OS keychain when available.
package credstore

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/zalando/go-keyring"
)

const (
	serviceName = "Strata"
	tokenKey    = "host-token"
	baseURLKey  = "host-base-url"
	kindKey     = "host-kind"
)

// Store persists small secrets.
type Store interface {
	Set(key, value string) error
	Get(key string) (string, error)
	Delete(key string) error
}

// Keyring uses the OS credential manager (Windows Credential Manager, etc.).
type Keyring struct {
	Service string
}

// NewKeyring returns the default OS-backed store.
func NewKeyring() *Keyring {
	return &Keyring{Service: serviceName}
}

func (k *Keyring) service() string {
	if k != nil && k.Service != "" {
		return k.Service
	}
	return serviceName
}

func (k *Keyring) Set(key, value string) error {
	if err := keyring.Set(k.service(), key, value); err != nil {
		return fmt.Errorf("keyring set: %w", err)
	}
	return nil
}

func (k *Keyring) Get(key string) (string, error) {
	v, err := keyring.Get(k.service(), key)
	if err != nil {
		if err == keyring.ErrNotFound {
			return "", os.ErrNotExist
		}
		return "", fmt.Errorf("keyring get: %w", err)
	}
	return v, nil
}

func (k *Keyring) Delete(key string) error {
	err := keyring.Delete(k.service(), key)
	if err == keyring.ErrNotFound {
		return nil
	}
	if err != nil {
		return fmt.Errorf("keyring delete: %w", err)
	}
	return nil
}

// Memory is an in-process store for tests.
type Memory struct {
	mu   sync.Mutex
	data map[string]string
}

func NewMemory() *Memory {
	return &Memory{data: map[string]string{}}
}

func (m *Memory) Set(key, value string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data[key] = value
	return nil
}

func (m *Memory) Get(key string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.data[key]
	if !ok {
		return "", os.ErrNotExist
	}
	return v, nil
}

func (m *Memory) Delete(key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.data, key)
	return nil
}

// File is a restrictive-permission fallback when keyring is unavailable (tests/CI).
type File struct {
	Dir string
}

func (f *File) path(key string) string {
	return filepath.Join(f.Dir, key+".secret")
}

func (f *File) Set(key, value string) error {
	if err := os.MkdirAll(f.Dir, 0o700); err != nil {
		return err
	}
	return os.WriteFile(f.path(key), []byte(value), 0o600)
}

func (f *File) Get(key string) (string, error) {
	b, err := os.ReadFile(f.path(key))
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func (f *File) Delete(key string) error {
	err := os.Remove(f.path(key))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// SessionKeys are the credential keys used for the active host session.
const (
	KeyToken   = tokenKey
	KeyBaseURL = baseURLKey
	KeyKind    = kindKey
)
