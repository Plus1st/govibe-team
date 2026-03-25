package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"
)

type DeviceAuthorization struct {
	DeviceCode              string `json:"device_code"`
	UserCode                string `json:"user_code"`
	VerificationURI         string `json:"verification_uri"`
	VerificationURIComplete string `json:"verification_uri_complete"`
	ExpiresInSeconds        int    `json:"expires_in"`
	IntervalSeconds         int    `json:"interval"`
}

type DeviceCompletionRequest struct {
	DeviceCode  string `json:"device_code"`
	GitHubLogin string `json:"github_login"`
	Role        string `json:"role"`
}

type SessionResponse struct {
	AccessToken string    `json:"access_token"`
	TokenType   string    `json:"token_type"`
	UserID      string    `json:"user_id"`
	Role        string    `json:"role"`
	ExpiresAt   time.Time `json:"expires_at"`
}

type GitHubBroker struct {
	sessions SessionManager
	mu       sync.Mutex
	pending  map[string]DeviceAuthorization
}

func NewGitHubBroker(sessions SessionManager) *GitHubBroker {
	return &GitHubBroker{
		sessions: sessions,
		pending:  make(map[string]DeviceAuthorization),
	}
}

func (g *GitHubBroker) StartDeviceFlow(w http.ResponseWriter, _ *http.Request) {
	deviceCode, err := randomToken(12)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	userCode, err := randomToken(4)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}

	auth := DeviceAuthorization{
		DeviceCode:              deviceCode,
		UserCode:                strings.ToUpper(userCode[:8]),
		VerificationURI:         "https://github.com/login/device",
		VerificationURIComplete: "https://github.com/login/device?user_code=" + strings.ToUpper(userCode[:8]),
		ExpiresInSeconds:        int((15 * time.Minute).Seconds()),
		IntervalSeconds:         5,
	}

	g.mu.Lock()
	g.pending[auth.DeviceCode] = auth
	g.mu.Unlock()

	writeJSON(w, http.StatusAccepted, auth)
}

func (g *GitHubBroker) CompleteDeviceFlow(w http.ResponseWriter, r *http.Request) {
	var req DeviceCompletionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if strings.TrimSpace(req.DeviceCode) == "" || strings.TrimSpace(req.GitHubLogin) == "" {
		writeError(w, http.StatusBadRequest, errors.New("device_code and github_login are required"))
		return
	}

	g.mu.Lock()
	_, ok := g.pending[req.DeviceCode]
	if ok {
		delete(g.pending, req.DeviceCode)
	}
	g.mu.Unlock()
	if !ok {
		writeError(w, http.StatusNotFound, errors.New("device flow not found"))
		return
	}

	role := req.Role
	if role == "" {
		role = "developer"
	}

	session, err := g.sessions.Create(r.Context(), Principal{
		UserID: req.GitHubLogin,
		Role:   role,
	}, 12*time.Hour)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}

	writeJSON(w, http.StatusCreated, SessionResponse{
		AccessToken: session.Token,
		TokenType:   "bearer",
		UserID:      session.Principal.UserID,
		Role:        session.Principal.Role,
		ExpiresAt:   session.Principal.ExpiresAt,
	})
}

func (g *GitHubBroker) HandleCallback(w http.ResponseWriter, r *http.Request) {
	login := strings.TrimSpace(r.URL.Query().Get("login"))
	if login == "" {
		writeError(w, http.StatusBadRequest, errors.New("login query parameter is required"))
		return
	}

	role := r.URL.Query().Get("role")
	if role == "" {
		role = "developer"
	}

	session, err := g.sessions.Create(context.Background(), Principal{
		UserID: login,
		Role:   role,
	}, 12*time.Hour)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}

	writeJSON(w, http.StatusCreated, SessionResponse{
		AccessToken: session.Token,
		TokenType:   "bearer",
		UserID:      session.Principal.UserID,
		Role:        session.Principal.Role,
		ExpiresAt:   session.Principal.ExpiresAt,
	})
}

func writeJSON(w http.ResponseWriter, code int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(value)
}
