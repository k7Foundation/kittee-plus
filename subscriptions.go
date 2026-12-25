package main

import (
	"context"
	"net/http"
)

// Подписки на пользователей. Отношение хранится в существующей таблице
// followers, поэтому старые клиенты, лента и рекомендации продолжают работать.
// Если кто-то подписывается на того, кто уже подписан на него, они становятся
// друзьями (friendships -> accepted в обе стороны).

func (s *server) handleSubscriptions(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(userIDKey).(int64)
	limit, offset := pagination(r)
	rows, err := s.pool.Query(r.Context(), `
		SELECT u.id, ltrim(u.username, '@'), COALESCE(u.displayusername, ltrim(u.username, '@')),
		       COALESCE(u.avatar_url, '/assets/noavatar.png'),
		       EXISTS (SELECT 1 FROM followers r WHERE r.follower_id = u.id AND r.followed_id = $1),
		       COALESCE(a.is_admin,false), COALESCE(a.is_moder,false), COALESCE(a.verifica,false),
		       COALESCE(a.maxed_verifica,false), COALESCE(a.kittee_account,false)
		FROM followers f
		JOIN users u ON u.id = f.followed_id
		LEFT JOIN advcusers a ON a.user_id = u.id
		WHERE f.follower_id = $1
		ORDER BY f.created_at DESC, u.id DESC
		LIMIT $2 OFFSET $3`, userID, limit, offset)
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not load subscriptions")
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id int64
		var login, display, avatar string
		var mutual, admin, moder, verifica, maxed, account bool
		if rows.Scan(&id, &login, &display, &avatar, &mutual,
			&admin, &moder, &verifica, &maxed, &account) == nil {
			items = append(items, map[string]any{
				"id":           id,
				"login":        login,
				"display_name": display,
				"avatar_url":   avatar,
				"badges":       badgePaths(admin, moder, verifica, maxed, account),
				"mutual":       mutual,
			})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"subscriptions": items, "limit": limit, "offset": offset})
}

// GET /users/{id}/subscriptions — кому этот пользователь подписан.
func (s *server) handleUserSubscriptions(w http.ResponseWriter, r *http.Request) {
	targetID, ok := s.resolveUserRef(r, r.PathValue("id"))
	if !ok {
		jsonErr(w, http.StatusNotFound, "not_found", "user not found")
		return
	}
	viewerID := r.Context().Value(userIDKey).(int64)
	allowed, err := s.canViewSubscriptionList(r.Context(), viewerID, targetID, false)
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not check privacy")
		return
	}
	if !allowed {
		jsonErr(w, http.StatusForbidden, "subscriptions_private", "пользователь ограничил доступ к списку подписок")
		return
	}
	limit, offset := pagination(r)
	rows, err := s.pool.Query(r.Context(), `
		SELECT u.id, ltrim(u.username, '@'), COALESCE(u.displayusername, ltrim(u.username, '@')),
		       COALESCE(u.avatar_url, '/assets/noavatar.png'),
		       EXISTS (SELECT 1 FROM followers r WHERE r.follower_id = u.id AND r.followed_id = $1),
		       COALESCE(a.is_admin,false), COALESCE(a.is_moder,false), COALESCE(a.verifica,false),
		       COALESCE(a.maxed_verifica,false), COALESCE(a.kittee_account,false)
		FROM followers f
		JOIN users u ON u.id = f.followed_id
		LEFT JOIN advcusers a ON a.user_id = u.id
		WHERE f.follower_id = $1
		ORDER BY f.created_at DESC, u.id DESC
		LIMIT $2 OFFSET $3`, targetID, limit, offset)
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not load subscriptions")
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id int64
		var login, display, avatar string
		var mutual, admin, moder, verifica, maxed, account bool
		if rows.Scan(&id, &login, &display, &avatar, &mutual,
			&admin, &moder, &verifica, &maxed, &account) == nil {
			items = append(items, map[string]any{
				"id":           id,
				"login":        login,
				"display_name": display,
				"avatar_url":   avatar,
				"badges":       badgePaths(admin, moder, verifica, maxed, account),
				"mutual":       mutual,
			})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"subscriptions": items, "limit": limit, "offset": offset})
}

