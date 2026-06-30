package auth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

// Service issues and validates session tokens and manages the admin credential.
// The admin credential defaults to the values from .env but can be changed at
// runtime; overrides are persisted in the settings table so they survive
// restarts (the .env values act as the bootstrap default).
type Service struct {
	pool     *pgxpool.Pool
	secret   []byte
	envUser  string
	envPass  string
	tokenTTL time.Duration
}

func New(pool *pgxpool.Pool, secret, adminUser, adminPass string) *Service {
	return &Service{
		pool:     pool,
		secret:   []byte(secret),
		envUser:  adminUser,
		envPass:  adminPass,
		tokenTTL: 12 * time.Hour,
	}
}

func (s *Service) setting(ctx context.Context, key string) (string, bool) {
	var v string
	err := s.pool.QueryRow(ctx, `SELECT value FROM settings WHERE key=$1`, key).Scan(&v)
	if err != nil {
		return "", false
	}
	return v, true
}

func (s *Service) putSetting(ctx context.Context, key, val string) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO settings(key,value) VALUES($1,$2)
		 ON CONFLICT(key) DO UPDATE SET value=EXCLUDED.value`, key, val)
	return err
}

// currentUser returns the active admin username (override or env default).
func (s *Service) currentUser(ctx context.Context) string {
	if v, ok := s.setting(ctx, "admin_user"); ok {
		return v
	}
	return s.envUser
}

// Authenticate verifies a username/password pair.
func (s *Service) Authenticate(ctx context.Context, user, pass string) bool {
	wantUser := s.currentUser(ctx)
	if user != wantUser {
		return false
	}
	if hash, ok := s.setting(ctx, "admin_pass_hash"); ok {
		return bcrypt.CompareHashAndPassword([]byte(hash), []byte(pass)) == nil
	}
	// Fall back to the plaintext bootstrap password from .env.
	return pass == s.envPass
}

// ChangeCredentials updates the admin username and/or password at runtime.
func (s *Service) ChangeCredentials(ctx context.Context, newUser, newPass string) error {
	if newUser != "" {
		if err := s.putSetting(ctx, "admin_user", newUser); err != nil {
			return err
		}
	}
	if newPass != "" {
		hash, err := bcrypt.GenerateFromPassword([]byte(newPass), bcrypt.DefaultCost)
		if err != nil {
			return err
		}
		if err := s.putSetting(ctx, "admin_pass_hash", string(hash)); err != nil {
			return err
		}
	}
	return nil
}

// --- Minimal HS256 JWT implementation (stdlib only) ---

type claims struct {
	Sub string `json:"sub"`
	Exp int64  `json:"exp"`
	Iat int64  `json:"iat"`
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func (s *Service) sign(signing string) string {
	mac := hmac.New(sha256.New, s.secret)
	mac.Write([]byte(signing))
	return b64(mac.Sum(nil))
}

// Issue creates a signed token for the given subject.
func (s *Service) Issue(sub string) (string, error) {
	header := b64([]byte(`{"alg":"HS256","typ":"JWT"}`))
	c := claims{Sub: sub, Iat: time.Now().Unix(), Exp: time.Now().Add(s.tokenTTL).Unix()}
	payloadJSON, _ := json.Marshal(c)
	payload := b64(payloadJSON)
	signing := header + "." + payload
	return signing + "." + s.sign(signing), nil
}

// Verify checks a token's signature and expiry, returning the subject.
func (s *Service) Verify(token string) (string, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return "", errors.New("malformed token")
	}
	signing := parts[0] + "." + parts[1]
	if !hmac.Equal([]byte(s.sign(signing)), []byte(parts[2])) {
		return "", errors.New("bad signature")
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", err
	}
	var c claims
	if err := json.Unmarshal(raw, &c); err != nil {
		return "", err
	}
	if time.Now().Unix() > c.Exp {
		return "", errors.New("token expired")
	}
	return c.Sub, nil
}

type ctxKey string

const userKey ctxKey = "user"

// Middleware enforces a valid bearer token (or ?token= for SSE/EventSource).
func (s *Service) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tok := ""
		if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
			tok = strings.TrimPrefix(h, "Bearer ")
		} else if q := r.URL.Query().Get("token"); q != "" {
			tok = q
		}
		sub, err := s.Verify(tok)
		if err != nil {
			http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
			return
		}
		ctx := context.WithValue(r.Context(), userKey, sub)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// UserFromContext returns the authenticated subject.
func UserFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(userKey).(string); ok {
		return v
	}
	return "anonymous"
}
