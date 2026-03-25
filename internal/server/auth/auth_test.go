package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRequireRoles(t *testing.T) {
	t.Parallel()

	sessions := NewMemorySessionManager()
	mw := NewMiddleware(sessions)
	handler := mw.Authenticate(mw.RequireRoles(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}), "pm"))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer alice:developer")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected forbidden for developer, got %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer alice:pm")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("expected success for pm, got %d", rec.Code)
	}
}

func TestAuthenticateResolvesSessionToken(t *testing.T) {
	t.Parallel()

	sessions := NewMemorySessionManager()
	session, err := sessions.Create(context.Background(), Principal{
		UserID: "alice",
		Role:   "owner",
	}, time.Hour)
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	mw := NewMiddleware(sessions)
	handler := mw.Authenticate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		principal := PrincipalFromContext(r.Context())
		if principal.UserID != "alice" {
			t.Fatalf("principal.UserID = %q", principal.UserID)
		}
		if principal.Role != "owner" {
			t.Fatalf("principal.Role = %q", principal.Role)
		}
		w.WriteHeader(http.StatusNoContent)
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("X-Session-Token", session.Token)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("expected success for session token, got %d", rec.Code)
	}
}

func TestAuthenticateRejectsInvalidRoleHeader(t *testing.T) {
	t.Parallel()

	mw := NewMiddleware(NewMemorySessionManager())
	handler := mw.Authenticate(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("X-User-ID", "alice")
	req.Header.Set("X-Role", "nope")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected unauthorized for invalid role, got %d", rec.Code)
	}
}

func TestNormalizeRoleAliases(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"member":    "developer",
		"manager":   "pm",
		"admin":     "owner",
		"viewer":    "viewer",
		"developer": "developer",
	}

	for input, want := range cases {
		if got := normalizeRole(input); got != want {
			t.Fatalf("normalizeRole(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestRoleAllowedNormalizesAllowedRoleAliases(t *testing.T) {
	t.Parallel()

	if !RoleAllowed("owner", "manager") {
		t.Fatal("expected owner to satisfy manager alias")
	}
	if !RoleAllowed("developer", "member") {
		t.Fatal("expected developer to satisfy member alias")
	}
	if RoleAllowed("viewer", "manager") {
		t.Fatal("expected viewer to fail manager alias")
	}
}
