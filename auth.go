package main

import (
	"context"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"golang.org/x/crypto/bcrypt"
	"log"
	"math/big"
	"net/http"
	"net/mail"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	sessionTTL     = 30 * 24 * time.Hour
	resendCooldown = 60 * time.Second

	verificationCodeTTL      = 10 * time.Minute
	verificationCodeMaxTries = 5
)

// passwordIterations keeps hashing tunable so the CPU can be protected on a
// small test instance. Existing hashes store their own iteration count.
func passwordIterations(cfg *Config) int {
	if cfg != nil && cfg.PBKDF2Iterations >= 1000 && cfg.PBKDF2Iterations <= 1_000_000 {
		return cfg.PBKDF2Iterations
	}
	return 60_000
}

var loginRE = regexp.MustCompile(`^[A-Za-z0-9_]{3,32}$`)

var verificationCodeRE = regexp.MustCompile(`^[0-9]{6}$`)

// generateVerificationCode returns a uniformly random 6-digit code;
// leading zeros are allowed (the code is a string, not a number).
func generateVerificationCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

// hashVerificationCode stores only a hash of the code. The pepper is the
// existing server secret; a DB dump alone should not allow brute-forcing
// 6-digit codes. Rotating the pepper invalidates pending codes (resend).
func hashVerificationCode(code, pepper string) string {
	sum := sha256.Sum256([]byte(code + "\n" + pepper))
	return hex.EncodeToString(sum[:])
}

type contextKey string

const userIDKey contextKey = "userID"

type server struct {
	pool        *pgxpool.Pool
	cfg         *Config
	hub         *notificationHub
	chatCipher  cipher.AEAD
	kvSupported bool
}

