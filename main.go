package main

import (
	"context"
	"encoding/xml"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// PublicConfig is the Kittee Plus configuration exposed via GET /config.
type PublicConfig struct {
	Service                    string `json:"service"`
	APIVersion                 string `json:"api_version"`
	APIBase                    string `json:"api_base"`
	OfficialInstance           bool   `json:"official_instance"`
	KVSupported                bool   `json:"kv_supported"`
	InstanceName               string `json:"instance_name"`
	RegistrationEnabled        bool   `json:"registration_enabled"`
	RequireEmailVerification   bool   `json:"require_email_verification"`
	RegistrationDisabledReason string `json:"registration_disabled_reason"`
}

// Config holds the settings loaded from variba.plist.
type Config struct {
	InstanceName string

	DBHost     string
	DBPort     string
	DBUser     string
	DBPassword string
	DBName     string
	DBSSLMode  string

	Port       string
	AppBaseURL string
	VerifyURL  string

	PBKDF2Iterations int

	RegistrationEnabled        bool   `json:"registration_enabled"`
	RequireEmailVerification   bool   `json:"require_email_verification"`
	RegistrationDisabledReason string `json:"registration_disabled_reason"`

	SMTP SMTPConfig

	ChatEncryptionKey string
}

// loadPlist reads the simple XML plist config into cfg.
func loadPlist(path string, cfg *Config) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	decoder := xml.NewDecoder(f)
	var key string
	for {
		tok, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		start, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch start.Name.Local {
		case "key":
			var k string
			if err := decoder.DecodeElement(&k, &start); err != nil {
				return err
			}
			key = strings.TrimSpace(k)
		case "true", "false":
			value := start.Name.Local == "true"
			switch key {
			case "RegistrationEnabled":
				cfg.RegistrationEnabled = value
			case "RequireEmailVerification":
				cfg.RequireEmailVerification = value
			}
			key = ""
		case "string":
			var s string
			if err := decoder.DecodeElement(&s, &start); err != nil {
				return err
			}
			switch key {
			case "InstanceName":
				cfg.InstanceName = s
			case "DBHost":
				cfg.DBHost = s
			case "DBPort":
				cfg.DBPort = s
			case "DBUser":
				cfg.DBUser = s
			case "DBPassword":
				cfg.DBPassword = s
			case "DBName":
				cfg.DBName = s
			case "DBSSLMode":
				cfg.DBSSLMode = s
			case "Port":
				cfg.Port = s
			case "AppBaseURL":
				cfg.AppBaseURL = s
			case "VerifyURL":
				cfg.VerifyURL = s
			case "SMTPHost":
				cfg.SMTP.Host = s
			case "SMTPPort":
				cfg.SMTP.Port = s
			case "SMTPUser":
				cfg.SMTP.User = s
			case "SMTPPass":
				cfg.SMTP.Pass = s
			case "SMTPFromName":
				cfg.SMTP.FromName = s
			case "SMTPFromEmail":
				cfg.SMTP.FromEmail = s
			case "RegistrationDisabledReason":
				cfg.RegistrationDisabledReason = s
			case "ChatEncryptionKey":
				cfg.ChatEncryptionKey = s
			}
			key = ""
		case "integer":
			var raw string
			if err := decoder.DecodeElement(&raw, &start); err != nil {
				return err
			}
			if n, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil && key == "PBKDF2Iterations" {
				cfg.PBKDF2Iterations = n
			}
			key = ""
		}
	}
	return nil
}

const maxRequestBody = 1 << 20 // 1 MiB

const apiVersion = "v1"

// apiV1 — объявленный API V1: /api/v1/... — канонический префикс,
// /api/... оставлен как совместимый алиас. В ответах всегда есть версия.
func apiV1(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-KitteePlus-API-Version", apiVersion)
		if r.URL.Path == "/api/v1" || strings.HasPrefix(r.URL.Path, "/api/v1/") {
			r2 := r.Clone(r.Context())
			r2.URL.Path = "/api" + strings.TrimPrefix(r.URL.Path, "/api/v1")
			if r.URL.RawPath != "" {
				r2.URL.RawPath = "/api" + strings.TrimPrefix(r.URL.RawPath, "/api/v1")
			}
			r = r2
		}
		next.ServeHTTP(w, r)
	})
}

