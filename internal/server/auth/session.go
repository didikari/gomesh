package auth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"sync"
	"time"

	"gomesh/internal/server/store"
)

const (
	SessionCookieName = "gomesh_session"
	DefaultSessionTTL = 24 * time.Hour
)

type contextKey string

const SessionContextKey contextKey = "gomesh_session"

// Session represents an authenticated web dashboard session
type Session struct {
	ID        string    `json:"id"`
	UserID    string    `json:"user_id"`
	Username  string    `json:"username"`
	Role      string    `json:"role"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

// Pending2FA represents a temporary state waiting for 6-digit OTP verification
type Pending2FA struct {
	Token     string
	User      *store.User
	ExpiresAt time.Time
}

// SessionPersistence defines storage hooks for persisting active sessions across server restarts
type SessionPersistence interface {
	SaveSession(ctx context.Context, rec store.SessionRecord) error
	DeleteSession(ctx context.Context, sessionID string) error
	LoadActiveSessions(ctx context.Context) ([]store.SessionRecord, error)
}

// SessionManager manages active user sessions in memory with optional durable SQLite persistence
type SessionManager struct {
	mu          sync.RWMutex
	sessions    map[string]*Session
	pending2FA  map[string]*Pending2FA
	ttl         time.Duration
	persistence SessionPersistence
}

// SetPersistence attaches a durable store and hydrates non-expired sessions
func (sm *SessionManager) SetPersistence(p SessionPersistence) {
	if p == nil {
		return
	}
	sm.mu.Lock()
	sm.persistence = p
	sm.mu.Unlock()

	records, err := p.LoadActiveSessions(context.Background())
	if err != nil {
		return
	}

	sm.mu.Lock()
	for _, r := range records {
		sm.sessions[r.ID] = &Session{
			ID:        r.ID,
			UserID:    r.UserID,
			Username:  r.Username,
			Role:      r.Role,
			CreatedAt: r.CreatedAt,
			ExpiresAt: r.ExpiresAt,
		}
	}
	sm.mu.Unlock()
}

// NewSessionManager creates a new thread-safe session manager
func NewSessionManager(ttl time.Duration) *SessionManager {
	if ttl <= 0 {
		ttl = DefaultSessionTTL
	}
	sm := &SessionManager{
		sessions:   make(map[string]*Session),
		pending2FA: make(map[string]*Pending2FA),
		ttl:        ttl,
	}

	// Background routine to purge expired sessions every 5 minutes
	go func() {
		ticker := time.NewTicker(5 * time.Minute)
		for range ticker.C {
			sm.purgeExpired()
		}
	}()

	return sm
}

// generateSecureToken creates a cryptographically secure random session ID
func generateSecureToken() string {
	b := make([]byte, 32)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// Create creates and stores a new session for a user
func (sm *SessionManager) Create(user *store.User) *Session {
	sm.mu.Lock()
	sessionID := generateSecureToken()
	now := time.Now().UTC()
	sess := &Session{
		ID:        sessionID,
		UserID:    user.ID,
		Username:  user.Username,
		Role:      user.Role,
		CreatedAt: now,
		ExpiresAt: now.Add(sm.ttl),
	}
	sm.sessions[sessionID] = sess
	p := sm.persistence
	sm.mu.Unlock()

	if p != nil {
		_ = p.SaveSession(context.Background(), store.SessionRecord{
			ID:        sess.ID,
			UserID:    sess.UserID,
			Username:  sess.Username,
			Role:      sess.Role,
			CreatedAt: sess.CreatedAt,
			ExpiresAt: sess.ExpiresAt,
		})
	}
	return sess
}

// Get retrieves a session if it exists and has not expired
func (sm *SessionManager) Get(sessionID string) (*Session, bool) {
	if sessionID == "" {
		return nil, false
	}
	sm.mu.RLock()
	sess, exists := sm.sessions[sessionID]
	sm.mu.RUnlock()

	if !exists {
		return nil, false
	}

	if time.Now().UTC().After(sess.ExpiresAt) {
		sm.Revoke(sessionID)
		return nil, false
	}

	return sess, true
}

// Revoke deletes a session
func (sm *SessionManager) Revoke(sessionID string) {
	sm.mu.Lock()
	delete(sm.sessions, sessionID)
	p := sm.persistence
	sm.mu.Unlock()

	if p != nil {
		_ = p.DeleteSession(context.Background(), sessionID)
	}
}

// CreatePending2FA generates a temporary token for 2FA verification (5-minute expiry)
func (sm *SessionManager) CreatePending2FA(user *store.User) string {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	token := generateSecureToken()
	sm.pending2FA[token] = &Pending2FA{
		Token:     token,
		User:      user,
		ExpiresAt: time.Now().UTC().Add(5 * time.Minute),
	}
	return token
}

// GetPending2FA checks if a pending 2FA token is valid without consuming it
func (sm *SessionManager) GetPending2FA(token string) (*store.User, bool) {
	sm.mu.RLock()
	defer sm.mu.RUnlock()
	p, ok := sm.pending2FA[token]
	if !ok {
		return nil, false
	}
	if time.Now().UTC().After(p.ExpiresAt) {
		return nil, false
	}
	return p.User, true
}

// ConsumePending2FA retrieves and removes a pending 2FA token if valid
func (sm *SessionManager) ConsumePending2FA(token string) (*store.User, bool) {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	p, ok := sm.pending2FA[token]
	if !ok {
		return nil, false
	}
	delete(sm.pending2FA, token)
	if time.Now().UTC().After(p.ExpiresAt) {
		return nil, false
	}
	return p.User, true
}

// purgeExpired removes expired sessions and pending 2FA tokens
func (sm *SessionManager) purgeExpired() {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	now := time.Now().UTC()
	for id, sess := range sm.sessions {
		if now.After(sess.ExpiresAt) {
			delete(sm.sessions, id)
		}
	}
	for id, p := range sm.pending2FA {
		if now.After(p.ExpiresAt) {
			delete(sm.pending2FA, id)
		}
	}
}

// isHTTPSRequest returns true when the client connected over TLS or an HTTPS reverse proxy
func isHTTPSRequest(r *http.Request) bool {
	if r == nil {
		return false
	}
	return r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
}

// SetCookie writes session cookie to response
func SetCookie(w http.ResponseWriter, sessionID string, ttl time.Duration) {
	SetCookieForRequest(w, nil, sessionID, ttl)
}

// SetCookieForRequest writes session cookie to response with Secure flag when served over HTTPS
func SetCookieForRequest(w http.ResponseWriter, r *http.Request, sessionID string, ttl time.Duration) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    sessionID,
		Path:     "/",
		Expires:  time.Now().Add(ttl),
		HttpOnly: true,
		Secure:   isHTTPSRequest(r),
		SameSite: http.SameSiteLaxMode,
	})
}

// ClearCookie removes session cookie from client
func ClearCookie(w http.ResponseWriter) {
	ClearCookieForRequest(w, nil)
}

// ClearCookieForRequest removes session cookie from client matching request security flags
func ClearCookieForRequest(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    "",
		Path:     "/",
		Expires:  time.Unix(0, 0),
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   isHTTPSRequest(r),
		SameSite: http.SameSiteLaxMode,
	})
}

// GetSessionFromRequest extracts session from cookie or Authorization header
func (sm *SessionManager) GetSessionFromRequest(r *http.Request) (*Session, bool) {
	// 1. Try Cookie
	if cookie, err := r.Cookie(SessionCookieName); err == nil && cookie.Value != "" {
		if sess, ok := sm.Get(cookie.Value); ok {
			return sess, true
		}
	}

	// 2. Try Authorization: Bearer <token>
	authHeader := r.Header.Get("Authorization")
	if len(authHeader) > 7 && authHeader[:7] == "Bearer " {
		token := authHeader[7:]
		if sess, ok := sm.Get(token); ok {
			return sess, true
		}
	}

	// 3. Try query param token (helpful for WebSocket browser handshakes)
	tokenParam := r.URL.Query().Get("token")
	if tokenParam != "" {
		if sess, ok := sm.Get(tokenParam); ok {
			return sess, true
		}
	}

	return nil, false
}

// RequireAuth middleware verifies that the incoming request has a valid session
func (sm *SessionManager) RequireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sess, ok := sm.GetSessionFromRequest(r)
		if !ok {
			http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
			return
		}

		ctx := context.WithValue(r.Context(), SessionContextKey, sess)
		next(w, r.WithContext(ctx))
	}
}

// RequireAdmin middleware ensures the user is an admin
func (sm *SessionManager) RequireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sess, ok := sm.GetSessionFromRequest(r)
		if !ok {
			http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
			return
		}

		if sess.Role != "admin" {
			http.Error(w, `{"error":"forbidden: admin access required"}`, http.StatusForbidden)
			return
		}

		ctx := context.WithValue(r.Context(), SessionContextKey, sess)
		next(w, r.WithContext(ctx))
	}
}

// FromContext extracts current user session from context
func FromContext(ctx context.Context) (*Session, bool) {
	sess, ok := ctx.Value(SessionContextKey).(*Session)
	return sess, ok
}
