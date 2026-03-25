package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

const (
	configDirName  = "ko"
	configFileName = "config.json"
)

var ErrProfileNotFound = errors.New("profile not found")

type AgentProfile struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Command  string `json:"command"`
	Template string `json:"template,omitempty"`
}

type Profile struct {
	Name          string         `json:"name"`
	ServerURL     string         `json:"server_url"`
	ProjectID     string         `json:"project_id,omitempty"`
	Workspace     string         `json:"workspace,omitempty"`
	UserID        string         `json:"user_id,omitempty"`
	UserName      string         `json:"user_name,omitempty"`
	Role          string         `json:"role,omitempty"`
	DefaultRunner string         `json:"default_runner,omitempty"`
	SecretService string         `json:"secret_service,omitempty"`
	SecretAccount string         `json:"secret_account,omitempty"`
	Agents        []AgentProfile `json:"agents,omitempty"`
}

type Config struct {
	CurrentProfile string             `json:"current_profile"`
	Profiles       map[string]Profile `json:"profiles"`
}

type Manager struct {
	configPath string
}

func DefaultConfigPath() string {
	base, err := os.UserConfigDir()
	if err != nil {
		return filepath.Join(".", "."+configDirName, configFileName)
	}
	return filepath.Join(base, configDirName, configFileName)
}

func NewManager(path string) *Manager {
	if path == "" {
		path = DefaultConfigPath()
	}
	return &Manager{configPath: path}
}

func (m *Manager) Path() string {
	return m.configPath
}

func (m *Manager) Load() (Config, error) {
	raw, err := os.ReadFile(m.configPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Config{Profiles: map[string]Profile{}}, nil
		}
		return Config{}, fmt.Errorf("read config: %w", err)
	}

	var cfg Config
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return Config{}, fmt.Errorf("decode config: %w", err)
	}
	if cfg.Profiles == nil {
		cfg.Profiles = map[string]Profile{}
	}
	return cfg, nil
}

func (m *Manager) Save(cfg Config) error {
	if cfg.Profiles == nil {
		cfg.Profiles = map[string]Profile{}
	}
	if err := os.MkdirAll(filepath.Dir(m.configPath), 0o755); err != nil {
		return fmt.Errorf("mkdir config dir: %w", err)
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("encode config: %w", err)
	}
	if err := os.WriteFile(m.configPath, raw, 0o600); err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	return nil
}

func (m *Manager) CurrentProfile() (Profile, error) {
	cfg, err := m.Load()
	if err != nil {
		return Profile{}, err
	}
	if cfg.CurrentProfile == "" {
		return Profile{}, ErrProfileNotFound
	}
	profile, ok := cfg.Profiles[cfg.CurrentProfile]
	if !ok {
		return Profile{}, ErrProfileNotFound
	}
	return profile, nil
}

func (m *Manager) UpsertProfile(profile Profile, setCurrent bool) error {
	cfg, err := m.Load()
	if err != nil {
		return err
	}
	cfg.Profiles[profile.Name] = profile
	if setCurrent || cfg.CurrentProfile == "" {
		cfg.CurrentProfile = profile.Name
	}
	return m.Save(cfg)
}

func (m *Manager) UpdateCurrent(fn func(*Profile) error) error {
	cfg, err := m.Load()
	if err != nil {
		return err
	}
	current, ok := cfg.Profiles[cfg.CurrentProfile]
	if !ok {
		return ErrProfileNotFound
	}
	if err := fn(&current); err != nil {
		return err
	}
	cfg.Profiles[cfg.CurrentProfile] = current
	return m.Save(cfg)
}
