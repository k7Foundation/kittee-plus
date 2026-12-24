package main

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"time"
)

// handleMCPTokens создаёт и перечисляет MCP/бот-токены текущего пользователя.
func (s *server) handleMCPTokens(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(userIDKey).(int64)
	switch r.Method {
	case http.MethodGet:
		rows, err := s.pool.Query(r.Context(), `
			SELECT id, name, created_at, last_used_at, revoked_at
			FROM mcp_tokens WHERE user_id = $1 ORDER BY id DESC`, userID)
		if err != nil {
			jsonErr(w, http.StatusInternalServerError, "internal", "could not load tokens")
			return
		}
		defer rows.Close()
		items := []map[string]any{}
		for rows.Next() {
			var id int64
			var name string
			var createdAt time.Time
			var lastUsed, revokedAt *time.Time
			if rows.Scan(&id, &name, &createdAt, &lastUsed, &revokedAt) == nil {
				items = append(items, map[string]any{
					"id": id, "name": name, "created_at": createdAt,
					"last_used_at": lastUsed, "revoked_at": revokedAt,
					"revoked": revokedAt != nil,
				})
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"tokens": items})
	case http.MethodPost:
		var req struct {
			Name string `json:"name"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		name := strings.TrimSpace(req.Name)
		if name == "" {
			name = "mcp"
		}
		if len(name) > 100 {
			jsonErr(w, http.StatusBadRequest, "bad_request", "name is too long")
			return
		}
		token, err := randomToken()
		if err != nil {
			jsonErr(w, http.StatusInternalServerError, "internal", "could not generate token")
			return
		}
		token = "kpm_" + token
		var id int64
		var createdAt time.Time
		err = s.pool.QueryRow(r.Context(), `
			INSERT INTO mcp_tokens (user_id, name, token_hash)
			VALUES ($1, $2, $3) RETURNING id, created_at`,
			userID, name, hashToken(token)).Scan(&id, &createdAt)
		if err != nil {
			log.Printf("mcp token insert: %v", err)
			jsonErr(w, http.StatusInternalServerError, "internal", "could not create token")
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{
			"id": id, "name": name, "token": token, "created_at": createdAt,
		})
	default:
		jsonErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
	}
}

func (s *server) handleMCPTokenRevoke(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(userIDKey).(int64)
	id, ok := pathID(r, "id")
	if !ok {
		jsonErr(w, http.StatusBadRequest, "bad_request", "invalid token id")
		return
	}
	tag, err := s.pool.Exec(r.Context(), `
		UPDATE mcp_tokens SET revoked_at = now()
		WHERE id = $1 AND user_id = $2 AND revoked_at IS NULL`, id, userID)
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not revoke token")
		return
	}
	if tag.RowsAffected() == 0 {
		jsonErr(w, http.StatusNotFound, "not_found", "token not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// handleMCPBots создаёт бота (MCP или обычного) и его первый токен.
// У бота нет email и пароля — только @username и токен.
func (s *server) handleMCPBots(w http.ResponseWriter, r *http.Request) {
	ownerID := r.Context().Value(userIDKey).(int64)
	switch r.Method {
	case http.MethodGet:
		rows, err := s.pool.Query(r.Context(), `
			SELECT id, ltrim(username, '@'), bot_kind, created_at
			FROM users WHERE is_bot = true AND bot_owner_id = $1 ORDER BY id DESC`, ownerID)
		if err != nil {
			jsonErr(w, http.StatusInternalServerError, "internal", "could not load bots")
			return
		}
		defer rows.Close()
		items := []map[string]any{}
		for rows.Next() {
			var id int64
			var login, kind string
			var createdAt *time.Time
			if rows.Scan(&id, &login, &kind, &createdAt) == nil {
				items = append(items, map[string]any{
					"id": id, "username": "@" + login, "login": login,
					"kind": kind, "is_bot": true, "created_at": createdAt,
				})
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"bots": items})
	case http.MethodPost:
		var req struct {
			Username string `json:"username"`
			Kind     string `json:"kind"`
			Name     string `json:"name"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			jsonErr(w, http.StatusBadRequest, "bad_request", "invalid JSON body")
			return
		}
		username := strings.TrimPrefix(strings.TrimSpace(req.Username), "@")
		if !loginRE.MatchString(username) {
			jsonErr(w, http.StatusBadRequest, "invalid_username", "username must be 3-32 chars: letters, digits, underscore")
			return
		}
		kind := strings.ToLower(strings.TrimSpace(req.Kind))
		if kind == "" {
			kind = "mcp"
		}
		if kind != "mcp" && kind != "regular" {
			jsonErr(w, http.StatusBadRequest, "invalid_kind", "kind must be mcp or regular")
			return
		}
		display := "@" + username
		if n := strings.TrimSpace(req.Name); n != "" {
			display = n
		}
		if len(display) > 100 {
			jsonErr(w, http.StatusBadRequest, "bad_request", "name is too long")
			return
		}

		ctx := r.Context()
		tx, err := s.pool.Begin(ctx)
		if err != nil {
			jsonErr(w, http.StatusInternalServerError, "internal", "could not create bot")
			return
		}
		defer tx.Rollback(ctx)

		var botID int64
		var createdAt time.Time
		err = tx.QueryRow(ctx, `
			INSERT INTO users (username, displayusername, email_verified, is_bot, bot_kind, bot_owner_id)
			VALUES ('@' || $1, $2, true, true, $3, $4)
			RETURNING id, created_at`, username, display, kind, ownerID).
			Scan(&botID, &createdAt)
		if err != nil {
			if isUniqueViolation(err) {
				jsonErr(w, http.StatusConflict, "conflict", "username already in use")
				return
			}
			log.Printf("bot user insert: %v", err)
			jsonErr(w, http.StatusInternalServerError, "internal", "could not create bot")
			return
		}
		token, err := randomToken()
		if err != nil {
			jsonErr(w, http.StatusInternalServerError, "internal", "could not generate token")
			return
		}
		token = "kpm_" + token
		var tokenID int64
		if err := tx.QueryRow(ctx, `
			INSERT INTO mcp_tokens (user_id, name, token_hash)
			VALUES ($1, $2, $3) RETURNING id`, botID, kind+"-bot", hashToken(token)).Scan(&tokenID); err != nil {
			log.Printf("bot token insert: %v", err)
			jsonErr(w, http.StatusInternalServerError, "internal", "could not create token")
			return
		}
		if err := tx.Commit(ctx); err != nil {
			jsonErr(w, http.StatusInternalServerError, "internal", "could not create bot")
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{
			"status": "ok",
			"bot": map[string]any{
				"id": botID, "username": "@" + username, "login": username,
				"display_username": display, "kind": kind, "is_bot": true,
				"created_at": createdAt,
			},
			"token":    token,
			"token_id": tokenID,
		})
	default:
		jsonErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
	}
}