type apiError struct {
	Error string `json:"error"`
	Code  string `json:"code,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func jsonErr(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, apiError{Error: message, Code: code})
}

func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func hashPassword(password string, iterations int) (string, error) {
	_ = iterations
	// bcrypt хранит случайную соль вместе с хэшем ($2a$10$...).
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(hash), nil
}

func verifyPassword(stored, password string) bool {
	// kittee.users: bcrypt-хэш со солью ($2a/$2b/$2y).
	if strings.HasPrefix(stored, "$2") {
		if strings.HasPrefix(stored, "$2y$") {
			stored = "$2a$" + stored[4:]
		}
		return bcrypt.CompareHashAndPassword([]byte(stored), []byte(password)) == nil
	}
	// Совместимость с legacy PBKDF2 из старой Kittee Plus.
	parts := strings.Split(stored, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2_sha256" {
		return false
	}
	iterations := 0
	if _, err := fmt.Sscanf(parts[1], "%d", &iterations); err != nil || iterations <= 0 {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[2])
	if err != nil {
		return false
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[3])
	if err != nil {
		return false
	}
	got, err := pbkdf2.Key(sha256.New, password, salt, iterations, len(want))
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(got, want) == 1
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

type registerRequest struct {
	Email    string `json:"email"`
	Login    string `json:"login"`
	Password string `json:"password"`
}

func (s *server) handleRegister(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.RegistrationEnabled {
		reason := s.cfg.RegistrationDisabledReason
		if reason == "" {
			reason = "registration is disabled"
		}
		jsonErr(w, http.StatusForbidden, "registration_disabled", reason)
		return
	}

	var req registerRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonErr(w, http.StatusBadRequest, "bad_request", "invalid JSON body")
		return
	}
	req.Email = strings.ToLower(strings.TrimSpace(req.Email))
	req.Login = strings.TrimSpace(req.Login)

	if addr, err := mail.ParseAddress(req.Email); err != nil || addr.Address != req.Email {
		jsonErr(w, http.StatusBadRequest, "invalid_email", "invalid email address")
		return
	}
	if !loginRE.MatchString(req.Login) {
		jsonErr(w, http.StatusBadRequest, "invalid_login", "login must be 3-32 chars: letters, digits, underscore")
		return
	}
	if len(req.Password) < 8 {
		jsonErr(w, http.StatusBadRequest, "weak_password", "password must be at least 8 characters")
		return
	}

	passwordHash, err := hashPassword(req.Password, passwordIterations(s.cfg))
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not hash password")
		return
	}
	token, err := randomToken()
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not generate token")
		return
	}
	code, err := generateVerificationCode()
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not generate code")
		return
	}
	codeHash := hashVerificationCode(code, s.cfg.ChatEncryptionKey)

	var userID int64
	err = s.pool.QueryRow(r.Context(), `
		INSERT INTO users (email, username, displayusername, password, verification_token, verification_sent_at,
		                   verification_code_hash, verification_code_sent_at)
		VALUES ($1, '@' || $2, $2, $3, $4, now(), $5, now())
		RETURNING id`,
		req.Email, req.Login, passwordHash, token, codeHash).Scan(&userID)
	if err != nil {
		if isUniqueViolation(err) {
			jsonErr(w, http.StatusConflict, "conflict", "email or login already in use")
			return
		}
		log.Printf("register insert: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not create user")
		return
	}

	sendVerificationMailAsync(s.cfg.SMTP, s.cfg.VerifyURL, req.Email, token, code)

	writeJSON(w, http.StatusCreated, map[string]any{
		"status":  "ok",
		"user_id": userID,
	})
}

type loginRequest struct {
	Identifier string `json:"identifier"`
	Password   string `json:"password"`
}

func (s *server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonErr(w, http.StatusBadRequest, "bad_request", "invalid JSON body")
		return
	}
	identifier := strings.TrimSpace(req.Identifier)
	if !strings.HasPrefix(identifier, "@") {
		identifier = "@" + identifier
	}
	identifier = strings.ToLower(identifier)
	if identifier == "@" || req.Password == "" {
		jsonErr(w, http.StatusBadRequest, "bad_request", "identifier and password are required")
		return
	}

	var userID int64
	var passwordHash string
	var emailVerified, banned bool
	var _kv bool
	var email, login string
	var avatarURL, bannedReason *string
	err := s.pool.QueryRow(r.Context(), `
		SELECT u.id, COALESCE(u.password, ''), u.email_verified, COALESCE(u.email, ''), ltrim(u.username, '@'), COALESCE(u.avatar_url, '/assets/noavatar.png'),
		       COALESCE(a.is_banned, false), a.banned_reason, `+s.kvExpr("u")+`
		FROM users u
		LEFT JOIN advcusers a ON a.user_id = u.id
		WHERE (lower(u.username) = $1 OR lower(u.email) = $2) AND COALESCE(u.is_bot, false) = false
		ORDER BY u.id LIMIT 1`, identifier, strings.ToLower(strings.TrimSpace(req.Identifier))).
		Scan(&userID, &passwordHash, &emailVerified, &email, &login, &avatarURL, &banned, &bannedReason, &_kv)
	if errors.Is(err, pgx.ErrNoRows) {
		jsonErr(w, http.StatusUnauthorized, "invalid_credentials", "invalid login or password")
		return
	}
	if err != nil {
		log.Printf("login query: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not log in")
		return
	}
	if !verifyPassword(passwordHash, req.Password) {
		jsonErr(w, http.StatusUnauthorized, "invalid_credentials", "invalid login or password")
		return
	}
	if banned {
		reason := "account is banned"
		if bannedReason != nil && *bannedReason != "" {
			reason = *bannedReason
		}
		jsonErr(w, http.StatusForbidden, "account_banned", reason)
		return
	}
	// Аккаунты без почты (например, перенесённые из Kittee) пускаем в аккаунт:
	// клиент увидит email_missing=true и автоматически попросит указать почту.
	if s.cfg.RequireEmailVerification && !emailVerified && strings.TrimSpace(email) != "" {
		jsonErr(w, http.StatusForbidden, "email_not_verified", "verify your email before using Kittee Plus")
		return
	}

	token, err := randomToken()
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not create session")
		return
	}
	expiresAt := time.Now().Add(sessionTTL)
	if _, err := s.pool.Exec(r.Context(), `
		INSERT INTO sessions (token_hash, user_id, expires_at)
		VALUES ($1, $2, $3)`, hashToken(token), userID, expiresAt); err != nil {
		log.Printf("session insert: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not create session")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"token":      token,
		"expires_at": expiresAt,
		"user": map[string]any{
			"id":             userID,
			"email":          email,
			"email_missing":  strings.TrimSpace(email) == "",
			"login":          login,
			"email_verified": emailVerified,
			"avatar_url":     avatarURL,
		},
	})
}

func (s *server) handleVerifyEmail(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	if token == "" {
		jsonErr(w, http.StatusBadRequest, "invalid_token", "token is required")
		return
	}
	tag, err := s.pool.Exec(r.Context(), `
		UPDATE users
		SET email_verified = true, verified = true, verification_token = NULL, verification_sent_at = NULL
		WHERE verification_token = $1 AND email_verified = false`, token)
	if err != nil {
		log.Printf("verify update: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not verify email")
		return
	}
	if tag.RowsAffected() == 0 {
		jsonErr(w, http.StatusBadRequest, "invalid_token", "token is invalid or already used")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"status":  "ok",
		"message": "email verified",
	})
}

type verifyCodeRequest struct {
	Email string `json:"email"`
	Code  string `json:"code"`
}

// handleVerifyCode confirms the email by a 6-digit code sent by e-mail.
// On success it also issues a session, so a mobile client can continue
// without a separate login.
func (s *server) handleVerifyCode(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "POST required")
		return
	}
	var req verifyCodeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonErr(w, http.StatusBadRequest, "bad_request", "invalid JSON body")
		return
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	code := strings.TrimSpace(req.Code)
	if email == "" || !verificationCodeRE.MatchString(code) {
		jsonErr(w, http.StatusBadRequest, "invalid_request", "email and a 6-digit code are required")
		return
	}

	var (
		userID     int64
		verified   bool
		banned     bool
		codeHash   *string
		codeSentAt *time.Time
		attempts   int
	)
	err := s.pool.QueryRow(r.Context(), `
		SELECT u.id, u.email_verified, COALESCE(a.is_banned, false),
		       u.verification_code_hash, u.verification_code_sent_at,
		       u.verification_code_attempts
		FROM users u
		LEFT JOIN advcusers a ON a.user_id = u.id
		WHERE u.email = $1`, email).Scan(&userID, &verified, &banned, &codeHash, &codeSentAt, &attempts)
	if errors.Is(err, pgx.ErrNoRows) {
		// Не раскрываем, существует ли аккаунт.
		jsonErr(w, http.StatusBadRequest, "invalid_code", "code is invalid or expired")
		return
	}
	if err != nil {
		log.Printf("verifycode query: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not verify email")
		return
	}
	if verified {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "message": "email already verified"})
		return
	}
	if banned {
		jsonErr(w, http.StatusForbidden, "account_banned", "account is banned")
		return
	}
	if codeHash == nil || codeSentAt == nil || time.Since(*codeSentAt) > verificationCodeTTL {
		jsonErr(w, http.StatusBadRequest, "code_expired", "verification code is missing or expired; request a new one")
		return
	}
	if attempts >= verificationCodeMaxTries {
		jsonErr(w, http.StatusTooManyRequests, "too_many_attempts", "too many attempts; request a new code")
		return
	}
	if subtle.ConstantTimeCompare([]byte(*codeHash), []byte(hashVerificationCode(code, s.cfg.ChatEncryptionKey))) != 1 {
		if _, err := s.pool.Exec(r.Context(), `
			UPDATE users SET verification_code_attempts = verification_code_attempts + 1
			WHERE id = $1`, userID); err != nil {
			log.Printf("verifycode attempts update: %v", err)
		}
		jsonErr(w, http.StatusBadRequest, "invalid_code", "code is invalid")
		return
	}

	token, err := randomToken()
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not generate token")
		return
	}
	expiresAt := time.Now().Add(sessionTTL)

	tx, err := s.pool.Begin(r.Context())
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not start transaction")
		return
	}
	defer tx.Rollback(r.Context())

	if _, err := tx.Exec(r.Context(), `
		UPDATE users
		SET email_verified = true, verified = true, verification_token = NULL,
		    verification_sent_at = NULL, verification_code_hash = NULL,
		    verification_code_sent_at = NULL, verification_code_attempts = 0
		WHERE id = $1`, userID); err != nil {
		log.Printf("verifycode verify update: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not verify email")
		return
	}
	if _, err := tx.Exec(r.Context(), `
		INSERT INTO sessions (token_hash, user_id, expires_at)
		VALUES ($1, $2, $3)`, hashToken(token), userID, expiresAt); err != nil {
		log.Printf("verifycode session insert: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not create session")
		return
	}
	var login, avatarURL string
	if err := tx.QueryRow(r.Context(), `
		SELECT ltrim(username, '@'), COALESCE(avatar_url, '/assets/noavatar.png')
		FROM users WHERE id = $1`, userID).Scan(&login, &avatarURL); err != nil {
		log.Printf("verifycode user query: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not load user")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		log.Printf("verifycode commit: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not verify email")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"status":     "ok",
		"message":    "email verified",
		"token":      token,
		"expires_at": expiresAt,
		"user": map[string]any{
			"id":             userID,
			"email":          email,
			"email_missing":  false,
			"login":          login,
			"email_verified": true,
			"avatar_url":     avatarURL,
		},
	})
}

type resendRequest struct {
	Email string `json:"email"`
}

func (s *server) handleResendVerification(w http.ResponseWriter, r *http.Request) {
	var req resendRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonErr(w, http.StatusBadRequest, "bad_request", "invalid JSON body")
		return
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))

	var userID int64
	var verified bool
	var sentAt *time.Time
	err := s.pool.QueryRow(r.Context(), `
		SELECT id, email_verified, verification_sent_at FROM users WHERE email = $1`, email).
		Scan(&userID, &verified, &sentAt)
	if errors.Is(err, pgx.ErrNoRows) || verified {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
		return
	}
	if err != nil {
		log.Printf("resend query: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not resend verification")
		return
	}
	if sentAt != nil && time.Since(*sentAt) < resendCooldown {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
		return
	}

	token, err := randomToken()
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not generate token")
		return
	}
	code, err := generateVerificationCode()
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not generate code")
		return
	}
	codeHash := hashVerificationCode(code, s.cfg.ChatEncryptionKey)
	if _, err := s.pool.Exec(r.Context(), `
		UPDATE users SET verification_token = $1, verification_sent_at = now(),
		                verification_code_hash = $2, verification_code_sent_at = now(),
		                verification_code_attempts = 0
		WHERE id = $3`, token, codeHash, userID); err != nil {
		log.Printf("resend update: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not resend verification")
		return
	}
	sendVerificationMailAsync(s.cfg.SMTP, s.cfg.VerifyURL, email, token, code)
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

type doINeedToVerifyEmailResponse struct {
	NeedVerify              bool       `json:"need_verify"`
	VerificationRequestedAt *time.Time `json:"verification_requested_at,omitempty"`
}

// handleDoINeedToVerifyEmail сообщает, нужно ли аккаунту подтверждение почты,
// и время, когда появилась просьба о верификации. Если подтверждение нужно,
// письмо отправляется сразу же. В режиме без почты всегда возвращает false.
func (s *server) handleDoINeedToVerifyEmail(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.RequireEmailVerification || !smtpConfigured(s.cfg.SMTP) {
		writeJSON(w, http.StatusOK, doINeedToVerifyEmailResponse{NeedVerify: false})
		return
	}

	var email string
	if r.Method == http.MethodPost {
		var req struct {
			Email string `json:"email"`
		}
		if r.Body != nil {
			_ = json.NewDecoder(r.Body).Decode(&req)
		}
		email = strings.ToLower(strings.TrimSpace(req.Email))
	}
	if email == "" {
		email = strings.ToLower(strings.TrimSpace(r.URL.Query().Get("email")))
	}
	// Если передан Bearer-токен сессии, берём email из аккаунта.
	if header := r.Header.Get("Authorization"); strings.HasPrefix(header, "Bearer ") && email == "" {
		token := strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
		if token != "" {
			var sessionEmail string
			err := s.pool.QueryRow(r.Context(), `
				SELECT u.email FROM sessions s JOIN users u ON u.id = s.user_id
				WHERE s.token_hash = $1 AND s.expires_at > now()`, hashToken(token)).Scan(&sessionEmail)
			if err == nil {
				email = sessionEmail
			} else if !errors.Is(err, pgx.ErrNoRows) {
				log.Printf("doineedtoreverifyemail session query: %v", err)
				jsonErr(w, http.StatusInternalServerError, "internal", "could not check verification")
				return
			}
		}
	}
	if email == "" {
		writeJSON(w, http.StatusOK, doINeedToVerifyEmailResponse{NeedVerify: false})
		return
	}

	var userID int64
	var emailVerified, banned bool
	err := s.pool.QueryRow(r.Context(), `
		SELECT u.id, u.email_verified, COALESCE(a.is_banned, false)
		FROM users u LEFT JOIN advcusers a ON a.user_id = u.id
		WHERE u.email = $1`, email).Scan(&userID, &emailVerified, &banned)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && (emailVerified || banned)) {
		writeJSON(w, http.StatusOK, doINeedToVerifyEmailResponse{NeedVerify: false})
		return
	}
	if err != nil {
		log.Printf("doineedtoreverifyemail query: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not check verification")
		return
	}

	token, err := randomToken()
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not generate token")
		return
	}
	code, err := generateVerificationCode()
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not generate code")
		return
	}
	codeHash := hashVerificationCode(code, s.cfg.ChatEncryptionKey)
	var sentAt time.Time
	if err := s.pool.QueryRow(r.Context(), `
		UPDATE users SET verification_token = $1, verification_sent_at = now(),
		                verification_code_hash = $2, verification_code_sent_at = now(),
		                verification_code_attempts = 0
		WHERE id = $3 RETURNING verification_sent_at`, token, codeHash, userID).Scan(&sentAt); err != nil {
		log.Printf("doineedtoreverifyemail update: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not request verification")
		return
	}
	sendVerificationMailAsync(s.cfg.SMTP, s.cfg.VerifyURL, email, token, code)
	writeJSON(w, http.StatusOK, doINeedToVerifyEmailResponse{
		NeedVerify:              true,
		VerificationRequestedAt: &sentAt,
	})
}

func (s *server) authenticateBearer(w http.ResponseWriter, r *http.Request) (userID int64, banned bool, bannedReason *string, ok bool) {
	header := r.Header.Get("Authorization")
	if !strings.HasPrefix(header, "Bearer ") {
		jsonErr(w, http.StatusUnauthorized, "unauthorized", "Bearer token required")
		return 0, false, nil, false
	}
	token := strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
	if token == "" {
		jsonErr(w, http.StatusUnauthorized, "unauthorized", "Bearer token required")
		return 0, false, nil, false
	}

	var isBot bool
	err := s.pool.QueryRow(r.Context(), `
		SELECT u.id, COALESCE(a.is_banned, false), a.banned_reason, COALESCE(u.is_bot, false)
		FROM users u
		LEFT JOIN advcusers a ON a.user_id = u.id
		WHERE u.id = COALESCE(
			(SELECT s.user_id FROM sessions s WHERE s.token_hash = $1 AND s.expires_at > now() LIMIT 1),
			(SELECT t.user_id FROM mcp_tokens t WHERE t.token_hash = $1 AND t.revoked_at IS NULL LIMIT 1)
		)`, hashToken(token)).
		Scan(&userID, &banned, &bannedReason, &isBot)
	if errors.Is(err, pgx.ErrNoRows) {
		jsonErr(w, http.StatusUnauthorized, "invalid_session", "session is invalid or expired")
		return 0, false, nil, false
	}
	if err != nil {
		log.Printf("auth query: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not authenticate")
		return 0, false, nil, false
	}
	// Отмечаем использование MCP/бот-токена (для обычных сессий — 0 строк).
	_, _ = s.pool.Exec(r.Context(), `UPDATE mcp_tokens SET last_used_at = now() WHERE token_hash = $1 AND revoked_at IS NULL`, hashToken(token))
	return userID, banned, bannedReason, true
}

// isSelfProfileOrMe разрешает забаненному читать только свой профиль/мейл.
func isSelfProfileOrMe(path string, userID int64) bool {
	p := strings.TrimPrefix(path, "/api/v1")
	p = strings.TrimPrefix(p, "/api")
	if p == "/me" {
		return true
	}
	const prefix = "/users/"
	if !strings.HasPrefix(p, prefix) || !strings.HasSuffix(p, "/profile") {
		return false
	}
	raw := strings.TrimSuffix(strings.TrimPrefix(p, prefix), "/profile")
	raw = strings.TrimPrefix(raw, "@")
	id, err := strconv.ParseInt(raw, 10, 64)
	return err == nil && id == userID
}

func (s *server) withAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, banned, bannedReason, ok := s.authenticateBearer(w, r)
		if !ok {
			return
		}
		if banned && !isSelfProfileOrMe(r.URL.Path, userID) {
			reason := "account is banned"
			if bannedReason != nil && *bannedReason != "" {
				reason = *bannedReason
			}
			jsonErr(w, http.StatusForbidden, "account_banned", reason)
			return
		}
		ctx := context.WithValue(r.Context(), userIDKey, userID)
		next(w, r.WithContext(ctx))
	}
}

// withAuthAllowBanned нужен для поддержки/апелляций: забаненному разрешено
// писать админам и читать историю обращений, но не постить/писать в чаты.
func (s *server) withAuthAllowBanned(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, _, _, ok := s.authenticateBearer(w, r)
		if !ok {
			return
		}
		ctx := context.WithValue(r.Context(), userIDKey, userID)
		next(w, r.WithContext(ctx))
	}
}

func (s *server) handleMe(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(userIDKey).(int64)
	var email, login, displayName string
	var emailVerified, isBot, kv bool
	var botKind *string
	var admin, moder, verifica, maxed, kitteeAccount, advancedBanner bool
	var isBanned, isMuted bool
	var bannedReason, mutedReason *string
	var mutedUntil *time.Time
	var banner, avatarURL *string
	err := s.pool.QueryRow(r.Context(), `
		SELECT COALESCE(u.email, ''), ltrim(u.username, '@'), COALESCE(u.displayusername, ltrim(u.username, '@')),
		       u.email_verified, COALESCE(u.avatar_url, '/assets/noavatar.png'), COALESCE(u.is_bot, false), u.bot_kind,
		       COALESCE(a.is_admin, false), COALESCE(a.is_moder, false),
		       COALESCE(a.verifica, false), COALESCE(a.maxed_verifica, false),
		       COALESCE(a.kittee_account, false), COALESCE(a.have_advanced_banner, false),
		       COALESCE(a.is_banned, false), a.banned_reason,
		       COALESCE(a.muted, false), a.muted_until, a.muted_reason,
		       a.banner, `+s.kvExpr("u")+`
		FROM users u LEFT JOIN advcusers a ON a.user_id = u.id
		WHERE u.id = $1`, userID).
		Scan(&email, &login, &displayName, &emailVerified, &avatarURL, &isBot, &botKind, &admin, &moder, &verifica, &maxed, &kitteeAccount, &advancedBanner,
			&isBanned, &bannedReason, &isMuted, &mutedUntil, &mutedReason,
			&banner, &kv)
	if err != nil {
		log.Printf("me query: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not load profile")
		return
	}

	badges := []string{}
	if admin {
		badges = append(badges, "/assets/badge/Admin.png")
	}
	if moder {
		badges = append(badges, "/assets/badge/Moderator.png")
	}
	if verifica {
		badges = append(badges, "/assets/badge/Verified.png")
	}
	if maxed {
		badges = append(badges, "/assets/badge/MaxVerified.png")
	}
	if kitteeAccount {
		badges = append(badges, "/assets/badge/KitteeAccount.png")
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"id":               userID,
		"email":            email,
		"email_missing":    strings.TrimSpace(email) == "",
		"login":            login,
		"display_name":     displayName,
		"email_verified":   emailVerified,
		"is_bot":           isBot,
		"bot_kind":         botKind,
		"kv":               kv,
		"original_kv_user": kv,
		"account_migrated": kv,
		"avatar_url":       avatarURL,
		"badges":           badges,
		"is_admin":         admin,
		"is_banned":        isBanned,
		"banned_reason":    bannedReason,
		"is_muted":         isMuted,
		"muted_until":      mutedUntil,
		"muted_reason":     mutedReason,
		"advanced_banner":  advancedBanner,
		"banner":           banner,
	})
}

func (s *server) handleMeUpdate(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(userIDKey).(int64)
	var req struct {
		DisplayName *string `json:"display_name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonErr(w, http.StatusBadRequest, "bad_request", "invalid JSON body")
		return
	}
	if req.DisplayName == nil {
		jsonErr(w, http.StatusBadRequest, "bad_request", "display_name is required")
		return
	}
	name := strings.TrimSpace(*req.DisplayName)
	if name == "" || len([]rune(name)) > 64 {
		jsonErr(w, http.StatusBadRequest, "invalid_display_name", "display_name must be 1-64 characters")
		return
	}
	tag, err := s.pool.Exec(r.Context(), `
		UPDATE users SET displayusername = $2, name = $3, updated_at = now() WHERE id = $1`, userID, name, name)
	if err != nil {
		log.Printf("me update: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not update profile")
		return
	}
	if tag.RowsAffected() == 0 {
		jsonErr(w, http.StatusNotFound, "not_found", "user not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "display_name": name})
}

// handleMeEmail добавляет или меняет почту текущего аккаунта и отправляет письмо
// для подтверждения. Нужен аккаунтам без почты (например, перенесённым из Kittee).
func (s *server) handleMeEmail(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(userIDKey).(int64)
	var req struct {
		Email string `json:"email"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonErr(w, http.StatusBadRequest, "bad_request", "invalid JSON body")
		return
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	if addr, err := mail.ParseAddress(email); err != nil || addr.Address != email {
		jsonErr(w, http.StatusBadRequest, "invalid_email", "invalid email address")
		return
	}
	token, err := randomToken()
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not generate token")
		return
	}
	code, err := generateVerificationCode()
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not generate code")
		return
	}
	codeHash := hashVerificationCode(code, s.cfg.ChatEncryptionKey)
	tag, err := s.pool.Exec(r.Context(), `
		UPDATE users
		SET email = $2, email_verified = false, verification_token = $3,
		    verification_sent_at = now(),
		    verification_code_hash = $4, verification_code_sent_at = now(),
		    verification_code_attempts = 0, updated_at = now()
		WHERE id = $1`, userID, email, token, codeHash)
	if err != nil {
		if isUniqueViolation(err) {
			jsonErr(w, http.StatusConflict, "conflict", "email already in use")
			return
		}
		log.Printf("me email update: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not update email")
		return
	}
	if tag.RowsAffected() == 0 {
		jsonErr(w, http.StatusNotFound, "not_found", "user not found")
		return
	}
	sent := false
	if smtpConfigured(s.cfg.SMTP) {
		sendVerificationMailAsync(s.cfg.SMTP, s.cfg.VerifyURL, email, token, code)
		sent = true
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok", "email": email, "email_verified": false, "verification_sent": sent,
	})
}

func (s *server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(userIDKey).(int64)
	var req struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonErr(w, http.StatusBadRequest, "bad_request", "invalid JSON body")
		return
	}
	if len(req.NewPassword) < 8 {
		jsonErr(w, http.StatusBadRequest, "weak_password", "new password must be at least 8 characters")
		return
	}
	var currentHash string
	if err := s.pool.QueryRow(r.Context(), `
		SELECT COALESCE(password, '') FROM users WHERE id = $1`, userID).Scan(&currentHash); err != nil {
		log.Printf("password change lookup: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not load account")
		return
	}
	if !verifyPassword(currentHash, req.CurrentPassword) {
		jsonErr(w, http.StatusBadRequest, "invalid_current_password", "current password is incorrect")
		return
	}
	newHash, err := hashPassword(req.NewPassword, passwordIterations(s.cfg))
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not hash password")
		return
	}
	if _, err := s.pool.Exec(r.Context(), `
		UPDATE users SET password = $2, updated_at = now() WHERE id = $1`, userID, newHash); err != nil {
		log.Printf("password change update: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not change password")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

type createPostRequest struct {
	Body        string  `json:"body"`
	ImageIDs    []int64 `json:"image_ids"`
	GroupID     *int64  `json:"group_id"`
	AIGenerated bool    `json:"ai_generated"`
	Markdown    *bool   `json:"markdown"`
}

func (s *server) handleCreatePost(w http.ResponseWriter, r *http.Request) {
	// Публикации создаются только из мобильного приложения Kittee.
	// Браузерные запросы (с Origin/Referer) с компьютера запрещены.
	if r.Header.Get("Origin") != "" || r.Header.Get("Referer") != "" {
		jsonErr(w, http.StatusForbidden, "posts_mobile_only", "posts can only be created from the mobile app")
		return
	}
	userID := r.Context().Value(userIDKey).(int64)
	if muted, reason, until, err := s.checkMuted(r.Context(), userID); err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not check moderation")
		return
	} else if muted {
		writeMutedError(w, reason, until)
		return
	}
	var req createPostRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonErr(w, http.StatusBadRequest, "bad_request", "invalid JSON body")
		return
	}
	body := strings.TrimSpace(req.Body)
	if body == "" || len(body) > 10_000 {
		jsonErr(w, http.StatusBadRequest, "invalid_body", "body must be 1-10000 characters")
		return
	}
	if len(req.ImageIDs) > 4 {
		jsonErr(w, http.StatusBadRequest, "too_many_images", "up to 4 images per post")
		return
	}
	clientCommand, handled := clientUpdateForPost(body)
	clientCommands := clientCommandsForPost(body)
	markdownEnabled := true
	if req.Markdown != nil {
		markdownEnabled = *req.Markdown
	}
	var postID int64
	var createdAt time.Time
	err := s.pool.QueryRow(r.Context(), `
		INSERT INTO posts (user_id, body, group_id, ai_generated, markdown_enabled)
		VALUES ($1, $2, $3, $4, $5) RETURNING id, created_at`,
		userID, body, req.GroupID, req.AIGenerated, markdownEnabled).
		Scan(&postID, &createdAt)
	if err != nil {
		log.Printf("create post: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not create post")
		return
	}
	for _, imageID := range req.ImageIDs {
		_, _ = s.pool.Exec(r.Context(), `
			UPDATE post_images SET post_id = $1
			WHERE id = $2 AND uploader_id = $3 AND post_id IS NULL`, postID, imageID, userID)
	}
	response := map[string]any{
		"id": postID, "user_id": userID, "body": body, "body_html": renderPostBody(body, markdownEnabled),
		"created_at":       createdAt,
		"ai_generated":     req.AIGenerated,
		"markdown_enabled": markdownEnabled,
	}
	if handled {
		response["client_command"] = clientCommand
	}
	if len(clientCommands) > 0 {
		response["client_commands"] = clientCommands
	}
	writeJSON(w, http.StatusCreated, response)
}
