package auth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"
)

type Principal struct {
	UserID        string    `json:"user_id"`
	Role          string    `json:"role"`
	SessionID     string    `json:"session_id,omitempty"`
	Authenticated bool      `json:"authenticated"`
	ExpiresAt     time.Time `json:"expires_at,omitempty"`
}

type contextKey string

const principalContextKey contextKey = "principal"

func ContextWithPrincipal(ctx context.Context, principal Principal) context.Context {
	return context.WithValue(ctx, principalContextKey, principal)
}

func PrincipalFromContext(ctx context.Context) Principal {
	principal, ok := ctx.Value(principalContextKey).(Principal)
	if !ok {
		return Principal{Role: "viewer"}
	}

	return principal
}

var roleRank = map[string]int{
	"viewer":    1,
	"developer": 2,
	"pm":        3,
	"owner":     4,
}

func RoleAllowed(principalRole string, allowed ...string) bool {
	if len(allowed) == 0 {
		return true
	}

	principalRank := roleRank[normalizeRole(principalRole)]
	for _, candidate := range allowed {
		if principalRank >= roleRank[normalizeRole(candidate)] {
			return true
		}
	}

	return false
}

type Session struct {
	Token     string
	Principal Principal
}

type SessionManager interface {
	Create(ctx context.Context, principal Principal, ttl time.Duration) (Session, error)
	Resolve(ctx context.Context, token string) (Session, bool)
}

type MemorySessionManager struct {
	mu       sync.RWMutex
	sessions map[string]Session
}

func NewMemorySessionManager() *MemorySessionManager {
	return &MemorySessionManager{
		sessions: make(map[string]Session),
	}
}

func (m *MemorySessionManager) Create(_ context.Context, principal Principal, ttl time.Duration) (Session, error) {
	token, err := randomToken(32)
	if err != nil {
		return Session{}, err
	}

	principal.Authenticated = true
	principal.SessionID = token
	principal.ExpiresAt = time.Now().Add(ttl)

	session := Session{
		Token:     token,
		Principal: principal,
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.sessions[token] = session

	return session, nil
}

func (m *MemorySessionManager) Resolve(_ context.Context, token string) (Session, bool) {
	m.mu.RLock()
	session, ok := m.sessions[token]
	m.mu.RUnlock()
	if !ok {
		return Session{}, false
	}
	if !session.Principal.ExpiresAt.IsZero() && time.Now().After(session.Principal.ExpiresAt) {
		m.mu.Lock()
		delete(m.sessions, token)
		m.mu.Unlock()
		return Session{}, false
	}

	return session, true
}

type Middleware struct {
	sessions SessionManager
}

func NewMiddleware(sessions SessionManager) *Middleware {
	return &Middleware{sessions: sessions}
}

func (m *Middleware) Authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		principal, err := m.resolvePrincipal(r)
		if err != nil {
			writeError(w, http.StatusUnauthorized, err)
			return
		}

		next.ServeHTTP(w, r.WithContext(ContextWithPrincipal(r.Context(), principal)))
	})
}

func (m *Middleware) RequireRoles(next http.Handler, allowed ...string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		principal := PrincipalFromContext(r.Context())
		if !principal.Authenticated {
			writeError(w, http.StatusUnauthorized, errors.New("authentication required"))
			return
		}
		if !RoleAllowed(principal.Role, allowed...) {
			writeError(w, http.StatusForbidden, errors.New("insufficient role"))
			return
		}

		next.ServeHTTP(w, r)
	})
}

func (m *Middleware) resolvePrincipal(r *http.Request) (Principal, error) {
	if token := bearerToken(r); token != "" {
		if session, ok := m.sessions.Resolve(r.Context(), token); ok {
			return session.Principal, nil
		}

		parts := strings.Split(token, ":")
		if len(parts) == 2 {
			role := normalizeRole(parts[1])
			if roleRank[role] > 0 {
				return Principal{
					UserID:        parts[0],
					Role:          role,
					Authenticated: true,
				}, nil
			}
		}

		return Principal{}, errors.New("invalid bearer token")
	}

	if token := r.Header.Get("X-Session-Token"); token != "" {
		if session, ok := m.sessions.Resolve(r.Context(), token); ok {
			return session.Principal, nil
		}
		return Principal{}, errors.New("invalid session token")
	}

	if userID := strings.TrimSpace(r.Header.Get("X-User-ID")); userID != "" {
		role := strings.TrimSpace(r.Header.Get("X-Role"))
		if role == "" {
			role = strings.TrimSpace(r.Header.Get("X-GoPro-Role"))
		}
		role = normalizeRole(role)
		if roleRank[role] == 0 {
			return Principal{}, errors.New("invalid role")
		}

		return Principal{
			UserID:        userID,
			Role:          role,
			Authenticated: true,
		}, nil
	}

	if userID := strings.TrimSpace(r.Header.Get("X-GoPro-User")); userID != "" {
		role := normalizeRole(strings.TrimSpace(r.Header.Get("X-GoPro-Role")))
		if roleRank[role] == 0 {
			return Principal{}, errors.New("invalid role")
		}

		return Principal{
			UserID:        userID,
			Role:          role,
			Authenticated: true,
		}, nil
	}

	if userID := strings.TrimSpace(r.URL.Query().Get("user")); userID != "" {
		role := normalizeRole(strings.TrimSpace(r.URL.Query().Get("role")))
		if roleRank[role] == 0 {
			return Principal{}, errors.New("invalid role")
		}

		return Principal{
			UserID:        userID,
			Role:          role,
			Authenticated: true,
		}, nil
	}

	return Principal{Role: "viewer"}, nil
}

func normalizeRole(role string) string {
	switch strings.TrimSpace(strings.ToLower(role)) {
	case "", "viewer":
		return "viewer"
	case "developer", "member":
		return "developer"
	case "pm", "manager":
		return "pm"
	case "owner", "admin":
		return "owner"
	default:
		return strings.TrimSpace(strings.ToLower(role))
	}
}

func bearerToken(r *http.Request) string {
	header := strings.TrimSpace(r.Header.Get("Authorization"))
	if header == "" {
		return ""
	}

	const prefix = "Bearer "
	if !strings.HasPrefix(header, prefix) {
		return ""
	}

	return strings.TrimSpace(strings.TrimPrefix(header, prefix))
}

func randomToken(size int) (string, error) {
	buf := make([]byte, size)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}

	return hex.EncodeToString(buf), nil
}

func writeError(w http.ResponseWriter, code int, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}
