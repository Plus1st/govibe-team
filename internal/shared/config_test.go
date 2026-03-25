package shared

import "testing"

func TestDefaultServerConfigValidate(t *testing.T) {
	t.Parallel()

	cfg := DefaultServerConfig()
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
}

func TestServerConfigValidateRejectsEmptyAddress(t *testing.T) {
	t.Parallel()

	cfg := DefaultServerConfig()
	cfg.HTTPAddress = "   "
	if err := cfg.Validate(); err == nil {
		t.Fatal("Validate() error = nil, want non-nil")
	}
}

func TestDefaultCLIConfigValidate(t *testing.T) {
	t.Parallel()

	cfg := DefaultCLIConfig()
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
}

func TestCLIConfigValidateRejectsEmptyServerURL(t *testing.T) {
	t.Parallel()

	cfg := DefaultCLIConfig()
	cfg.ServerURL = ""
	if err := cfg.Validate(); err == nil {
		t.Fatal("Validate() error = nil, want non-nil")
	}
}
