package main

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

func pathID(r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	return id, err == nil && id > 0
}

// userRef принимает и числовой ID, и username (с @ или без) в JSON-теле.
type userRef string

func (u *userRef) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		*u = userRef(strings.TrimSpace(s))
		return nil
	}
	var id int64
	if err := json.Unmarshal(data, &id); err == nil {
		*u = userRef(strconv.FormatInt(id, 10))
		return nil
	}
	return errors.New("user id must be a numeric id or username")
}

// resolveUserRef находит пользователя по числовому ID или username.
func (s *server) resolveUserRef(r *http.Request, raw string) (int64, bool) {
	raw = strings.TrimSpace(strings.TrimPrefix(raw, "@"))
	if raw == "" {
		return 0, false
	}
	if id, err := strconv.ParseInt(raw, 10, 64); err == nil {
		if id <= 0 {
			return 0, false
		}
		var exists bool
		if err := s.pool.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM users WHERE id=$1)`, id).Scan(&exists); err != nil {
			return 0, false
		}
		return id, exists
	}
	var id int64
	err := s.pool.QueryRow(r.Context(), `
		SELECT id FROM users WHERE id <> 0 AND lower(ltrim(username, '@')) = lower($1) LIMIT 1`, raw).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) || err != nil {
		return 0, false
	}
	return id, true
}

type profileResponse struct {
	ID            int64     `json:"id"`
	Login         string    `json:"login"`
	Email         string    `json:"email"`
	DisplayName   *string   `json:"display_username"`
	AvatarURL     *string   `json:"avatar_url"`
	BannerURL     *string   `json:"banner_url"`
	Badges        []string  `json:"badges"`
	Followers     int64     `json:"followers"`
	Following     int64     `json:"following"`
	Posts         int64     `json:"posts"`
	IsFollowing   bool      `json:"is_following"`
	Subscribers   int64     `json:"subscribers"`
	Subscriptions int64     `json:"subscriptions"`
	IsSubscribed  bool      `json:"is_subscribed"`
	IsMutual      bool      `json:"is_mutual"`
	IsSelf        bool      `json:"is_self"`
	KV            bool      `json:"kv"`
	OriginalKV    bool      `json:"original_kv_user"`
	Migrated      bool      `json:"account_migrated"`
	CreatedAt     time.Time `json:"created_at"`
}

func (s *server) handleProfile(w http.ResponseWriter, r *http.Request) {
	viewerID := r.Context().Value(userIDKey).(int64)
	targetID, ok := s.resolveUserRef(r, r.PathValue("id"))
	if !ok {
		jsonErr(w, http.StatusNotFound, "not_found", "user not found")
		return
	}
	if allowed, err := s.canViewProfile(r.Context(), viewerID, targetID); err != nil {
		log.Printf("profile privacy: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not check privacy")
		return
	} else if !allowed {
		jsonErr(w, http.StatusForbidden, "profile_private", "профиль закрыт: доступ только для друзей")
		return
	}
	var p profileResponse
	var admin, moder, verifica, maxed, account bool
	err := s.pool.QueryRow(r.Context(), `
		SELECT u.id, ltrim(u.username, '@'), COALESCE(u.email, ''), u.displayusername, COALESCE(u.avatar_url, '/assets/noavatar.png'), COALESCE(u.banner_url, '/assets/standartbanner.png'), COALESCE(u.created_at, u.updated_at, now()),
		       COALESCE(a.is_admin,false), COALESCE(a.is_moder,false), COALESCE(a.verifica,false),
		       COALESCE(a.maxed_verifica,false), COALESCE(a.kittee_account,false),
		       (SELECT count(*) FROM followers f WHERE f.followed_id = u.id),
		       (SELECT count(*) FROM followers f WHERE f.follower_id = u.id),
		       (SELECT count(*) FROM posts p WHERE p.user_id = u.id),
		       EXISTS (SELECT 1 FROM followers f WHERE f.follower_id = $2 AND f.followed_id = u.id),
		       EXISTS (SELECT 1 FROM followers f WHERE f.follower_id = u.id AND f.followed_id = $2),
		       `+s.kvExpr("u")+`
		FROM users u LEFT JOIN advcusers a ON a.user_id = u.id WHERE u.id = $1`,
		targetID, viewerID).
		Scan(&p.ID, &p.Login, &p.Email, &p.DisplayName, &p.AvatarURL, &p.BannerURL, &p.CreatedAt,
			&admin, &moder, &verifica, &maxed, &account,
			&p.Followers, &p.Following, &p.Posts, &p.IsFollowing, &p.IsMutual, &p.KV)
	if errors.Is(err, pgx.ErrNoRows) {
		jsonErr(w, http.StatusNotFound, "not_found", "user not found")
		return
	}
	if err != nil {
		log.Printf("profile query: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not load profile")
		return
	}
	p.Badges = badgePaths(admin, moder, verifica, maxed, account)
	p.Subscribers = p.Followers
	p.Subscriptions = p.Following
	p.IsSubscribed = p.IsFollowing
	p.IsSelf = viewerID == targetID
	p.OriginalKV = p.KV
	p.Migrated = p.KV
	writeJSON(w, http.StatusOK, p)
}

type publicProfilePost struct {
	ID              int64               `json:"id"`
	Body            string              `json:"body"`
	BodyHTML        string              `json:"body_html"`
	ClientCommand   map[string]string   `json:"client_command,omitempty"`
	ClientCommands  []ClientCommandInfo `json:"client_commands,omitempty"`
	MarkdownEnabled bool                `json:"markdown_enabled"`
	CreatedAt       time.Time           `json:"created_at"`
	AIGenerated     bool                `json:"ai_generated"`
	Likes           int64               `json:"likes"`
	Comments        int64               `json:"comments"`
	Images          []feedImage         `json:"images"`
}

type publicProfileResponse struct {
	ID             int64               `json:"id"`
	Login          string              `json:"login"`
	DisplayName    *string             `json:"display_name"`
	AvatarURL      *string             `json:"avatar_url"`
	BannerURL      *string             `json:"banner_url"`
	Badges         []string            `json:"badges"`
	Followers      int64               `json:"followers"`
	Following      int64               `json:"following"`
	Subscribers    int64               `json:"subscribers"`
	Subscriptions  int64               `json:"subscriptions"`
	IsSubscribed   bool                `json:"is_subscribed"`
	IsMutual       bool                `json:"is_mutual"`
	Posts          int64               `json:"posts"`
	PostsList      []publicProfilePost `json:"posts_list"`
	CreatedAt      time.Time           `json:"created_at"`
	MigratedFromKV bool                `json:"migrated_from_kv"`
}

// optionalViewerID возвращает ID авторизованного пользователя для публичного
// профиля или 0, если токена нет/он недействителен. Публичный профиль не
// требует авторизации, но если передан Bearer-токен, показывает подписки.
func (s *server) optionalViewerID(r *http.Request) int64 {
	header := r.Header.Get("Authorization")
	if !strings.HasPrefix(header, "Bearer ") {
		return 0
	}
	token := strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
	if token == "" {
		return 0
	}
	var userID int64
	err := s.pool.QueryRow(r.Context(), `
		SELECT u.id FROM users u
		WHERE u.id = COALESCE(
			(SELECT s.user_id FROM sessions s WHERE s.token_hash=$1 AND s.expires_at > now() LIMIT 1),
			(SELECT t.user_id FROM mcp_tokens t WHERE t.token_hash=$1 AND t.revoked_at IS NULL LIMIT 1)
		)`, hashToken(token)).Scan(&userID)
	if err != nil {
		return 0
	}
	return userID
}

// handlePublicProfile отдаёт публичный профиль по username без авторизации.
// Закрытые профили (profile_type=private) недоступны; почта не отдаётся.
func (s *server) handlePublicProfile(w http.ResponseWriter, r *http.Request) {
	username := strings.TrimSpace(r.PathValue("username"))
	username = strings.TrimPrefix(username, "@")
	if username == "" || len(username) > 100 {
		jsonErr(w, http.StatusBadRequest, "invalid_username", "invalid username")
		return
	}
	viewerID := s.optionalViewerID(r)
	var p publicProfileResponse
	var admin, moder, verifica, maxed, account bool
	var profileType string
	err := s.pool.QueryRow(r.Context(), `
		SELECT u.id, ltrim(u.username, '@'), u.displayusername,
		       COALESCE(u.avatar_url, '/assets/noavatar.png'),
		       COALESCE(u.banner_url, '/assets/standartbanner.png'),
		       COALESCE(u.created_at, u.updated_at, now()),
		       COALESCE(a.is_admin,false), COALESCE(a.is_moder,false), COALESCE(a.verifica,false),
		       COALESCE(a.maxed_verifica,false), COALESCE(a.kittee_account,false),
		       (SELECT count(*) FROM followers f WHERE f.followed_id = u.id),
		       (SELECT count(*) FROM followers f WHERE f.follower_id = u.id),
		       (SELECT count(*) FROM posts p WHERE p.user_id = u.id),
		       EXISTS (SELECT 1 FROM followers f WHERE f.follower_id = $2 AND f.followed_id = u.id),
		       EXISTS (SELECT 1 FROM followers f WHERE f.follower_id = u.id AND f.followed_id = $2),
		       COALESCE(ps.profile_type, 'public'),
		       (`+s.kvExpr("u")+` AND COALESCE(u.created_at, u.updated_at, now()) < TIMESTAMP '2026-08-01')
		FROM users u
		LEFT JOIN advcusers a ON a.user_id = u.id
		LEFT JOIN privacy_settings ps ON ps.user_id = u.id
		WHERE u.id <> 0 AND lower(ltrim(u.username, '@')) = lower($1)
		LIMIT 1`, username, viewerID).
		Scan(&p.ID, &p.Login, &p.DisplayName, &p.AvatarURL, &p.BannerURL, &p.CreatedAt,
			&admin, &moder, &verifica, &maxed, &account,
			&p.Followers, &p.Following, &p.Posts, &p.IsSubscribed, &p.IsMutual, &profileType, &p.MigratedFromKV)
	if errors.Is(err, pgx.ErrNoRows) {
		jsonErr(w, http.StatusNotFound, "not_found", "user not found")
		return
	}
	if err != nil {
		log.Printf("public profile query: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not load profile")
		return
	}
	if profileType == "private" {
		jsonErr(w, http.StatusForbidden, "profile_private", "профиль закрыт")
		return
	}
	p.Badges = badgePaths(admin, moder, verifica, maxed, account)
	p.Subscribers = p.Followers
	p.Subscriptions = p.Following
	p.PostsList = []publicProfilePost{}

	rows, err := s.pool.Query(r.Context(), `
		SELECT p.id, p.body, p.created_at, p.ai_generated, p.markdown_enabled,
		       (SELECT count(*) FROM post_likes l WHERE l.post_id=p.id),
		       (SELECT count(*) FROM comments c WHERE c.post_id=p.id)
		FROM posts p WHERE p.user_id=$1 AND p.hidden = false ORDER BY p.created_at DESC LIMIT 50`, p.ID)
	if err != nil {
		log.Printf("public profile posts: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not load posts")
		return
	}
	postIDs := []int64{}
	for rows.Next() {
		var post publicProfilePost
		if rows.Scan(&post.ID, &post.Body, &post.CreatedAt, &post.AIGenerated, &post.MarkdownEnabled, &post.Likes, &post.Comments) == nil {
			post.Images = []feedImage{}
			post.ClientCommands = clientCommandsForPost(post.Body)
			post.ClientCommand, _ = clientUpdateForPost(post.Body)
			post.BodyHTML = renderPostBody(post.Body, post.MarkdownEnabled)
			p.PostsList = append(p.PostsList, post)
			postIDs = append(postIDs, post.ID)
		}
	}
	rows.Close()

	if len(postIDs) > 0 {
		imageRows, err := s.pool.Query(r.Context(), `
			SELECT id, post_id, path, COALESCE(thumb_path, ''), position
			FROM post_images WHERE post_id = ANY($1) ORDER BY post_id, position, id`, postIDs)
		if err != nil {
			log.Printf("public profile post images: %v", err)
			jsonErr(w, http.StatusInternalServerError, "internal", "could not load posts")
			return
		}
		imagesByPost := make(map[int64][]feedImage)
		for imageRows.Next() {
			var image feedImage
			var postID int64
			if imageRows.Scan(&image.ID, &postID, &image.Path, &image.ThumbPath, &image.Position) == nil {
				imagesByPost[postID] = append(imagesByPost[postID], image)
			}
		}
		imageRows.Close()
		for i := range p.PostsList {
			if images := imagesByPost[p.PostsList[i].ID]; images != nil {
				p.PostsList[i].Images = images
			}
		}
	}

	writeJSON(w, http.StatusOK, p)
}

func (s *server) handleUserPosts(w http.ResponseWriter, r *http.Request) {
	viewerID := r.Context().Value(userIDKey).(int64)
	targetID, ok := s.resolveUserRef(r, r.PathValue("id"))
	if !ok {
		jsonErr(w, http.StatusNotFound, "not_found", "user not found")
		return
	}
	if allowed, err := s.canViewPosts(r.Context(), viewerID, targetID); err != nil {
		log.Printf("user posts privacy: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not check privacy")
		return
	} else if !allowed {
		jsonErr(w, http.StatusForbidden, "posts_private", "автор ограничил доступ к постам")
		return
	}
	rows, err := s.pool.Query(r.Context(), `
		SELECT p.id, p.body, p.created_at, p.markdown_enabled,
		       (SELECT count(*) FROM post_likes l WHERE l.post_id=p.id),
		       (SELECT count(*) FROM comments c WHERE c.post_id=p.id)
		FROM posts p WHERE p.user_id=$1 AND p.hidden = false ORDER BY p.created_at DESC LIMIT 50`, targetID)
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not load posts")
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, likes, comments int64
		var body string
		var created time.Time
		var markdownEnabled bool
		if rows.Scan(&id, &body, &created, &markdownEnabled, &likes, &comments) == nil {
			item := map[string]any{
				"id": id, "body": body, "body_html": renderPostBody(body, markdownEnabled),
				"created_at": created, "likes": likes, "comments": comments,
				"markdown_enabled": markdownEnabled,
			}
			if cmds := clientCommandsForPost(body); len(cmds) > 0 {
				item["client_commands"] = cmds
			}
			if cmd, ok := clientUpdateForPost(body); ok {
				item["client_command"] = cmd
			}
			items = append(items, item)
		}
	}
	_ = viewerID
	writeJSON(w, http.StatusOK, map[string]any{"posts": items})
}

func (s *server) handleFollow(w http.ResponseWriter, r *http.Request) {
	viewerID := r.Context().Value(userIDKey).(int64)
	targetID, ok := s.resolveUserRef(r, r.PathValue("id"))
	if !ok {
		jsonErr(w, http.StatusNotFound, "not_found", "user not found")
		return
	}
	if targetID == viewerID {
		jsonErr(w, http.StatusBadRequest, "bad_request", "invalid user id")
		return
	}
	var err error
	notifyFollow := false
	if r.Method == http.MethodDelete {
		_, err = s.pool.Exec(r.Context(), `DELETE FROM followers WHERE follower_id=$1 AND followed_id=$2`, viewerID, targetID)
	} else {
		var tag interface{ RowsAffected() int64 }
		tag, err = s.pool.Exec(r.Context(), `
			INSERT INTO followers (follower_id, followed_id) VALUES ($1, $2)
			ON CONFLICT (follower_id, followed_id) DO NOTHING`, viewerID, targetID)
		if err == nil && tag != nil && tag.RowsAffected() > 0 {
			notifyFollow = true
		}
	}
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not update follow")
		return
	}
	if notifyFollow {
		var actorLogin string
		_ = s.pool.QueryRow(r.Context(), `SELECT ltrim(username, '@') FROM users WHERE id = $1`, viewerID).Scan(&actorLogin)
		s.SendNotification(r.Context(), targetID, viewerID, "follow", "follow_user", nil, nil,
			map[string]string{"actor": "@" + actorLogin})
	}
	var followers int64
	_ = s.pool.QueryRow(r.Context(), `SELECT count(*) FROM followers WHERE followed_id=$1`, targetID).Scan(&followers)
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "followers": followers})
}

type commentItem struct {
	ID        int64     `json:"id"`
	PostID    int64     `json:"post_id"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
	Author    struct {
		ID        int64    `json:"id"`
		Login     string   `json:"login"`
		AvatarURL *string  `json:"avatar_url"`
		Badges    []string `json:"badges"`
	} `json:"author"`
}

