package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"time"
)

type supportMessage struct {
	ID           int64      `json:"id"`
	UserID       int64      `json:"user_id"`
	Kind         string     `json:"kind"`
	Body         string     `json:"body"`
	Status       string     `json:"status"`
	AdminReply   *string    `json:"admin_reply"`
	AdminReplyAt *time.Time `json:"admin_reply_at"`
	ResolvedAt   *time.Time `json:"resolved_at"`
	CreatedAt    time.Time  `json:"created_at"`
}

type supportMessageRequest struct {
	Body string `json:"body"`
}

func (s *server) writeSupportMessage(ctx context.Context, w http.ResponseWriter, userID int64, kind, body string) {
	var id int64
	var createdAt time.Time
	err := s.pool.QueryRow(ctx, `
		INSERT INTO support_messages (user_id, kind, body) VALUES ($1, $2, $3)
		RETURNING id, created_at`, userID, kind, body).Scan(&id, &createdAt)
	if err != nil {
		log.Printf("support message insert: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not save message")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"status": "ok", "id": id, "kind": kind, "created_at": createdAt,
	})
}

func (s *server) handleSupportContact(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(userIDKey).(int64)
	var req supportMessageRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonErr(w, http.StatusBadRequest, "bad_request", "invalid JSON body")
		return
	}
	body := strings.TrimSpace(req.Body)
	if body == "" || len(body) > 5000 {
		jsonErr(w, http.StatusBadRequest, "invalid_body", "message must be 1-5000 characters")
		return
	}
	s.writeSupportMessage(r.Context(), w, userID, "contact", body)
}

func (s *server) handleSupportAppeal(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(userIDKey).(int64)
	var req supportMessageRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonErr(w, http.StatusBadRequest, "bad_request", "invalid JSON body")
		return
	}
	body := strings.TrimSpace(req.Body)
	if body == "" || len(body) > 5000 {
		jsonErr(w, http.StatusBadRequest, "invalid_body", "appeal must be 1-5000 characters")
		return
	}
	var isBanned bool
	if err := s.pool.QueryRow(r.Context(), `
		SELECT COALESCE(a.is_banned, false)
		FROM users u LEFT JOIN advcusers a ON a.user_id = u.id
		WHERE u.id = $1`, userID).Scan(&isBanned); err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not check ban status")
		return
	}
	if !isBanned {
		jsonErr(w, http.StatusConflict, "not_banned", "ban appeal is available only for banned accounts")
		return
	}
	s.writeSupportMessage(r.Context(), w, userID, "ban_appeal", body)
}

func (s *server) handleSupportMessages(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(userIDKey).(int64)
	limit := queryInt(r, "limit", 50)
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	offset := queryInt(r, "offset", 0)
	if offset < 0 {
		offset = 0
	}
	rows, err := s.pool.Query(r.Context(), `
		SELECT id, user_id, kind, body, status, admin_reply, admin_reply_at, resolved_at, created_at
		FROM support_messages WHERE user_id = $1
		ORDER BY created_at DESC LIMIT $2 OFFSET $3`, userID, limit, offset)
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not load messages")
		return
	}
	defer rows.Close()
	items := []supportMessage{}
	for rows.Next() {
		var m supportMessage
		if rows.Scan(&m.ID, &m.UserID, &m.Kind, &m.Body, &m.Status, &m.AdminReply,
			&m.AdminReplyAt, &m.ResolvedAt, &m.CreatedAt) == nil {
			items = append(items, m)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"messages": items, "limit": limit, "offset": offset})
}

type adminSupportMessage struct {
	ID           int64      `json:"id"`
	UserID       int64      `json:"user_id"`
	Login        string     `json:"login"`
	DisplayName  *string    `json:"display_name"`
	AvatarURL    string     `json:"avatar_url"`
	Kind         string     `json:"kind"`
	Body         string     `json:"body"`
	Status       string     `json:"status"`
	AdminReply   *string    `json:"admin_reply"`
	AdminReplyAt *time.Time `json:"admin_reply_at"`
	ResolvedAt   *time.Time `json:"resolved_at"`
	CreatedAt    time.Time  `json:"created_at"`
	IsBanned     bool       `json:"is_banned"`
	IsMuted      bool       `json:"is_muted"`
}

