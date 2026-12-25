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
	WhoCanMessageFirst     string `json:"who_can_message_first"`
	WhoCanFriend           string `json:"who_can_friend_request"`
	WhoCanComment          string `json:"who_can_comment"`
	WhoCanViewPosts        string `json:"who_can_view_posts"`
	WhoCanSeeSubscriptions string `json:"who_can_see_subscriptions"`
	WhoCanSeeSubscribers   string `json:"who_can_see_subscribers"`
	ProfileType            string `json:"profile_type"`
}

func defaultPrivacy() privacySettings {
	return privacySettings{
		WhoCanMessageFirst:     "request",
		WhoCanFriend:           "all",
		WhoCanComment:          "all",
		WhoCanViewPosts:        "all",
		WhoCanSeeSubscriptions: "all",
		WhoCanSeeSubscribers:   "all",
		ProfileType:            "public",
	}
}

var privacyOptions = map[string][]string{
	"who_can_message_first":     {"all", "request", "nobody"},
	"who_can_friend_request":    {"all", "friends_of_friends", "nobody"},
	"who_can_comment":           {"all", "friends", "nobody"},
	"who_can_view_posts":        {"all", "friends", "friends_of_friends"},
	"who_can_see_subscriptions": {"all", "friends", "friends_of_friends", "nobody"},
	"who_can_see_subscribers":   {"all", "friends", "friends_of_friends", "nobody"},
	"profile_type":              {"public", "private"},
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
		SELECT who_can_message_first, who_can_friend_request, who_can_comment,
		       who_can_view_posts, who_can_see_subscriptions, who_can_see_subscribers, profile_type
		FROM privacy_settings WHERE user_id = $1`, userID).
		Scan(&p.WhoCanMessageFirst, &p.WhoCanFriend, &p.WhoCanComment, &p.WhoCanViewPosts,
			&p.WhoCanSeeSubscriptions, &p.WhoCanSeeSubscribers, &p.ProfileType)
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
			"who_can_message_first":     p.WhoCanMessageFirst,
			"who_can_friend_request":    p.WhoCanFriend,
			"who_can_comment":           p.WhoCanComment,
			"who_can_view_posts":        p.WhoCanViewPosts,
			"who_can_see_subscriptions": p.WhoCanSeeSubscriptions,
			"who_can_see_subscribers":   p.WhoCanSeeSubscribers,
			"profile_type":              p.ProfileType,
			"options":                   privacyOptions,
		})
		return
	}
	if r.Method != http.MethodPut && r.Method != http.MethodPatch && r.Method != http.MethodPost {
		jsonErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
		return
	}
	var req struct {
		WhoCanMessageFirst     *string `json:"who_can_message_first"`
		WhoCanFriend           *string `json:"who_can_friend_request"`
		WhoCanComment          *string `json:"who_can_comment"`
		WhoCanViewPosts        *string `json:"who_can_view_posts"`
		WhoCanSeeSubscriptions *string `json:"who_can_see_subscriptions"`
		WhoCanSeeSubscribers   *string `json:"who_can_see_subscribers"`
		ProfileType            *string `json:"profile_type"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonErr(w, http.StatusBadRequest, "bad_request", "invalid JSON body")
		return
	}
	updates := map[string]*string{
		"who_can_message_first":     req.WhoCanMessageFirst,
		"who_can_friend_request":    req.WhoCanFriend,
		"who_can_comment":           req.WhoCanComment,
		"who_can_view_posts":        req.WhoCanViewPosts,
		"who_can_see_subscriptions": req.WhoCanSeeSubscriptions,
		"who_can_see_subscribers":   req.WhoCanSeeSubscribers,
		"profile_type":              req.ProfileType,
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
	if req.WhoCanViewPosts != nil {
		p.WhoCanViewPosts = *req.WhoCanViewPosts
	}
	if req.WhoCanSeeSubscriptions != nil {
		p.WhoCanSeeSubscriptions = *req.WhoCanSeeSubscriptions
	}
	if req.WhoCanSeeSubscribers != nil {
		p.WhoCanSeeSubscribers = *req.WhoCanSeeSubscribers
	}
	if req.ProfileType != nil {
		p.ProfileType = *req.ProfileType
	}
	if _, err := s.pool.Exec(r.Context(), `
		INSERT INTO privacy_settings (user_id, who_can_message_first, who_can_friend_request, who_can_comment,
		                              who_can_view_posts, who_can_see_subscriptions, who_can_see_subscribers, profile_type, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, now())
		ON CONFLICT (user_id) DO UPDATE SET
			who_can_message_first = EXCLUDED.who_can_message_first,
			who_can_friend_request = EXCLUDED.who_can_friend_request,
			who_can_comment = EXCLUDED.who_can_comment,
			who_can_view_posts = EXCLUDED.who_can_view_posts,
			who_can_see_subscriptions = EXCLUDED.who_can_see_subscriptions,
			who_can_see_subscribers = EXCLUDED.who_can_see_subscribers,
			profile_type = EXCLUDED.profile_type,
			updated_at = now()`, userID, p.WhoCanMessageFirst, p.WhoCanFriend, p.WhoCanComment,
		p.WhoCanViewPosts, p.WhoCanSeeSubscriptions, p.WhoCanSeeSubscribers, p.ProfileType); err != nil {
		log.Printf("privacy update: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not update privacy settings")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"who_can_message_first":     p.WhoCanMessageFirst,
		"who_can_friend_request":    p.WhoCanFriend,
		"who_can_comment":           p.WhoCanComment,
		"who_can_view_posts":        p.WhoCanViewPosts,
		"who_can_see_subscriptions": p.WhoCanSeeSubscriptions,
		"who_can_see_subscribers":   p.WhoCanSeeSubscribers,
		"profile_type":              p.ProfileType,
		"options":                   privacyOptions,
	})
}

