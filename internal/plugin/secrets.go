package plugin

import (
	"errors"
	"sync"

	"github.com/egoist/mygo"
)

// ErrSecretNotFound signals that no secret value is currently stored under the requested key.
var ErrSecretNotFound = errors.New("secret not found")

// SecretStore abstracts platform credential storage so runtime and tests stay decoupled.
type SecretStore interface {
	Get(key string) ([]byte, error)
	Set(key string, value []byte) error
	Delete(key string) error
}

// MyGoSecretStore delegates credential persistence to the OS keyring via mygo.Secrets.
type MyGoSecretStore struct {
	mod mygo.SecretsModule
}

// NewMyGoSecretStore binds a SecretStore backed by mygo.Secrets.
func NewMyGoSecretStore(mod mygo.SecretsModule) MyGoSecretStore {
	return MyGoSecretStore{mod: mod}
}

func (s MyGoSecretStore) Get(key string) ([]byte, error) {
	data, err := s.mod.Get(key)
	if errors.Is(err, mygo.ErrSecretNotFound) {
		return nil, ErrSecretNotFound
	}
	return data, err
}

func (s MyGoSecretStore) Set(key string, value []byte) error {
	return s.mod.Set(key, value)
}

func (s MyGoSecretStore) Delete(key string) error {
	err := s.mod.Delete(key)
	if errors.Is(err, mygo.ErrSecretNotFound) {
		return nil
	}
	return err
}

// ScopedSecrets isolates every secret lookup inside a single plugin-id namespace.
type ScopedSecrets struct {
	pluginID string
	store    SecretStore
}

func newScopedSecrets(pluginID string, store SecretStore) *ScopedSecrets {
	return &ScopedSecrets{pluginID: pluginID, store: store}
}

func (s *ScopedSecrets) fullKey(key string) string {
	return "plugin:" + s.pluginID + ":" + key
}

func (s *ScopedSecrets) Get(key string) (string, bool, error) {
	if s == nil || s.store == nil || key == "" {
		return "", false, nil
	}
	raw, err := s.store.Get(s.fullKey(key))
	if errors.Is(err, ErrSecretNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return string(raw), true, nil
}

func (s *ScopedSecrets) Set(key, value string) error {
	if s == nil || s.store == nil {
		return errors.New("系统机密存储不可用")
	}
	if key == "" {
		return errors.New("secret key 不能为空")
	}
	return s.store.Set(s.fullKey(key), []byte(value))
}

func (s *ScopedSecrets) Delete(key string) error {
	if s == nil || s.store == nil || key == "" {
		return nil
	}
	return s.store.Delete(s.fullKey(key))
}

// MemorySecretStore keeps secrets solely in memory for isolated unit tests.
type MemorySecretStore struct {
	mu   sync.RWMutex
	data map[string][]byte
}

// NewMemorySecretStore creates an empty in-memory SecretStore.
func NewMemorySecretStore() *MemorySecretStore {
	return &MemorySecretStore{data: map[string][]byte{}}
}

func (m *MemorySecretStore) Get(key string) ([]byte, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	v, ok := m.data[key]
	if !ok {
		return nil, ErrSecretNotFound
	}
	return append([]byte(nil), v...), nil
}

func (m *MemorySecretStore) Set(key string, value []byte) error {
	m.mu.Lock()
	m.data[key] = append([]byte(nil), value...)
	m.mu.Unlock()
	return nil
}

func (m *MemorySecretStore) Delete(key string) error {
	m.mu.Lock()
	delete(m.data, key)
	m.mu.Unlock()
	return nil
}