// GET /users/{id}/subscribers — кто подписан на этого пользователя.
func (s *server) handleSubscribers(w http.ResponseWriter, r *http.Request) {
	targetID, ok := s.resolveUserRef(r, r.PathValue("id"))
	if !ok {
		jsonErr(w, http.StatusNotFound, "not_found", "user not found")
		return
	}
	viewerID := r.Context().Value(userIDKey).(int64)
	allowed, err := s.canViewSubscriptionList(r.Context(), viewerID, targetID, true)
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not check privacy")
		return
	}
	if !allowed {
		jsonErr(w, http.StatusForbidden, "subscribers_private", "пользователь ограничил доступ к списку подписчиков")
		return
	}
	limit, offset := pagination(r)
	rows, err := s.pool.Query(r.Context(), `
		SELECT u.id, ltrim(u.username, '@'), COALESCE(u.displayusername, ltrim(u.username, '@')),
		       COALESCE(u.avatar_url, '/assets/noavatar.png'),
		       EXISTS (SELECT 1 FROM followers r WHERE r.follower_id = $1 AND r.followed_id = u.id),
		       COALESCE(a.is_admin,false), COALESCE(a.is_moder,false), COALESCE(a.verifica,false),
		       COALESCE(a.maxed_verifica,false), COALESCE(a.kittee_account,false)
		FROM followers f
		JOIN users u ON u.id = f.follower_id
		LEFT JOIN advcusers a ON a.user_id = u.id
		WHERE f.followed_id = $1
		ORDER BY f.created_at DESC, u.id DESC
		LIMIT $2 OFFSET $3`, targetID, limit, offset)
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not load subscribers")
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id int64
		var login, display, avatar string
		var mutual, admin, moder, verifica, maxed, account bool
		if rows.Scan(&id, &login, &display, &avatar, &mutual,
			&admin, &moder, &verifica, &maxed, &account) == nil {
			items = append(items, map[string]any{
				"id":           id,
				"login":        login,
				"display_name": display,
				"avatar_url":   avatar,
				"badges":       badgePaths(admin, moder, verifica, maxed, account),
				"mutual":       mutual,
			})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"subscribers": items, "limit": limit, "offset": offset})
}

func (s *server) handleSubscribe(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(userIDKey).(int64)
	targetID, ok := s.resolveUserRef(r, r.PathValue("id"))
	if !ok {
		jsonErr(w, http.StatusNotFound, "not_found", "user not found")
		return
	}
	if targetID == userID {
		jsonErr(w, http.StatusBadRequest, "bad_request", "cannot subscribe to yourself")
		return
	}

	if r.Method == http.MethodDelete {
		if _, err := s.pool.Exec(r.Context(), `
			DELETE FROM followers WHERE follower_id=$1 AND followed_id=$2`, userID, targetID); err != nil {
			jsonErr(w, http.StatusInternalServerError, "internal", "could not unsubscribe")
			return
		}
		var subscribers int64
		_ = s.pool.QueryRow(r.Context(), `SELECT count(*) FROM followers WHERE followed_id=$1`, targetID).Scan(&subscribers)
		writeJSON(w, http.StatusOK, map[string]any{
			"status":      "ok",
			"subscribed":  false,
			"subscribers": subscribers,
		})
		return
	}

	tag, err := s.pool.Exec(r.Context(), `
		INSERT INTO followers (follower_id, followed_id) VALUES ($1,$2)
		ON CONFLICT (follower_id, followed_id) DO NOTHING`, userID, targetID)
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not subscribe")
		return
	}
	if tag.RowsAffected() > 0 {
		var actorLogin string
		_ = s.pool.QueryRow(r.Context(), `SELECT ltrim(username, '@') FROM users WHERE id=$1`, userID).Scan(&actorLogin)
		s.SendNotification(r.Context(), targetID, userID, "follow", "follow_user", nil, nil,
			map[string]string{"actor": "@" + actorLogin})
	}

	var mutual bool
	if err := s.pool.QueryRow(r.Context(), `
		SELECT EXISTS(SELECT 1 FROM followers WHERE follower_id=$1 AND followed_id=$2)`,
		targetID, userID).Scan(&mutual); err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not check subscription")
		return
	}
	if mutual {
		if err := s.makeFriendsFromSubscriptions(r.Context(), userID, targetID); err != nil {
			jsonErr(w, http.StatusInternalServerError, "internal", "could not update friends")
			return
		}
	}
	var subscribers int64
	_ = s.pool.QueryRow(r.Context(), `SELECT count(*) FROM followers WHERE followed_id=$1`, targetID).Scan(&subscribers)
	writeJSON(w, http.StatusOK, map[string]any{
		"status":      "ok",
		"subscribed":  true,
		"mutual":      mutual,
		"subscribers": subscribers,
	})
}

// makeFriendsFromSubscriptions делает дружбу двусторонней и подтверждённой.
func (s *server) makeFriendsFromSubscriptions(ctx context.Context, a, b int64) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `
		INSERT INTO friendships (user_id, friend_id, status) VALUES ($1,$2,'accepted'), ($2,$1,'accepted')
		ON CONFLICT (user_id, friend_id) DO UPDATE SET status='accepted'`, a, b); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
