package main

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
)

type adminHideRequest struct {
	Reason string `json:"reason"`
}

func (s *server) handleAdminPostHide(w http.ResponseWriter, r *http.Request) {
	adminID := r.Context().Value(userIDKey).(int64)
	postID, ok := pathID(r, "id")
	if !ok {
		jsonErr(w, http.StatusBadRequest, "bad_request", "invalid post id")
		return
	}
	var req adminHideRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonErr(w, http.StatusBadRequest, "bad_request", "invalid JSON body")
		return
	}
	reason := strings.TrimSpace(req.Reason)
	if len([]rune(reason)) > 500 {
		jsonErr(w, http.StatusBadRequest, "invalid_reason", "reason must be up to 500 characters")
		return
	}
	ctx := r.Context()
	if _, err := s.pool.Exec(ctx, `
		UPDATE posts SET hidden = true, hidden_reason = NULLIF($2, ''), hidden_at = now(), hidden_by = $3
		WHERE id = $1`, postID, reason, adminID); err != nil {
		log.Printf("admin hide post: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not hide post")
		return
	}
	var ownerID int64
	if err := s.pool.QueryRow(ctx, `SELECT user_id FROM posts WHERE id = $1`, postID).Scan(&ownerID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			jsonErr(w, http.StatusNotFound, "not_found", "post not found")
			return
		}
		jsonErr(w, http.StatusInternalServerError, "internal", "could not load post")
		return
	}
	var adminLogin string
	_ = s.pool.QueryRow(ctx, `SELECT ltrim(username, '@') FROM users WHERE id = $1`, adminID).Scan(&adminLogin)
	params := map[string]string{"actor": "@" + adminLogin}
	if reason != "" {
		params["reason"] = reason
	}
	s.SendNotification(ctx, ownerID, adminID, "moderation", "post_hidden", &postID, nil, params)
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "id": postID, "hidden": true, "reason": reason})
}

func (s *server) handleAdminPostUnhide(w http.ResponseWriter, r *http.Request) {
	postID, ok := pathID(r, "id")
	if !ok {
		jsonErr(w, http.StatusBadRequest, "bad_request", "invalid post id")
		return
	}
	if _, err := s.pool.Exec(r.Context(), `
		UPDATE posts SET hidden = false, hidden_reason = NULL, hidden_at = NULL, hidden_by = NULL
		WHERE id = $1`, postID); err != nil {
		log.Printf("admin unhide post: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not restore post")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "id": postID, "hidden": false})
}