func (s *server) handleComments(w http.ResponseWriter, r *http.Request) {
	postID, ok := pathID(r, "id")
	if !ok {
		jsonErr(w, http.StatusBadRequest, "bad_request", "invalid post id")
		return
	}
	if r.Method == http.MethodPost {
		userID := r.Context().Value(userIDKey).(int64)
		if muted, reason, until, err := s.checkMuted(r.Context(), userID); err != nil {
			jsonErr(w, http.StatusInternalServerError, "internal", "could not check moderation")
			return
		} else if muted {
			writeMutedError(w, reason, until)
			return
		}
		var req struct {
			Body string `json:"body"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Body) == "" {
			jsonErr(w, http.StatusBadRequest, "bad_request", "body is required")
			return
		}
		var ownerID int64
		var hidden bool
		if err := s.pool.QueryRow(r.Context(), `SELECT user_id, hidden FROM posts WHERE id = $1`, postID).Scan(&ownerID, &hidden); err != nil {
			jsonErr(w, http.StatusNotFound, "not_found", "post not found")
			return
		}
		if hidden {
			jsonErr(w, http.StatusNotFound, "not_found", "post not found")
			return
		}
		if ownerID != userID {
			privacy, err := s.getPrivacy(r.Context(), ownerID)
			if err != nil {
				jsonErr(w, http.StatusInternalServerError, "internal", "could not check privacy")
				return
			}
			if privacy.WhoCanComment == "nobody" {
				jsonErr(w, http.StatusForbidden, "comments_disabled", "автор запретил комментарии")
				return
			}
			if privacy.WhoCanComment == "friends" && !s.areFriends(r.Context(), userID, ownerID) {
				jsonErr(w, http.StatusForbidden, "friends_only", "комментировать могут только друзья автора")
				return
			}
		}
		var commentID int64
		err := s.pool.QueryRow(r.Context(), `
			INSERT INTO comments (post_id, user_id, body) VALUES ($1,$2,$3)
			RETURNING id`, postID, userID, strings.TrimSpace(req.Body)).Scan(&commentID)
		if err != nil {
			jsonErr(w, http.StatusInternalServerError, "internal", "could not add comment")
			return
		}
		var actorLogin string
		_ = s.pool.QueryRow(r.Context(), `SELECT ltrim(username, '@') FROM users WHERE id = $1`, userID).Scan(&actorLogin)
		preview := strings.TrimSpace(req.Body)
		if r := []rune(preview); len(r) > 80 {
			preview = string(r[:80]) + "…"
		}
		s.SendNotification(r.Context(), ownerID, userID, "comment", "comment_post", &postID, &commentID,
			map[string]string{"actor": "@" + actorLogin, "preview": preview})
		writeJSON(w, http.StatusCreated, map[string]string{"status": "ok"})
		return
	}

	rows, err := s.pool.Query(r.Context(), `
		SELECT c.id, c.post_id, c.body, c.created_at, u.id, ltrim(u.username, '@'), COALESCE(u.avatar_url, '/assets/noavatar.png'),
		       COALESCE(a.is_admin,false), COALESCE(a.is_moder,false), COALESCE(a.verifica,false),
		       COALESCE(a.maxed_verifica,false), COALESCE(a.kittee_account,false)
		FROM comments c
		JOIN posts p ON p.id = c.post_id AND p.hidden = false
		JOIN users u ON u.id = c.user_id
		LEFT JOIN advcusers a ON a.user_id = u.id
		WHERE c.post_id = $1 ORDER BY c.created_at ASC`, postID)
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not load comments")
		return
	}
	defer rows.Close()
	items := []commentItem{}
	for rows.Next() {
		var item commentItem
		var admin, moder, verifica, maxed, account bool
		if rows.Scan(&item.ID, &item.PostID, &item.Body, &item.CreatedAt,
			&item.Author.ID, &item.Author.Login, &item.Author.AvatarURL,
			&admin, &moder, &verifica, &maxed, &account) == nil {
			item.Author.Badges = badgePaths(admin, moder, verifica, maxed, account)
			items = append(items, item)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"comments": items})
}

func (s *server) handleCommentDelete(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(userIDKey).(int64)
	id, ok := pathID(r, "id")
	if !ok {
		jsonErr(w, http.StatusBadRequest, "bad_request", "invalid comment id")
		return
	}
	tag, err := s.pool.Exec(r.Context(), `DELETE FROM comments WHERE id=$1 AND user_id=$2`, id, userID)
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not delete comment")
		return
	}
	if tag.RowsAffected() == 0 {
		jsonErr(w, http.StatusForbidden, "forbidden", "not your comment")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

type groupItem struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	BannerURL   string `json:"banner_url"`
	Members     int64  `json:"members"`
	Joined      bool   `json:"joined"`
}

func (s *server) handleGroups(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(userIDKey).(int64)
	if r.Method == http.MethodPost {
		var req struct{ Name, Description string }
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Name) == "" {
			jsonErr(w, http.StatusBadRequest, "bad_request", "name is required")
			return
		}
		var id int64
		err := s.pool.QueryRow(r.Context(), `
			INSERT INTO conversations (type, name, description, created_by)
			VALUES ('group', $1, $2, $3) RETURNING id`, strings.TrimSpace(req.Name), req.Description, userID).Scan(&id)
		if err != nil {
			jsonErr(w, http.StatusInternalServerError, "internal", "could not create group")
			return
		}
		_, _ = s.pool.Exec(r.Context(), `
			INSERT INTO conversation_members (conversation_id, user_id, role) VALUES ($1,$2,'owner')`, id, userID)
		writeJSON(w, http.StatusCreated, map[string]any{"id": id, "status": "ok"})
		return
	}

	rows, err := s.pool.Query(r.Context(), `
		SELECT c.id, c.name, COALESCE(c.description,''), COALESCE(c.banner_url, '/assets/standartbanner.png'),
		       (SELECT count(*) FROM conversation_members m WHERE m.conversation_id=c.id),
		       EXISTS (SELECT 1 FROM conversation_members m WHERE m.conversation_id=c.id AND m.user_id=$1)
		FROM conversations c WHERE c.type='group' ORDER BY c.created_at DESC`, userID)
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not load groups")
		return
	}
	defer rows.Close()
	items := []groupItem{}
	for rows.Next() {
		var item groupItem
		if rows.Scan(&item.ID, &item.Name, &item.Description, &item.BannerURL, &item.Members, &item.Joined) == nil {
			items = append(items, item)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"groups": items})
}

func (s *server) handleGroupJoin(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(userIDKey).(int64)
	id, ok := pathID(r, "id")
	if !ok {
		jsonErr(w, http.StatusBadRequest, "bad_request", "invalid group id")
		return
	}
	_, err := s.pool.Exec(r.Context(), `
		INSERT INTO conversation_members (conversation_id, user_id) VALUES ($1,$2)
		ON CONFLICT (conversation_id, user_id) DO NOTHING`, id, userID)
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not join group")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *server) handleChats(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(userIDKey).(int64)
	if r.Method == http.MethodPost {
		var req struct {
			Type      string    `json:"type"`
			UserID    userRef   `json:"user_id"`
			Name      string    `json:"name"`
			MemberIDs []userRef `json:"member_ids"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			jsonErr(w, http.StatusBadRequest, "bad_request", "invalid JSON")
			return
		}
		switch req.Type {
		case "request":
			targetID, ok := s.resolveUserRef(r, string(req.UserID))
			if !ok || targetID == userID {
				jsonErr(w, http.StatusBadRequest, "bad_request", "invalid user")
				return
			}
			if !s.isBotUser(r.Context(), userID) && !s.areFriends(r.Context(), userID, targetID) {
				privacy, err := s.getPrivacy(r.Context(), targetID)
				if err == nil && privacy.WhoCanMessageFirst == "nobody" {
					jsonErr(w, http.StatusForbidden, "messages_disabled", "пользователь запретил писать ему первым")
					return
				}
			}
			var id int64
			err := s.pool.QueryRow(r.Context(), `
				INSERT INTO conversations (type, created_by, status) VALUES ('direct',$1,'pending') RETURNING id`, userID).Scan(&id)
			if err == nil {
				_, _ = s.pool.Exec(r.Context(), `INSERT INTO conversation_members (conversation_id,user_id) VALUES ($1,$2),($1,$3)`, id, userID, targetID)
			}
			if err != nil {
				jsonErr(w, http.StatusInternalServerError, "internal", "could not create chat request")
				return
			}
			writeJSON(w, http.StatusCreated, map[string]any{"id": id, "status": "pending"})
			return
		case "group":
			if strings.TrimSpace(req.Name) == "" {
				jsonErr(w, http.StatusBadRequest, "bad_request", "name is required")
				return
			}
			var id int64
			err := s.pool.QueryRow(r.Context(), `
				INSERT INTO conversations (type,name,created_by) VALUES ('group',$1,$2) RETURNING id`,
				strings.TrimSpace(req.Name), userID).Scan(&id)
			if err != nil {
				jsonErr(w, http.StatusInternalServerError, "internal", "could not create chat")
				return
			}
			memberIDs := make([]int64, 0, len(req.MemberIDs))
			for _, raw := range req.MemberIDs {
				memberID, ok := s.resolveUserRef(r, string(raw))
				if !ok {
					jsonErr(w, http.StatusBadRequest, "bad_request", "invalid user")
					return
				}
				if memberID != userID {
					memberIDs = append(memberIDs, memberID)
				}
			}
			_, _ = s.pool.Exec(r.Context(), `INSERT INTO conversation_members (conversation_id,user_id,role) VALUES ($1,$2,'owner')`, id, userID)
			for _, member := range memberIDs {
				_, _ = s.pool.Exec(r.Context(), `INSERT INTO conversation_members (conversation_id,user_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, id, member)
			}
			writeJSON(w, http.StatusCreated, map[string]any{"id": id, "status": "ok"})
			return
		default:
			targetID, ok := s.resolveUserRef(r, string(req.UserID))
			if !ok || targetID == userID {
				jsonErr(w, http.StatusBadRequest, "bad_request", "invalid user")
				return
			}
			isBot := s.isBotUser(r.Context(), userID)
			friends := s.areFriends(r.Context(), userID, targetID)

			// Если диалог уже существует (в том числе pending), приватность
			// не блокирует: получатель может открыть чат и принять запрос.
			var id int64
			err := s.pool.QueryRow(r.Context(), `
				SELECT c.id FROM conversations c
				JOIN conversation_members m1 ON m1.conversation_id=c.id AND m1.user_id=$1
				JOIN conversation_members m2 ON m2.conversation_id=c.id AND m2.user_id=$2
				WHERE c.type='direct' LIMIT 1`, userID, targetID).Scan(&id)
			if err == nil {
				var status string
				var creator int64
				if err := s.pool.QueryRow(r.Context(), `SELECT status, created_by FROM conversations WHERE id=$1`, id).Scan(&status, &creator); err != nil {
					jsonErr(w, http.StatusInternalServerError, "internal", "could not open chat")
					return
				}
				if status == "pending" && userID != creator {
					if _, err := s.pool.Exec(r.Context(), `UPDATE conversations SET status='active' WHERE id=$1 AND status='pending'`, id); err != nil {
						jsonErr(w, http.StatusInternalServerError, "internal", "could not accept chat")
						return
					}
				}
				writeJSON(w, http.StatusOK, map[string]any{"id": id, "status": "ok"})
				return
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				jsonErr(w, http.StatusInternalServerError, "internal", "could not open chat")
				return
			}

			// Боты могут свободно открывать личные чаты без дружбы и без ограничений приватности.
			if !friends && !isBot {
				privacy, err := s.getPrivacy(r.Context(), targetID)
				if err != nil {
					jsonErr(w, http.StatusInternalServerError, "internal", "could not check privacy")
					return
				}
				switch privacy.WhoCanMessageFirst {
				case "nobody":
					jsonErr(w, http.StatusForbidden, "messages_disabled", "пользователь запретил писать ему первым")
					return
				case "request":
					jsonErr(w, http.StatusForbidden, "chat_request_required", "пользователь принимает только запросы на чат")
					return
				}
			}

			if err := s.pool.QueryRow(r.Context(), `
				INSERT INTO conversations (type, created_by) VALUES ('direct',$1) RETURNING id`, userID).Scan(&id); err != nil {
				jsonErr(w, http.StatusInternalServerError, "internal", "could not open chat")
				return
			}
			if _, err := s.pool.Exec(r.Context(), `INSERT INTO conversation_members (conversation_id,user_id) VALUES ($1,$2),($1,$3)`, id, userID, targetID); err != nil {
				jsonErr(w, http.StatusInternalServerError, "internal", "could not open chat")
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"id": id, "status": "ok"})
			return
		}
	}

	rows, err := s.pool.Query(r.Context(), `
		SELECT c.id, c.type, COALESCE(c.name,''), COALESCE(c.banner_url, '/assets/standartbanner.png'), c.status,
		       (SELECT body FROM messages m WHERE m.conversation_id=c.id ORDER BY m.created_at DESC LIMIT 1),
		       (SELECT created_at FROM messages m WHERE m.conversation_id=c.id ORDER BY m.created_at DESC LIMIT 1)
		FROM conversations c JOIN conversation_members cm ON cm.conversation_id=c.id
		WHERE cm.user_id=$1 ORDER BY c.created_at DESC`, userID)
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not load chats")
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id int64
		var typ, name, banner, status string
		var lastBody *string
		var lastAt *time.Time
		if rows.Scan(&id, &typ, &name, &banner, &status, &lastBody, &lastAt) == nil {
			if lastBody != nil {
				decrypted := s.decryptChatBody(*lastBody)
				lastBody = &decrypted
			}
			items = append(items, map[string]any{
				"id": id, "type": typ, "name": name, "banner_url": banner,
				"status": status, "last_message": lastBody, "last_at": lastAt,
			})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"chats": items})
}

func (s *server) handleMessages(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(userIDKey).(int64)
	chatID, ok := pathID(r, "id")
	if !ok {
		jsonErr(w, http.StatusBadRequest, "bad_request", "invalid chat id")
		return
	}
	var member bool
	_ = s.pool.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM conversation_members WHERE conversation_id=$1 AND user_id=$2)`, chatID, userID).Scan(&member)
	if !member {
		jsonErr(w, http.StatusForbidden, "forbidden", "not a member")
		return
	}
	if r.Method == http.MethodPost {
		var status string
		var creator int64
		if err := s.pool.QueryRow(r.Context(), `SELECT status, created_by FROM conversations WHERE id=$1`, chatID).Scan(&status, &creator); err != nil {
			jsonErr(w, http.StatusInternalServerError, "internal", "could not load chat")
			return
		}
		if status == "pending" {
			jsonErr(w, http.StatusForbidden, "chat_request_pending", "чат ещё не принят")
			return
		}
		if muted, reason, until, err := s.checkMuted(r.Context(), userID); err != nil {
			jsonErr(w, http.StatusInternalServerError, "internal", "could not check moderation")
			return
		} else if muted {
			writeMutedError(w, reason, until)
			return
		}

		var req struct {
			Body string `json:"body"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Body) == "" {
			jsonErr(w, http.StatusBadRequest, "bad_request", "body is required")
			return
		}
		encrypted, err := s.encryptChatBody(strings.TrimSpace(req.Body))
		if err != nil {
			log.Printf("encrypt chat message: %v", err)
			jsonErr(w, http.StatusInternalServerError, "internal", "could not encrypt message")
			return
		}
		_, err = s.pool.Exec(r.Context(), `INSERT INTO messages (conversation_id,sender_id,body) VALUES ($1,$2,$3)`, chatID, userID, encrypted)
		if err != nil {
			jsonErr(w, http.StatusInternalServerError, "internal", "could not send message")
			return
		}
		writeJSON(w, http.StatusCreated, map[string]string{"status": "ok"})
		return
	}

	rows, err := s.pool.Query(r.Context(), `
		SELECT m.id, m.body, m.created_at, u.id, ltrim(u.username, '@'), COALESCE(u.avatar_url, '/assets/noavatar.png'),
		       COALESCE(a.is_admin,false), COALESCE(a.is_moder,false), COALESCE(a.verifica,false),
		       COALESCE(a.maxed_verifica,false), COALESCE(a.kittee_account,false)
		FROM messages m
		JOIN users u ON u.id=m.sender_id
		LEFT JOIN advcusers a ON a.user_id=u.id
		WHERE m.conversation_id=$1 ORDER BY m.created_at DESC LIMIT 50`, chatID)
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not load messages")
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, senderID int64
		var body string
		var created time.Time
		var login string
		var avatar *string
		var admin, moder, verifica, maxed, account bool
		if rows.Scan(&id, &body, &created, &senderID, &login, &avatar,
			&admin, &moder, &verifica, &maxed, &account) == nil {
			items = append(items, map[string]any{
				"id": id, "body": s.decryptChatBody(body), "created_at": created,
				"sender": map[string]any{
					"id": senderID, "login": login, "avatar_url": avatar,
					"badges": badgePaths(admin, moder, verifica, maxed, account),
				},
			})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"messages": items})
}

func (s *server) handleFriends(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(userIDKey).(int64)
	if r.Method == http.MethodPost {
		var req struct {
			UserID userRef `json:"user_id"`
			Accept bool    `json:"accept"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			jsonErr(w, http.StatusBadRequest, "bad_request", "invalid JSON")
			return
		}
		targetID, ok := s.resolveUserRef(r, string(req.UserID))
		if !ok || targetID == userID {
			jsonErr(w, http.StatusBadRequest, "bad_request", "invalid user")
			return
		}
		if req.Accept {
			_, err := s.pool.Exec(r.Context(), `UPDATE friendships SET status='accepted' WHERE user_id=$1 AND friend_id=$2`, targetID, userID)
			if err != nil {
				jsonErr(w, http.StatusInternalServerError, "internal", "could not accept request")
				return
			}
		} else {
			if s.areFriends(r.Context(), userID, targetID) {
				writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
				return
			}
			privacy, err := s.getPrivacy(r.Context(), targetID)
			if err != nil {
				jsonErr(w, http.StatusInternalServerError, "internal", "could not check privacy")
				return
			}
			switch privacy.WhoCanFriend {
			case "nobody":
				jsonErr(w, http.StatusForbidden, "friend_requests_disabled", "пользователь запретил заявки в друзья")
				return
			case "friends_of_friends":
				if !s.areFriendsOfFriends(r.Context(), userID, targetID) {
					jsonErr(w, http.StatusForbidden, "friends_of_friends_only", "заявку можно отправить только через друзей друзей")
					return
				}
			}
			_, err = s.pool.Exec(r.Context(), `
				INSERT INTO friendships (user_id,friend_id) VALUES ($1,$2)
				ON CONFLICT (user_id,friend_id) DO UPDATE SET status='pending'`, userID, targetID)
			if err != nil {
				jsonErr(w, http.StatusInternalServerError, "internal", "could not send request")
				return
			}
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
		return
	}

	rows, err := s.pool.Query(r.Context(), `
		SELECT u.id, ltrim(u.username, '@'), COALESCE(u.avatar_url, '/assets/noavatar.png'), f.status,
		       CASE WHEN f.user_id=$1 THEN 'outgoing' ELSE 'incoming' END AS direction,
		       COALESCE(a.is_admin,false), COALESCE(a.is_moder,false), COALESCE(a.verifica,false),
		       COALESCE(a.maxed_verifica,false), COALESCE(a.kittee_account,false)
		FROM friendships f
		JOIN users u ON u.id = CASE WHEN f.user_id=$1 THEN f.friend_id ELSE f.user_id END
		LEFT JOIN advcusers a ON a.user_id = u.id
		WHERE f.user_id=$1 OR f.friend_id=$1 ORDER BY f.created_at DESC`, userID)
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not load friends")
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id int64
		var login, status, direction string
		var avatar *string
		var admin, moder, verifica, maxed, account bool
		if rows.Scan(&id, &login, &avatar, &status, &direction,
			&admin, &moder, &verifica, &maxed, &account) == nil {
			items = append(items, map[string]any{
				"id": id, "login": login, "avatar_url": avatar, "status": status, "direction": direction,
				"badges": badgePaths(admin, moder, verifica, maxed, account),
			})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"friends": items})
}
