package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
)

type privacySettings struct {
	WhoCanMessageFirst string `json:"who_can_message_first"`
	WhoCanFriend       string `json:"who_can_friend_request"`
	WhoCanComment      string `json:"who_can_comment"`
}

func defaultPrivacy() privacySettings {
	return privacySettings{
		WhoCanMessageFirst: "request",
		WhoCanFriend:       "all",
		WhoCanComment:      "all",
	}
}

var privacyOptions = map[string][]string{
	"who_can_message_first":  {"all", "request", "nobody"},
	"who_can_friend_request": {"all", "friends_of_friends", "nobody"},
	"who_can_comment":        {"all", "friends", "nobody"},
}

func validPrivacyValue(field, value string) bool {
	for _, opt := range privacyOptions[field] {
		if opt == value {
			return true
		}
	}
	return false
}

func (s *server) getPrivacy(ctx context.Context, userID int64) (privacySettings, error) {
	p := defaultPrivacy()
	err := s.pool.QueryRow(ctx, `
		SELECT who_can_message_first, who_can_friend_request, who_can_comment
		FROM privacy_settings WHERE user_id = $1`, userID).
		Scan(&p.WhoCanMessageFirst, &p.WhoCanFriend, &p.WhoCanComment)
	if errors.Is(err, pgx.ErrNoRows) {
		return defaultPrivacy(), nil
	}
	return p, err
}

func (s *server) handlePrivacy(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(userIDKey).(int64)
	p, err := s.getPrivacy(r.Context(), userID)
	if err != nil {
		log.Printf("privacy get: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not load privacy settings")
		return
	}
	if r.Method == http.MethodGet {
		writeJSON(w, http.StatusOK, map[string]any{
			"who_can_message_first":  p.WhoCanMessageFirst,
			"who_can_friend_request": p.WhoCanFriend,
			"who_can_comment":        p.WhoCanComment,
			"options":                privacyOptions,
		})
		return
	}
	if r.Method != http.MethodPut && r.Method != http.MethodPatch && r.Method != http.MethodPost {
		jsonErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
		return
	}
	var req struct {
		WhoCanMessageFirst *string `json:"who_can_message_first"`
		WhoCanFriend       *string `json:"who_can_friend_request"`
		WhoCanComment      *string `json:"who_can_comment"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonErr(w, http.StatusBadRequest, "bad_request", "invalid JSON body")
		return
	}
	updates := map[string]*string{
		"who_can_message_first":  req.WhoCanMessageFirst,
		"who_can_friend_request": req.WhoCanFriend,
		"who_can_comment":        req.WhoCanComment,
	}
	for field, val := range updates {
		if val == nil {
			continue
		}
		v := strings.ToLower(strings.TrimSpace(*val))
		if !validPrivacyValue(field, v) {
			jsonErr(w, http.StatusBadRequest, "invalid_privacy_value", field+" has invalid value")
			return
		}
		*val = v
	}
	if req.WhoCanMessageFirst != nil {
		p.WhoCanMessageFirst = *req.WhoCanMessageFirst
	}
	if req.WhoCanFriend != nil {
		p.WhoCanFriend = *req.WhoCanFriend
	}
	if req.WhoCanComment != nil {
		p.WhoCanComment = *req.WhoCanComment
	}
	if _, err := s.pool.Exec(r.Context(), `
		INSERT INTO privacy_settings (user_id, who_can_message_first, who_can_friend_request, who_can_comment, updated_at)
		VALUES ($1, $2, $3, $4, now())
		ON CONFLICT (user_id) DO UPDATE SET
			who_can_message_first = EXCLUDED.who_can_message_first,
			who_can_friend_request = EXCLUDED.who_can_friend_request,
			who_can_comment = EXCLUDED.who_can_comment,
			updated_at = now()`, userID, p.WhoCanMessageFirst, p.WhoCanFriend, p.WhoCanComment); err != nil {
		log.Printf("privacy update: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not update privacy settings")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"who_can_message_first":  p.WhoCanMessageFirst,
		"who_can_friend_request": p.WhoCanFriend,
		"who_can_comment":        p.WhoCanComment,
		"options":                privacyOptions,
	})
}

func (s *server) isBotUser(ctx context.Context, userID int64) bool {
	var isBot bool
	_ = s.pool.QueryRow(ctx, `SELECT COALESCE(is_bot, false) FROM users WHERE id = $1`, userID).Scan(&isBot)
	return isBot
}

func (s *server) areFriends(ctx context.Context, a, b int64) bool {
	var ok bool
	_ = s.pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM friendships
			WHERE status = 'accepted' AND
			  ((user_id = $1 AND friend_id = $2) OR (user_id = $2 AND friend_id = $1))
		)`, a, b).Scan(&ok)
	return ok
}

func (s *server) areFriendsOfFriends(ctx context.Context, a, b int64) bool {
	var ok bool
	_ = s.pool.QueryRow(ctx, `
		WITH edges AS (
			SELECT user_id AS a, friend_id AS b FROM friendships WHERE status = 'accepted'
			UNION
			SELECT friend_id AS a, user_id AS b FROM friendships WHERE status = 'accepted'
		)
		SELECT EXISTS (
			SELECT 1 FROM edges e1 JOIN edges e2 ON e1.b = e2.a
			WHERE e1.a = $1 AND e2.b = $2
		)`, a, b).Scan(&ok)
	return ok
}
