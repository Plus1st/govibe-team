package config

import (
	"path/filepath"
	"testing"
)

func TestFileSecretStore(t *testing.T) {
	t.Parallel()
	store := NewFileSecretStore(filepath.Join(t.TempDir(), "secrets.json"))
	if err := store.Set("svc", "acct", "token"); err != nil {
		t.Fatalf("Set() error = %v", err)
	}
	got, err := store.Get("svc", "acct")
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if got != "token" {
		t.Fatalf("Get() = %q, want token", got)
	}
}
