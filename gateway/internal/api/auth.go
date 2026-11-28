package api

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/Glide28/go_hw_09/ledger"
	"golang.org/x/crypto/bcrypt"
)

type authService struct {
	secret []byte
	db     *sql.DB
}

type credentials struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	if s.auth == nil {
		writeError(w, http.StatusServiceUnavailable, "account store not configured")
		return
	}
	var request credentials
	if err := decodeJSON(r, &request); err != nil || !validCredentials(request) {
		writeError(w, http.StatusBadRequest, "valid email and password of at least 8 characters are required")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(request.Password), bcrypt.DefaultCost)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	email := strings.ToLower(strings.TrimSpace(request.Email))
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		writeServiceError(w, err)
		return
	}
	result, err := s.auth.db.ExecContext(r.Context(), `
		INSERT INTO accounts(id, email, password_hash) VALUES ($1, $2, $3)
		ON CONFLICT(email) DO NOTHING`, hex.EncodeToString(id[:]), email, hash)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	count, err := result.RowsAffected()
	if err != nil {
		writeServiceError(w, err)
		return
	}
	if count == 0 {
		writeError(w, http.StatusConflict, "user already exists")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"email": email})
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	if s.auth == nil {
		writeError(w, http.StatusServiceUnavailable, "account store not configured")
		return
	}
	var request credentials
	if err := decodeJSON(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid credentials")
		return
	}
	email := strings.ToLower(strings.TrimSpace(request.Email))
	var owner string
	var hash []byte
	err := s.auth.db.QueryRowContext(r.Context(),
		`SELECT id, password_hash FROM accounts WHERE email = $1`, email).Scan(&owner, &hash)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		writeServiceError(w, err)
		return
	}
	if errors.Is(err, sql.ErrNoRows) || bcrypt.CompareHashAndPassword(hash, []byte(request.Password)) != nil {
		writeError(w, http.StatusUnauthorized, "invalid credentials")
		return
	}
	token, err := s.auth.token(owner, time.Now().Add(24*time.Hour))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"token": token})
}

func validCredentials(value credentials) bool {
	return strings.Contains(value.Email, "@") && len(value.Password) >= 8 && len(value.Password) <= 72
}

func (a *authService) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := r.Header.Get("Authorization")
		if !strings.HasPrefix(header, "Bearer ") {
			writeError(w, http.StatusUnauthorized, "valid bearer token is required")
			return
		}
		owner, err := a.verify(strings.TrimPrefix(header, "Bearer "))
		if err != nil {
			writeError(w, http.StatusUnauthorized, "valid bearer token is required")
			return
		}
		next.ServeHTTP(w, r.WithContext(ledger.WithOwner(r.Context(), owner)))
	})
}

func (a *authService) token(subject string, expiresAt time.Time) (string, error) {
	header, _ := json.Marshal(map[string]string{"alg": "HS256", "typ": "JWT"})
	payload, err := json.Marshal(map[string]any{"sub": subject, "exp": expiresAt.Unix()})
	if err != nil {
		return "", err
	}
	unsigned := encodePart(header) + "." + encodePart(payload)
	return unsigned + "." + a.sign(unsigned), nil
}

func (a *authService) verify(token string) (string, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 || !hmac.Equal([]byte(parts[2]), []byte(a.sign(parts[0]+"."+parts[1]))) {
		return "", errors.New("invalid token signature")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", err
	}
	var claims struct {
		Exp int64  `json:"exp"`
		Sub string `json:"sub"`
	}
	if json.Unmarshal(payload, &claims) != nil || claims.Exp <= time.Now().Unix() {
		return "", errors.New("token expired")
	}
	if id, err := hex.DecodeString(claims.Sub); err != nil || len(id) != 16 {
		return "", errors.New("invalid account ID")
	}
	return claims.Sub, nil
}

func OpenAccountStore(ctx context.Context, databaseURL string) (*sql.DB, error) {
	db, err := sql.Open("pgx", databaseURL)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(10)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

func (a *authService) sign(value string) string {
	mac := hmac.New(sha256.New, a.secret)
	_, _ = mac.Write([]byte(value))
	return encodePart(mac.Sum(nil))
}

func encodePart(value []byte) string { return base64.RawURLEncoding.EncodeToString(value) }