func (s *server) handleAdminRequestEmail(w http.ResponseWriter, r *http.Request) {
	adminID := r.Context().Value(userIDKey).(int64)
	targetID, ok := pathID(r, "id")
	if !ok {
		jsonErr(w, http.StatusBadRequest, "bad_request", "invalid user id")
		return
	}
	ctx := r.Context()
	var exists bool
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE id=$1)`, targetID).Scan(&exists); err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not load user")
		return
	}
	if !exists {
		jsonErr(w, http.StatusNotFound, "not_found", "user not found")
		return
	}
	var adminLogin string
	_ = s.pool.QueryRow(ctx, `SELECT ltrim(username, '@') FROM users WHERE id = $1`, adminID).Scan(&adminLogin)
	s.SendNotification(ctx, targetID, adminID, "request_email", "request_email", nil, nil,
		map[string]string{"actor": "@" + adminLogin})
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "id": targetID})
}

type deleteMedia struct {
	path  string
	thumb string
}

func (s *server) handleAdminDeleteUser(w http.ResponseWriter, r *http.Request) {
	adminID := r.Context().Value(userIDKey).(int64)
	targetID, ok := pathID(r, "id")
	if !ok {
		jsonErr(w, http.StatusBadRequest, "bad_request", "invalid user id")
		return
	}
	if targetID == adminID {
		jsonErr(w, http.StatusBadRequest, "cannot_delete_self", "cannot delete your own account")
		return
	}
	ctx := r.Context()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not delete user")
		return
	}
	defer tx.Rollback(ctx)

	var media []deleteMedia
	addMedia := func(path, thumb string) {
		if path != "" {
			media = append(media, deleteMedia{path: path})
		}
		if thumb != "" {
			media = append(media, deleteMedia{thumb: thumb})
		}
	}
	if rows, err := tx.Query(ctx, `SELECT avatar_url, banner_url FROM users WHERE id=$1`, targetID); err == nil {
		for rows.Next() {
			var avatar, banner string
			if rows.Scan(&avatar, &banner) == nil {
				addMedia(avatar, banner)
			}
		}
		rows.Close()
	}
	if rows, err := tx.Query(ctx, `
		SELECT pi.path, COALESCE(pi.thumb_path, '')
		FROM post_images pi JOIN posts p ON p.id = pi.post_id
		WHERE p.user_id = $1`, targetID); err == nil {
		for rows.Next() {
			var path, thumb string
			if rows.Scan(&path, &thumb) == nil {
				addMedia(path, thumb)
			}
		}
		rows.Close()
	}
	if rows, err := tx.Query(ctx, `
		SELECT path, COALESCE(thumb_path, '')
		FROM post_images WHERE uploader_id = $1 AND post_id IS NULL`, targetID); err == nil {
		for rows.Next() {
			var path, thumb string
			if rows.Scan(&path, &thumb) == nil {
				addMedia(path, thumb)
			}
		}
		rows.Close()
	}

	if _, err := tx.Exec(ctx, `DELETE FROM notifications WHERE user_id=$1 OR actor_id=$1`, targetID); err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not delete user")
		return
	}
	if _, err := tx.Exec(ctx, `
		DELETE FROM reports
		WHERE reporter_id = $1
		   OR (target_type = 'user' AND target_id = $1)
		   OR target_id IN (SELECT id FROM posts WHERE user_id = $1)
		   OR target_id IN (SELECT id FROM comments WHERE user_id = $1)
		   OR target_id IN (SELECT id FROM messages WHERE sender_id = $1)`, targetID); err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not delete user")
		return
	}
	if _, err := tx.Exec(ctx, `
		DELETE FROM post_images WHERE uploader_id = $1 AND post_id IS NULL`, targetID); err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not delete user")
		return
	}
	if _, err := tx.Exec(ctx, `
		DELETE FROM chat_members WHERE user_id = $1
		   OR chat_id IN (SELECT id FROM chats WHERE created_by = $1)`, targetID); err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not delete user")
		return
	}
	if _, err := tx.Exec(ctx, `DELETE FROM chat_bans WHERE user_id = $1 OR banned_by = $1`, targetID); err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not delete user")
		return
	}
	if _, err := tx.Exec(ctx, `DELETE FROM chats WHERE created_by = $1`, targetID); err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not delete user")
		return
	}
	if _, err := tx.Exec(ctx, `DELETE FROM apikeys WHERE userid = $1`, targetID); err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not delete user")
		return
	}
	if _, err := tx.Exec(ctx, `DELETE FROM clientkeys WHERE userid = $1`, targetID); err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not delete user")
		return
	}
	if _, err := tx.Exec(ctx, `DELETE FROM articles WHERE author = $1`, targetID); err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not delete user")
		return
	}
	if _, err := tx.Exec(ctx, `DELETE FROM articlecomment WHERE author = $1`, targetID); err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not delete user")
		return
	}
	tag, err := tx.Exec(ctx, `DELETE FROM users WHERE id = $1`, targetID)
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not delete user")
		return
	}
	if tag.RowsAffected() == 0 {
		jsonErr(w, http.StatusNotFound, "not_found", "user not found")
		return
	}
	if err := tx.Commit(ctx); err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not delete user")
		return
	}

	seen := map[string]bool{}
	removed := 0
	for _, m := range media {
		for _, p := range []string{m.path, m.thumb} {
			if p == "" || seen[p] {
				continue
			}
			seen[p] = true
			if err := removeUploadFile(p); err != nil {
				log.Printf("delete user media %s: %v", p, err)
				continue
			}
			removed++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "id": targetID, "media_deleted": removed})
}
