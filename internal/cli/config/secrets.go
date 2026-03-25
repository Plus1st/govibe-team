package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/zalando/go-keyring"
)

type SecretStore interface {
	Set(service, account, value string) error
	Get(service, account string) (string, error)
	Delete(service, account string) error
}

type KeychainStore struct{}

func (KeychainStore) Set(service, account, value string) error {
	return keyring.Set(service, account, value)
}

func (KeychainStore) Get(service, account string) (string, error) {
	return keyring.Get(service, account)
}

func (KeychainStore) Delete(service, account string) error {
	return keyring.Delete(service, account)
}

type FileSecretStore struct {
	path string
}

func NewFileSecretStore(path string) *FileSecretStore {
	return &FileSecretStore{path: path}
}

func (s *FileSecretStore) Set(service, account, value string) error {
	data, err := s.load()
	if err != nil {
		return err
	}
	data[s.key(service, account)] = value
	return s.save(data)
}

func (s *FileSecretStore) Get(service, account string) (string, error) {
	data, err := s.load()
	if err != nil {
		return "", err
	}
	value, ok := data[s.key(service, account)]
	if !ok {
		return "", keyring.ErrNotFound
	}
	return value, nil
}

func (s *FileSecretStore) Delete(service, account string) error {
	data, err := s.load()
	if err != nil {
		return err
	}
	delete(data, s.key(service, account))
	return s.save(data)
}

func (s *FileSecretStore) key(service, account string) string {
	return service + ":" + account
}

func (s *FileSecretStore) load() (map[string]string, error) {
	raw, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return map[string]string{}, nil
		}
		return nil, fmt.Errorf("read secrets: %w", err)
	}
	var data map[string]string
	if err := json.Unmarshal(raw, &data); err != nil {
		return nil, fmt.Errorf("decode secrets: %w", err)
	}
	if data == nil {
		data = map[string]string{}
	}
	return data, nil
}

func (s *FileSecretStore) save(data map[string]string) error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return fmt.Errorf("mkdir secrets dir: %w", err)
	}
	raw, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return fmt.Errorf("encode secrets: %w", err)
	}
	if err := os.WriteFile(s.path, raw, 0o600); err != nil {
		return fmt.Errorf("write secrets: %w", err)
	}
	return nil
}

type FallbackSecretStore struct {
	primary  SecretStore
	fallback SecretStore
}

func NewFallbackSecretStore(primary, fallback SecretStore) *FallbackSecretStore {
	return &FallbackSecretStore{primary: primary, fallback: fallback}
}

func (s *FallbackSecretStore) Set(service, account, value string) error {
	if err := s.primary.Set(service, account, value); err == nil {
		return nil
	}
	return s.fallback.Set(service, account, value)
}

func (s *FallbackSecretStore) Get(service, account string) (string, error) {
	value, err := s.primary.Get(service, account)
	if err == nil {
		return value, nil
	}
	return s.fallback.Get(service, account)
}

func (s *FallbackSecretStore) Delete(service, account string) error {
	if err := s.primary.Delete(service, account); err == nil || errors.Is(err, keyring.ErrNotFound) {
		return nil
	}
	return s.fallback.Delete(service, account)
}