// withAPIGuards limits request size and gives every handler a bounded context.
func withAPIGuards(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// WebSocket-соединение живёт дольше 5 секунд и не имеет обычного тела запроса.
		if r.URL.Path == "/api/ws" || r.URL.Path == "/api/v1/ws" {
			next.ServeHTTP(w, r)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		r = r.WithContext(ctx)
		if r.Body != nil {
			r.Body = http.MaxBytesReader(w, r.Body, maxRequestBody)
		}
		next.ServeHTTP(w, r)
	})
}

func main() {
	var cfg Config
	if err := loadPlist("variba.plist", &cfg); err != nil {
		log.Fatalf("loadPlist: %v", err)
	}

	if cfg.InstanceName == "" {
		cfg.InstanceName = "Kittee Plus"
	}
	if cfg.DBPort == "" {
		cfg.DBPort = "5432"
	}
	if cfg.DBSSLMode == "" {
		cfg.DBSSLMode = "disable"
	}
	if cfg.AppBaseURL == "" {
		cfg.AppBaseURL = "https://kitteeplus.nikiya.xyz"
	}
	if cfg.VerifyURL == "" {
		cfg.VerifyURL = cfg.AppBaseURL + "/verify"
	}
	if cfg.Port == "" {
		cfg.Port = "8494"
	}
	if cfg.PBKDF2Iterations == 0 {
		cfg.PBKDF2Iterations = 60_000
	}
	if cfg.SMTP.Port == "" {
		cfg.SMTP.Port = "587"
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pool, err := newPool(ctx, &cfg)
	if err != nil {
		log.Fatalf("database: %v", err)
	}
	defer pool.Close()

	chatCipher, err := initChatCipher(cfg.ChatEncryptionKey)
	if err != nil {
		log.Fatalf("chat encryption: %v", err)
	}
	var kvSupported bool
	if err := pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM information_schema.columns
			WHERE table_schema = 'public' AND table_name = 'users' AND column_name = 'kv'
		)`).Scan(&kvSupported); err != nil {
		log.Printf("kv column detection: %v", err)
	}
	s := &server{pool: pool, cfg: &cfg, hub: newNotificationHub(), chatCipher: chatCipher, kvSupported: kvSupported}
	mux := http.NewServeMux()

	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		if err := pool.Ping(r.Context()); err != nil {
			log.Printf("health db ping: %v", err)
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "db_unavailable"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	writeConfig := func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, PublicConfig{
			Service:                    "kitteeplus",
			APIVersion:                 apiVersion,
			APIBase:                    "/api/v1",
			OfficialInstance:           s.kvSupported,
			KVSupported:                s.kvSupported,
			InstanceName:               cfg.InstanceName,
			RegistrationEnabled:        cfg.RegistrationEnabled,
			RequireEmailVerification:   cfg.RequireEmailVerification,
			RegistrationDisabledReason: cfg.RegistrationDisabledReason,
		})
	}
	mux.HandleFunc("/config", writeConfig)
	mux.HandleFunc("/api/config", writeConfig)
	mux.HandleFunc("/api", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"service":     "kitteeplus",
			"api_version": apiVersion,
			"base":        "/api/v1",
			"legacy_base": "/api",
			"status":      "ok",
		})
	})

	mux.HandleFunc("/api/register", s.handleRegister)
	mux.HandleFunc("/api/login", s.handleLogin)
	mux.HandleFunc("/api/verify", s.handleVerifyEmail)
	mux.HandleFunc("/api/verifycode", s.handleVerifyCode)
	mux.HandleFunc("/api/resend-verification", s.handleResendVerification)
	mux.HandleFunc("/api/doineedtoreverifyemail", s.handleDoINeedToVerifyEmail)
	mux.HandleFunc("/api/me", s.withAuth(s.handleMe))
	mux.HandleFunc("PATCH /api/me", s.withAuth(s.handleMeUpdate))
	mux.HandleFunc("POST /api/me/email", s.withAuth(s.handleMeEmail))
	mux.HandleFunc("POST /api/me/password", s.withAuth(s.handleChangePassword))
	mux.HandleFunc("/api/posts", s.withAuth(s.handleCreatePost))
	mux.HandleFunc("DELETE /api/posts/{id}", s.withAuth(s.handleDeletePost))
	mux.HandleFunc("GET /api/feed", s.withAuth(s.handleFeed))
	mux.HandleFunc("GET /api/feed/public", s.handleFeed)
	mux.HandleFunc("POST /api/posts/{id}/like", s.withAuth(s.handleLike))
	mux.HandleFunc("DELETE /api/posts/{id}/like", s.withAuth(s.handleLike))
	mux.HandleFunc("POST /api/upload", s.withAuth(s.handleUpload))
	mux.HandleFunc("POST /api/avatar", s.withAuth(s.handleAvatar))
	mux.HandleFunc("POST /api/banner", s.withAuth(s.handleBanner))

	mux.HandleFunc("GET /api/public/users/{username}", s.handlePublicProfile)
	mux.HandleFunc("GET /api/users/{id}/profile", s.withAuth(s.handleProfile))
	mux.HandleFunc("GET /api/users/{id}/posts", s.withAuth(s.handleUserPosts))
	mux.HandleFunc("POST /api/users/{id}/follow", s.withAuth(s.handleFollow))
	mux.HandleFunc("DELETE /api/users/{id}/follow", s.withAuth(s.handleFollow))
	mux.HandleFunc("POST /api/users/{id}/subscribe", s.withAuth(s.handleSubscribe))
	mux.HandleFunc("DELETE /api/users/{id}/subscribe", s.withAuth(s.handleSubscribe))
	mux.HandleFunc("GET /api/users/{id}/subscriptions", s.withAuth(s.handleUserSubscriptions))
	mux.HandleFunc("GET /api/users/{id}/subscribers", s.withAuth(s.handleSubscribers))
	mux.HandleFunc("GET /api/users/{id}/following", s.withAuth(s.handleUserSubscriptions))
	mux.HandleFunc("GET /api/users/{id}/followers", s.withAuth(s.handleSubscribers))
	mux.HandleFunc("GET /api/subscriptions", s.withAuth(s.handleSubscriptions))

	mux.HandleFunc("GET /api/posts/{id}/comments", s.withAuth(s.handleComments))
	mux.HandleFunc("POST /api/posts/{id}/comments", s.withAuth(s.handleComments))
	mux.HandleFunc("DELETE /api/comments/{id}", s.withAuth(s.handleCommentDelete))

	mux.HandleFunc("GET /api/groups", s.withAuth(s.handleGroups))
	mux.HandleFunc("POST /api/groups", s.withAuth(s.handleGroups))
	mux.HandleFunc("POST /api/groups/{id}/join", s.withAuth(s.handleGroupJoin))

	mux.HandleFunc("GET /api/chats", s.withAuth(s.handleChats))
	mux.HandleFunc("POST /api/chats", s.withAuth(s.handleChats))
	mux.HandleFunc("POST /api/chats/request", s.withAuth(s.handleChats))
	mux.HandleFunc("POST /api/chats/group", s.withAuth(s.handleChats))
	mux.HandleFunc("GET /api/chats/{id}/messages", s.withAuth(s.handleMessages))
	mux.HandleFunc("POST /api/chats/{id}/messages", s.withAuth(s.handleMessages))

	mux.HandleFunc("GET /api/friends", s.withAuth(s.handleFriends))
	mux.HandleFunc("POST /api/friends", s.withAuth(s.handleFriends))

	mux.HandleFunc("GET /api/recommendations", s.withAuth(s.handleRecommendations))

	mux.HandleFunc("/api/privacy", s.withAuth(s.handlePrivacy))

	mux.HandleFunc("GET /api/legal", s.handleLegal)
	mux.HandleFunc("GET /api/legal/{doc}", s.handleLegalDocument)

	mux.HandleFunc("/api/mcp/tokens", s.withAuth(s.handleMCPTokens))
	mux.HandleFunc("DELETE /api/mcp/tokens/{id}", s.withAuth(s.handleMCPTokenRevoke))
	mux.HandleFunc("/api/mcp/bots", s.withAuth(s.handleMCPBots))
	mux.HandleFunc("/api/reports", s.withAuth(s.handleReports))
	mux.HandleFunc("POST /api/support/contact", s.withAuthAllowBanned(s.handleSupportContact))
	mux.HandleFunc("POST /api/support/appeal", s.withAuthAllowBanned(s.handleSupportAppeal))
	mux.HandleFunc("GET /api/support/messages", s.withAuthAllowBanned(s.handleSupportMessages))

	// Админ-панель (/admin на лендинге): доступ только при advcusers.is_admin.
	mux.HandleFunc("GET /api/admin/overview", s.requireAdmin(s.handleAdminOverview))
	mux.HandleFunc("GET /api/admin/users", s.requireAdmin(s.handleAdminUsers))
	mux.HandleFunc("PATCH /api/admin/users/{id}", s.requireAdmin(s.handleAdminUserUpdate))
	mux.HandleFunc("GET /api/admin/posts", s.requireAdmin(s.handleAdminPosts))
	mux.HandleFunc("POST /api/admin/posts/preview", s.requireAdmin(s.handleAdminPostPreview))
	mux.HandleFunc("POST /api/admin/posts", s.requireAdmin(s.handleAdminCreatePost))
	mux.HandleFunc("DELETE /api/admin/posts/{id}", s.requireAdmin(s.handleAdminPostDelete))
	mux.HandleFunc("POST /api/admin/posts/{id}/hide", s.requireAdmin(s.handleAdminPostHide))
	mux.HandleFunc("POST /api/admin/client-commands", s.requireAdmin(s.handleAdminClientCommand))
	mux.HandleFunc("POST /api/admin/posts/{id}/unhide", s.requireAdmin(s.handleAdminPostUnhide))
	mux.HandleFunc("POST /api/admin/users/{id}/request-email", s.requireAdmin(s.handleAdminRequestEmail))
	mux.HandleFunc("DELETE /api/admin/users/{id}", s.requireAdmin(s.handleAdminDeleteUser))
	mux.HandleFunc("DELETE /api/admin/comments/{id}", s.requireAdmin(s.handleAdminCommentDelete))
	mux.HandleFunc("GET /api/admin/reports", s.requireAdmin(s.handleAdminReports))
	mux.HandleFunc("GET /api/admin/support-messages", s.requireAdmin(s.handleAdminSupportMessages))
	mux.HandleFunc("POST /api/admin/support-messages/{id}/reply", s.requireAdmin(s.handleAdminSupportReply))
	mux.HandleFunc("POST /api/admin/support-messages/{id}/resolve", s.requireAdmin(s.handleAdminSupportResolve))
	mux.HandleFunc("PATCH /api/admin/reports/{id}", s.requireAdmin(s.handleAdminReportUpdate))

	mux.HandleFunc("GET /api/notifications", s.withAuth(s.handleNotifications))
	mux.HandleFunc("POST /api/notifications/read-all", s.withAuth(s.handleNotificationRead))
	mux.HandleFunc("POST /api/notifications/{id}/read", s.withAuth(s.handleNotificationRead))
	mux.HandleFunc("DELETE /api/notifications", s.withAuth(s.handleNotificationsClear))
	mux.HandleFunc("DELETE /api/notifications/{id}", s.withAuth(s.handleNotificationDelete))
	mux.HandleFunc("/api/ws", s.handleWebSocket)

	port := cfg.Port
	addr := ":" + port
	httpServer := &http.Server{
		Addr:              addr,
		Handler:           withAPIGuards(apiV1(mux)),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	go func() {
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
		<-sigCh
		log.Println("shutting down...")
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shutdownCancel()
		_ = httpServer.Shutdown(shutdownCtx)
	}()

	log.Printf("kitteeplusapi listening on %s", addr)
	if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}
