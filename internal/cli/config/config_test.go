package config

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestManagerLoadSaveAndUpdate(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "config.json")
	manager := NewManager(path)
	err := manager.UpsertProfile(Profile{Name: "default", ServerURL: "http://localhost"}, true)
	if err != nil {
		t.Fatalf("UpsertProfile() error = %v", err)
	}
	err = manager.UpdateCurrent(func(profile *Profile) error {
		profile.ProjectID = "p1"
		return nil
	})
	if err != nil {
		t.Fatalf("UpdateCurrent() error = %v", err)
	}
	profile, err := manager.CurrentProfile()
	if err != nil {
		t.Fatalf("CurrentProfile() error = %v", err)
	}
	if profile.ProjectID != "p1" {
		t.Fatalf("ProjectID = %q, want p1", profile.ProjectID)
	}
}

func TestCurrentProfileNotFoundWithoutConfig(t *testing.T) {
	t.Parallel()

	manager := NewManager(filepath.Join(t.TempDir(), "config.json"))
	if _, err := manager.CurrentProfile(); !errors.Is(err, ErrProfileNotFound) {
		t.Fatalf("CurrentProfile() error = %v, want ErrProfileNotFound", err)
	}
}

func TestUpdateCurrentWithoutProfile(t *testing.T) {
	t.Parallel()

	manager := NewManager(filepath.Join(t.TempDir(), "config.json"))
	if err := manager.UpdateCurrent(func(profile *Profile) error { return nil }); !errors.Is(err, ErrProfileNotFound) {
		t.Fatalf("UpdateCurrent() error = %v, want ErrProfileNotFound", err)
	}
}