func (s *server) handleAdminSupportMessages(w http.ResponseWriter, r *http.Request) {
	limit := queryInt(r, "limit", 50)
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	offset := queryInt(r, "offset", 0)
	if offset < 0 {
		offset = 0
	}
	statusFilter := strings.TrimSpace(r.URL.Query().Get("status"))
	args := []any{}
	where := "TRUE"
	if statusFilter != "" && statusFilter != "all" {
		args = append(args, statusFilter)
		where = "n.status = $" + itoa(len(args))
	}
	args = append(args, limit, offset)
	limitPos := "$" + itoa(len(args)-1)
	offsetPos := "$" + itoa(len(args))
	rows, err := s.pool.Query(r.Context(), `
		SELECT n.id, n.user_id, ltrim(u.username, '@'), u.displayusername,
		       COALESCE(u.avatar_url, '/assets/noavatar.png'),
		       n.kind, n.body, n.status, n.admin_reply, n.admin_reply_at, n.resolved_at, n.created_at,
		       COALESCE(a.is_banned, false), COALESCE(a.muted, false)
		FROM support_messages n
		JOIN users u ON u.id = n.user_id
		LEFT JOIN advcusers a ON a.user_id = u.id
		WHERE `+where+`
		ORDER BY n.created_at DESC LIMIT `+limitPos+` OFFSET `+offsetPos, args...)
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not load support messages")
		return
	}
	defer rows.Close()
	items := []adminSupportMessage{}
	for rows.Next() {
		var m adminSupportMessage
		if rows.Scan(&m.ID, &m.UserID, &m.Login, &m.DisplayName, &m.AvatarURL,
			&m.Kind, &m.Body, &m.Status, &m.AdminReply, &m.AdminReplyAt, &m.ResolvedAt,
			&m.CreatedAt, &m.IsBanned, &m.IsMuted) == nil {
			items = append(items, m)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"messages": items, "limit": limit, "offset": offset})
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

func (s *server) handleAdminSupportReply(w http.ResponseWriter, r *http.Request) {
	messageID, ok := pathID(r, "id")
	if !ok {
		jsonErr(w, http.StatusBadRequest, "bad_request", "invalid message id")
		return
	}
	var req struct {
		Body string `json:"body"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonErr(w, http.StatusBadRequest, "bad_request", "invalid JSON body")
		return
	}
	reply := strings.TrimSpace(req.Body)
	if reply == "" || len(reply) > 5000 {
		jsonErr(w, http.StatusBadRequest, "invalid_body", "reply must be 1-5000 characters")
		return
	}
	adminID := r.Context().Value(userIDKey).(int64)
	var userID int64
	err := s.pool.QueryRow(r.Context(), `
		UPDATE support_messages
		SET admin_reply = $2, admin_reply_at = now(), status = 'in_review'
		WHERE id = $1 AND status NOT IN ('resolved', 'rejected')
		RETURNING user_id`, messageID, reply).Scan(&userID)
	if err != nil {
		jsonErr(w, http.StatusNotFound, "not_found", "message not found or already closed")
		return
	}
	_, _ = s.pool.Exec(r.Context(), `
		INSERT INTO notifications (user_id, actor_id, type, template, params, message)
		VALUES ($1, $2, 'support_reply', 'support_reply', '{}'::jsonb, $3)`,
		userID, adminID, reply)
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "id": messageID, "message_status": "in_review"})
}

func (s *server) handleAdminSupportResolve(w http.ResponseWriter, r *http.Request) {
	messageID, ok := pathID(r, "id")
	if !ok {
		jsonErr(w, http.StatusBadRequest, "bad_request", "invalid message id")
		return
	}
	var req struct {
		Status string `json:"status"`
		Unban  bool   `json:"unban"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonErr(w, http.StatusBadRequest, "bad_request", "invalid JSON body")
		return
	}
	if req.Status != "resolved" && req.Status != "rejected" {
		jsonErr(w, http.StatusBadRequest, "invalid_status", "status must be resolved or rejected")
		return
	}
	adminID := r.Context().Value(userIDKey).(int64)
	ctx := r.Context()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not resolve message")
		return
	}
	defer tx.Rollback(ctx)

	var userID int64
	var kind string
	if err := tx.QueryRow(ctx, `SELECT user_id, kind FROM support_messages WHERE id = $1 FOR UPDATE`, messageID).Scan(&userID, &kind); err != nil {
		jsonErr(w, http.StatusNotFound, "not_found", "message not found")
		return
	}
	if req.Unban {
		if kind != "ban_appeal" {
			jsonErr(w, http.StatusBadRequest, "unban_requires_ban_appeal", "unban is only available for ban appeals")
			return
		}
		if _, err := tx.Exec(ctx, `UPDATE advcusers SET is_banned = false, banned_reason = NULL WHERE user_id = $1`, userID); err != nil {
			jsonErr(w, http.StatusInternalServerError, "internal", "could not unban user")
			return
		}
	}
	if _, err := tx.Exec(ctx, `
		UPDATE support_messages
		SET status = $2, resolved_by = $3, resolved_at = now()
		WHERE id = $1`, messageID, req.Status, adminID); err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not resolve message")
		return
	}
	if err := tx.Commit(ctx); err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not resolve message")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok", "id": messageID, "message_status": req.Status, "unbanned": req.Unban,
	})
}
