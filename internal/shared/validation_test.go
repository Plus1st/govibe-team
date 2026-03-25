package shared

import "testing"

func TestRequireNonEmpty(t *testing.T) {
	t.Parallel()

	if err := RequireNonEmpty("field", "value"); err != nil {
		t.Fatalf("RequireNonEmpty() error = %v", err)
	}
	if err := RequireNonEmpty("field", "   "); err == nil {
		t.Fatal("RequireNonEmpty() error = nil, want non-nil")
	}
}

func TestRequireOneOf(t *testing.T) {
	t.Parallel()

	if err := RequireOneOf("field", "ready", []string{"ready", "done"}); err != nil {
		t.Fatalf("RequireOneOf() error = %v", err)
	}
	if err := RequireOneOf("field", "blocked", []string{"ready", "done"}); err == nil {
		t.Fatal("RequireOneOf() error = nil, want non-nil")
	}
}