// handleReports — репорты на посты, комментарии, пользователей и сообщения.
// Доступны и обычным пользователям, и MCP/обычным ботам.
func (s *server) handleReports(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(userIDKey).(int64)
	switch r.Method {
	case http.MethodGet:
		var isAdmin bool
		_ = s.pool.QueryRow(r.Context(), `SELECT COALESCE(is_admin,false) FROM advcusers WHERE user_id=$1`, userID).Scan(&isAdmin)
		query := `
			SELECT r.id, r.reporter_id, ltrim(u.username, '@'), r.target_type, r.target_id, r.reason, r.details, r.status, r.created_at
			FROM reports r JOIN users u ON u.id = r.reporter_id`
		args := []any{}
		if !isAdmin {
			query += ` WHERE r.reporter_id = $1`
			args = append(args, userID)
		}
		query += ` ORDER BY r.created_at DESC LIMIT 200`
		rows, err := s.pool.Query(r.Context(), query, args...)
		if err != nil {
			jsonErr(w, http.StatusInternalServerError, "internal", "could not load reports")
			return
		}
		defer rows.Close()
		items := []map[string]any{}
		for rows.Next() {
			var id, reporterID, targetID int64
			var login, targetType, reason, status string
			var details *string
			var createdAt time.Time
			if rows.Scan(&id, &reporterID, &login, &targetType, &targetID, &reason, &details, &status, &createdAt) == nil {
				items = append(items, map[string]any{
					"id": id, "reporter_id": reporterID, "reporter_login": login,
					"target_type": targetType, "target_id": targetID,
					"reason": reason, "details": details, "status": status,
					"created_at": createdAt,
				})
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"reports": items})
	case http.MethodPost:
		var req struct {
			TargetType string `json:"target_type"`
			TargetID   int64  `json:"target_id"`
			Reason     string `json:"reason"`
			Details    string `json:"details"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			jsonErr(w, http.StatusBadRequest, "bad_request", "invalid JSON body")
			return
		}
		req.TargetType = strings.ToLower(strings.TrimSpace(req.TargetType))
		switch req.TargetType {
		case "post", "comment", "user", "message":
		default:
			jsonErr(w, http.StatusBadRequest, "invalid_target", "target_type must be post, comment, user or message")
			return
		}
		if req.TargetID <= 0 {
			jsonErr(w, http.StatusBadRequest, "invalid_target", "target_id must be positive")
			return
		}
		req.Reason = strings.TrimSpace(req.Reason)
		req.Details = strings.TrimSpace(req.Details)
		if req.Reason == "" || len(req.Reason) > 200 {
			jsonErr(w, http.StatusBadRequest, "invalid_reason", "reason must be 1-200 characters")
			return
		}
		if len(req.Details) > 2000 {
			jsonErr(w, http.StatusBadRequest, "invalid_details", "details must be up to 2000 characters")
			return
		}
		var id int64
		var createdAt time.Time
		err := s.pool.QueryRow(r.Context(), `
			INSERT INTO reports (reporter_id, target_type, target_id, reason, details)
			VALUES ($1, $2, $3, $4, NULLIF($5, '')) RETURNING id, created_at`,
			userID, req.TargetType, req.TargetID, req.Reason, req.Details).Scan(&id, &createdAt)
		if err != nil {
			log.Printf("report insert: %v", err)
			jsonErr(w, http.StatusInternalServerError, "internal", "could not create report")
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{
			"status": "ok", "id": id, "report_status": "open", "created_at": createdAt,
		})
	default:
		jsonErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
	}
}