// canViewProfile: закрытый профиль (profile_type=private) виден только самому
// владельцу и его друзьям.
func (s *server) canViewProfile(ctx context.Context, viewerID, ownerID int64) (bool, error) {
	if viewerID == ownerID || viewerID == 0 && ownerID == 0 {
		return true, nil
	}
	p, err := s.getPrivacy(ctx, ownerID)
	if err != nil {
		return false, err
	}
	if p.ProfileType != "private" {
		return true, nil
	}
	return s.areFriends(ctx, viewerID, ownerID), nil
}

// canViewPosts учитывает и тип профиля (закрытый профиль скрывает посты от
// не-друзей), и настройку who_can_view_posts.
func (s *server) canViewPosts(ctx context.Context, viewerID, ownerID int64) (bool, error) {
	if viewerID == ownerID {
		return true, nil
	}
	p, err := s.getPrivacy(ctx, ownerID)
	if err != nil {
		return false, err
	}
	friends := s.areFriends(ctx, viewerID, ownerID)
	if p.ProfileType == "private" && !friends {
		return false, nil
	}
	switch p.WhoCanViewPosts {
	case "friends":
		return friends, nil
	case "friends_of_friends":
		if friends {
			return true, nil
		}
		return s.areFriendsOfFriends(ctx, viewerID, ownerID), nil
	default:
		return true, nil
	}
}

// canViewSubscriptionList управляет видимостью списка подписок
// (subscriptions=false) или подписчиков (subscribers=true).
func (s *server) canViewSubscriptionList(ctx context.Context, viewerID, ownerID int64, subscribers bool) (bool, error) {
	if viewerID == ownerID {
		return true, nil
	}
	p, err := s.getPrivacy(ctx, ownerID)
	if err != nil {
		return false, err
	}
	value := p.WhoCanSeeSubscriptions
	if subscribers {
		value = p.WhoCanSeeSubscribers
	}
	switch value {
	case "friends":
		return s.areFriends(ctx, viewerID, ownerID), nil
	case "friends_of_friends":
		if s.areFriends(ctx, viewerID, ownerID) {
			return true, nil
		}
		return s.areFriendsOfFriends(ctx, viewerID, ownerID), nil
	case "nobody":
		return false, nil
	default:
		return true, nil
	}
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
