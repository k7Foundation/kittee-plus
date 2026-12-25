package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// requireAdmin пропускает только администратора Kittee Plus (advcusers.is_admin).
func (s *server) requireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return s.withAuth(func(w http.ResponseWriter, r *http.Request) {
		userID := r.Context().Value(userIDKey).(int64)
		allowed, err := s.isAdmin(r.Context(), userID)
		if err != nil {
			log.Printf("admin check: %v", err)
			jsonErr(w, http.StatusInternalServerError, "internal", "could not check admin rights")
			return
		}
		if !allowed {
			jsonErr(w, http.StatusForbidden, "forbidden_admin", "admin rights required")
			return
		}
		next(w, r)
	})
}

func (s *server) isAdmin(ctx context.Context, userID int64) (bool, error) {
	var ok bool
	err := s.pool.QueryRow(ctx, `SELECT COALESCE(is_admin, false) FROM advcusers WHERE user_id = $1`, userID).Scan(&ok)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return ok, err
}

func pagination(r *http.Request) (limit, offset int) {
	limit, _ = strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ = strconv.Atoi(r.URL.Query().Get("offset"))
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	return limit, offset
}

type adminOverviewStats struct {
	Users        int64 `json:"users"`
	ActiveUsers  int64 `json:"active_users"`
	Bots         int64 `json:"bots"`
	Admins       int64 `json:"admins"`
	BannedUsers  int64 `json:"banned_users"`
	Posts        int64 `json:"posts"`
	Comments     int64 `json:"comments"`
	OpenReports  int64 `json:"open_reports"`
	Reports      int64 `json:"reports"`
	ActiveTokens int64 `json:"active_tokens"`
}

func (s *server) handleAdminOverview(w http.ResponseWriter, r *http.Request) {
	var st adminOverviewStats
	err := s.pool.QueryRow(r.Context(), `
		SELECT
			(SELECT count(*) FROM users WHERE id <> 0 AND COALESCE(is_bot, false) = false),
			(SELECT count(*) FROM users WHERE id <> 0 AND is_active AND COALESCE(is_bot, false) = false),
			(SELECT count(*) FROM users WHERE id <> 0 AND COALESCE(is_bot, false) = true),
			(SELECT count(*) FROM users u JOIN advcusers a ON a.user_id = u.id WHERE u.id <> 0 AND a.is_admin),
			(SELECT count(*) FROM users u JOIN advcusers a ON a.user_id = u.id WHERE u.id <> 0 AND a.is_banned),
			(SELECT count(*) FROM posts),
			(SELECT count(*) FROM comments),
			(SELECT count(*) FROM reports WHERE status = 'open'),
			(SELECT count(*) FROM reports),
			(SELECT count(*) FROM mcp_tokens WHERE revoked_at IS NULL)`).
		Scan(&st.Users, &st.ActiveUsers, &st.Bots, &st.Admins, &st.BannedUsers,
			&st.Posts, &st.Comments, &st.OpenReports, &st.Reports, &st.ActiveTokens)
	if err != nil {
		log.Printf("admin overview: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not load admin overview")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"stats":   st,
		"updated": time.Now().UTC(),
	})
}

type adminUser struct {
	ID            int64      `json:"id"`
	Login         string     `json:"login"`
	DisplayName   *string    `json:"display_name"`
	Name          *string    `json:"name"`
	Email         string     `json:"email"`
	EmailVerified bool       `json:"email_verified"`
	AvatarURL     string     `json:"avatar_url"`
	CreatedAt     time.Time  `json:"created_at"`
	LastLoginAt   *time.Time `json:"last_login_at"`
	LastSeen      *time.Time `json:"last_seen"`
	IsBot         bool       `json:"is_bot"`
	BotKind       *string    `json:"bot_kind"`
	IsAdmin       bool       `json:"is_admin"`
	IsModer       bool       `json:"is_moder"`
	IsBanned      bool       `json:"is_banned"`
	BannedReason  *string    `json:"banned_reason"`
	Verifica      bool       `json:"verifica"`
	MaxVerified   bool       `json:"maxed_verifica"`
	KitteeAccount bool       `json:"kittee_account"`
	IsMuted       bool       `json:"is_muted"`
	MutedUntil    *time.Time `json:"muted_until"`
	MutedReason   *string    `json:"muted_reason"`
	Posts         int64      `json:"posts"`
	Followers     int64      `json:"followers"`
	Following     int64      `json:"following"`
}

func (s *server) handleAdminUsers(w http.ResponseWriter, r *http.Request) {
	limit, offset := pagination(r)
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	filter := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("filter")))

	where := []string{"u.id <> 0"}
	args := []any{}
	addArg := func(v any) string {
		args = append(args, v)
		return "$" + strconv.Itoa(len(args))
	}
	if q != "" {
		p := addArg(q)
		where = append(where, `(strpos(lower(COALESCE(u.username, '')), lower(`+p+`)) > 0
			OR strpos(lower(COALESCE(u.displayusername, '')), lower(`+p+`)) > 0
			OR strpos(lower(COALESCE(u.name, '')), lower(`+p+`)) > 0
			OR strpos(lower(COALESCE(u.email, '')), lower(`+p+`)) > 0)`)
	}
	switch filter {
	case "admins":
		where = append(where, "COALESCE(a.is_admin, false)")
	case "moderators":
		where = append(where, "COALESCE(a.is_moder, false)")
	case "banned":
		where = append(where, "COALESCE(a.is_banned, false)")
	case "muted":
		where = append(where, "COALESCE(a.muted, false)")
	case "bots":
		where = append(where, "COALESCE(u.is_bot, false)")
	}
	whereSQL := " WHERE " + strings.Join(where, " AND ")

	var total int64
	if err := s.pool.QueryRow(r.Context(), `
		SELECT count(*) FROM users u LEFT JOIN advcusers a ON a.user_id = u.id`+whereSQL, args...).
		Scan(&total); err != nil {
		log.Printf("admin users count: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not load users")
		return
	}

	limitPos := addArg(limit)
	offsetPos := addArg(offset)
	rows, err := s.pool.Query(r.Context(), `
		SELECT u.id, ltrim(u.username, '@'), u.displayusername, u.name,
		       COALESCE(u.email, ''), COALESCE(u.email_verified, false),
		       COALESCE(u.avatar_url, '/assets/noavatar.png'),
		       COALESCE(u.created_at, now()), u.last_login_at, u.last_seen,
		       COALESCE(u.is_bot, false), u.bot_kind,
		       COALESCE(a.is_admin, false), COALESCE(a.is_moder, false),
		       COALESCE(a.is_banned, false), a.banned_reason,
		       COALESCE(a.verifica, false), COALESCE(a.maxed_verifica, false),
		       COALESCE(a.kittee_account, false), COALESCE(a.muted, false), a.muted_until, a.muted_reason,
		       (SELECT count(*) FROM posts p WHERE p.user_id = u.id),
		       (SELECT count(*) FROM followers f WHERE f.followed_id = u.id),
		       (SELECT count(*) FROM followers f WHERE f.follower_id = u.id)
		FROM users u LEFT JOIN advcusers a ON a.user_id = u.id`+whereSQL+`
		ORDER BY u.id DESC
		LIMIT `+limitPos+` OFFSET `+offsetPos, args...)
	if err != nil {
		log.Printf("admin users query: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not load users")
		return
	}
	defer rows.Close()

	items := []adminUser{}
	for rows.Next() {
		var u adminUser
		if err := rows.Scan(&u.ID, &u.Login, &u.DisplayName, &u.Name,
			&u.Email, &u.EmailVerified, &u.AvatarURL, &u.CreatedAt, &u.LastLoginAt, &u.LastSeen,
			&u.IsBot, &u.BotKind, &u.IsAdmin, &u.IsModer, &u.IsBanned, &u.BannedReason,
			&u.Verifica, &u.MaxVerified, &u.KitteeAccount, &u.IsMuted, &u.MutedUntil, &u.MutedReason,
			&u.Posts, &u.Followers, &u.Following); err != nil {
			log.Printf("admin users scan: %v", err)
			continue
		}
		items = append(items, u)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"users": items, "total": total, "limit": limit, "offset": offset,
	})
}

func (s *server) handleAdminUserUpdate(w http.ResponseWriter, r *http.Request) {
	adminID := r.Context().Value(userIDKey).(int64)
	targetID, ok := pathID(r, "id")
	if !ok {
		jsonErr(w, http.StatusBadRequest, "bad_request", "invalid user id")
		return
	}

	var req struct {
		IsAdmin       *bool      `json:"is_admin"`
		IsModer       *bool      `json:"is_moder"`
		IsBanned      *bool      `json:"is_banned"`
		BannedReason  *string    `json:"banned_reason"`
		Verifica      *bool      `json:"verifica"`
		MaxVerified   *bool      `json:"maxed_verifica"`
		KitteeAccount *bool      `json:"kittee_account"`
		IsMuted       *bool      `json:"is_muted"`
		MutedUntil    *time.Time `json:"muted_until"`
		MutedReason   *string    `json:"muted_reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonErr(w, http.StatusBadRequest, "bad_request", "invalid JSON body")
		return
	}

	ctx := r.Context()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not update user")
		return
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx, `
		INSERT INTO advcusers (user_id)
		SELECT id FROM users WHERE id = $1
		ON CONFLICT (user_id) DO NOTHING`, targetID); err != nil {
		log.Printf("admin user ensure advcusers: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not update user")
		return
	}

	var isAdmin, isModer, isBanned, verifica, maxVerified, kitteeAccount, isMuted bool
	var bannedReason, mutedReason *string
	var mutedUntil *time.Time
	err = tx.QueryRow(ctx, `
		SELECT a.is_admin, a.is_moder, a.is_banned, a.banned_reason,
		       a.verifica, a.maxed_verifica, a.kittee_account, a.muted, a.muted_until, a.muted_reason
		FROM advcusers a JOIN users u ON u.id = a.user_id
		WHERE a.user_id = $1
		FOR UPDATE OF a`, targetID).
		Scan(&isAdmin, &isModer, &isBanned, &bannedReason, &verifica, &maxVerified, &kitteeAccount,
			&isMuted, &mutedUntil, &mutedReason)
	if errors.Is(err, pgx.ErrNoRows) {
		jsonErr(w, http.StatusNotFound, "not_found", "user not found")
		return
	}
	if err != nil {
		log.Printf("admin user select: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not load user")
		return
	}

	if req.IsAdmin != nil {
		if targetID == adminID && !*req.IsAdmin {
			jsonErr(w, http.StatusBadRequest, "cannot_remove_own_admin", "cannot remove your own admin rights")
			return
		}
		isAdmin = *req.IsAdmin
	}
	if req.IsModer != nil {
		isModer = *req.IsModer
	}
	if req.Verifica != nil {
		verifica = *req.Verifica
	}
	if req.MaxVerified != nil {
		maxVerified = *req.MaxVerified
	}
	if req.KitteeAccount != nil {
		kitteeAccount = *req.KitteeAccount
	}
	if req.IsMuted != nil {
		if targetID == adminID && *req.IsMuted {
			jsonErr(w, http.StatusBadRequest, "cannot_mute_self", "cannot mute yourself")
			return
		}
		isMuted = *req.IsMuted
		if isMuted {
			if req.MutedUntil != nil {
				if req.MutedUntil.Before(time.Now()) {
					jsonErr(w, http.StatusBadRequest, "invalid_muted_until", "muted_until must be in the future")
					return
				}
				mutedUntil = req.MutedUntil
			} else {
				mutedUntil = nil
			}
			if req.MutedReason != nil {
				r := strings.TrimSpace(*req.MutedReason)
				if len([]rune(r)) > 500 {
					jsonErr(w, http.StatusBadRequest, "invalid_muted_reason", "muted_reason must be up to 500 characters")
					return
				}
				if r == "" {
					mutedReason = nil
				} else {
					mutedReason = &r
				}
			}
		} else {
			mutedUntil = nil
			mutedReason = nil
		}
	}
	reason := ""
	if bannedReason != nil {
		reason = strings.TrimSpace(*bannedReason)
	}
	if req.BannedReason != nil {
		reason = strings.TrimSpace(*req.BannedReason)
	}
	if len([]rune(reason)) > 500 {
		jsonErr(w, http.StatusBadRequest, "invalid_banned_reason", "banned_reason must be up to 500 characters")
		return
	}
	if req.IsBanned != nil {
		if targetID == adminID && *req.IsBanned {
			jsonErr(w, http.StatusBadRequest, "cannot_ban_self", "cannot ban yourself")
			return
		}
		isBanned = *req.IsBanned
	}
	if !isBanned {
		reason = ""
	}

	if _, err := tx.Exec(ctx, `
		UPDATE advcusers SET
			is_admin = $2, is_moder = $3, is_banned = $4,
			banned_reason = NULLIF($5, ''),
			banned_from = CASE WHEN $4 THEN COALESCE(banned_from, now()) ELSE NULL END,
			banned_to = NULL,
			muted = $9, muted_until = $10, muted_reason = $11,
			verifica = $6, maxed_verifica = $7, kittee_account = $8
		WHERE user_id = $1`,
		targetID, isAdmin, isModer, isBanned, reason, verifica, maxVerified, kitteeAccount, isMuted, mutedUntil, mutedReason); err != nil {
		log.Printf("admin user update advcusers: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not update user")
		return
	}
	if _, err := tx.Exec(ctx, `
		UPDATE users SET is_admin = $2, banned = $3, banned_reason = NULLIF($4, ''), updated_at = now()
		WHERE id = $1`, targetID, isAdmin, isBanned, reason); err != nil {
		log.Printf("admin user update users: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not update user")
		return
	}
	if isBanned {
		// Сессии баним сразу; после разблокировки старые сессии не оживают.
		if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1`, targetID); err != nil {
			log.Printf("admin user delete sessions: %v", err)
			jsonErr(w, http.StatusInternalServerError, "internal", "could not update user")
			return
		}
	}
	if err := tx.Commit(ctx); err != nil {
		log.Printf("admin user commit: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not update user")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok", "id": targetID,
		"is_admin": isAdmin, "is_moder": isModer, "is_banned": isBanned,
		"banned_reason": reason, "verifica": verifica,
		"maxed_verifica": maxVerified, "kittee_account": kitteeAccount,
		"is_muted": isMuted, "muted_until": mutedUntil, "muted_reason": mutedReason,
	})
}

type adminPost struct {
	ID              int64               `json:"id"`
	UserID          int64               `json:"user_id"`
	AuthorLogin     string              `json:"author_login"`
	AuthorName      *string             `json:"author_name"`
	AvatarURL       string              `json:"author_avatar_url"`
	Body            string              `json:"body"`
	BodyHTML        string              `json:"body_html"`
	ClientCommand   map[string]string   `json:"client_command,omitempty"`
	ClientCommands  []ClientCommandInfo `json:"client_commands,omitempty"`
	MarkdownEnabled bool                `json:"markdown_enabled"`
	CreatedAt       time.Time           `json:"created_at"`
	AIGenerated     bool                `json:"ai_generated"`
	Likes           int64               `json:"likes"`
	Comments        int64               `json:"comments"`
	Images          int64               `json:"images"`
	Hidden          bool                `json:"hidden"`
	HiddenReason    *string             `json:"hidden_reason"`
	HiddenAt        *time.Time          `json:"hidden_at"`
}

// handleAdminCreatePost публикует пост от имени администратора из веб-панели.
// Обычное создание постов из браузера по-прежнему запрещено (posts_mobile_only).
func (s *server) handleAdminCreatePost(w http.ResponseWriter, r *http.Request) {
	adminID := r.Context().Value(userIDKey).(int64)
	var req struct {
		Body        string  `json:"body"`
		ImageIDs    []int64 `json:"image_ids"`
		AIGenerated bool    `json:"ai_generated"`
		Markdown    *bool   `json:"markdown"`
	}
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
	seen := make(map[int64]bool, len(req.ImageIDs))
	for _, id := range req.ImageIDs {
		if id <= 0 || seen[id] {
			jsonErr(w, http.StatusBadRequest, "invalid_image", "invalid or duplicate image id")
			return
		}
		seen[id] = true
	}
	clientCommand, handled := clientUpdateForPost(body)
	clientCommands := clientCommandsForPost(body)
	markdownEnabled := true
	if req.Markdown != nil {
		markdownEnabled = *req.Markdown
	}

	ctx := r.Context()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not create post")
		return
	}
	defer tx.Rollback(ctx)

	var postID int64
	var createdAt time.Time
	if err := tx.QueryRow(ctx, `
		INSERT INTO posts (user_id, body, ai_generated, markdown_enabled) VALUES ($1, $2, $3, $4)
		RETURNING id, created_at`, adminID, body, req.AIGenerated, markdownEnabled).Scan(&postID, &createdAt); err != nil {
		log.Printf("admin create post: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not create post")
		return
	}
	for pos, imageID := range req.ImageIDs {
		tag, err := tx.Exec(ctx, `
			UPDATE post_images SET post_id = $1, position = $2
			WHERE id = $3 AND uploader_id = $4 AND post_id IS NULL`,
			postID, pos, imageID, adminID)
		if err != nil {
			log.Printf("admin create post image: %v", err)
			jsonErr(w, http.StatusInternalServerError, "internal", "could not attach image")
			return
		}
		if tag.RowsAffected() != 1 {
			jsonErr(w, http.StatusBadRequest, "invalid_image", "image not found or already used")
			return
		}
	}
	if err := tx.Commit(ctx); err != nil {
		log.Printf("admin create post commit: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not create post")
		return
	}
	response := map[string]any{
		"id": postID, "user_id": adminID, "body": body, "body_html": renderPostBody(body, markdownEnabled),
		"created_at":   createdAt,
		"ai_generated": req.AIGenerated, "image_ids": req.ImageIDs,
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

// handleAdminPostPreview рендерит Markdown для предпросмотра в админ-панели.
// Текст не сохраняется и не публикуется.
func (s *server) handleAdminPostPreview(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Body     string `json:"body"`
		Markdown *bool  `json:"markdown"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonErr(w, http.StatusBadRequest, "bad_request", "invalid JSON body")
		return
	}
	body := strings.TrimSpace(req.Body)
	if body == "" || len(body) > 10_000 {
		jsonErr(w, http.StatusBadRequest, "invalid_body", "body must be 1-10000 characters")
		return
	}
	clientCommand, handled := clientUpdateForPost(body)
	clientCommands := clientCommandsForPost(body)
	markdownEnabled := true
	if req.Markdown != nil {
		markdownEnabled = *req.Markdown
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"html":             renderPostBody(body, markdownEnabled),
		"body":             body,
		"client_command":   clientCommand,
		"client_commands":  clientCommands,
		"client_handled":   handled,
		"markdown_enabled": markdownEnabled,
	})
}

func (s *server) handleAdminPosts(w http.ResponseWriter, r *http.Request) {
	limit, offset := pagination(r)
	q := strings.TrimSpace(r.URL.Query().Get("q"))

	where := []string{"TRUE"}
	args := []any{}
	if q != "" {
		args = append(args, q)
		where = append(where, `(strpos(lower(p.body), lower($1)) > 0
			OR strpos(lower(COALESCE(u.username, '')), lower($1)) > 0
			OR strpos(lower(COALESCE(u.displayusername, '')), lower($1)) > 0)`)
	}
	whereSQL := " WHERE " + strings.Join(where, " AND ")

	var total int64
	if err := s.pool.QueryRow(r.Context(), `
		SELECT count(*) FROM posts p LEFT JOIN users u ON u.id = p.user_id`+whereSQL, args...).
		Scan(&total); err != nil {
		log.Printf("admin posts count: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not load posts")
		return
	}

	args = append(args, limit, offset)
	limitPos := "$" + strconv.Itoa(len(args)-1)
	offsetPos := "$" + strconv.Itoa(len(args))
	rows, err := s.pool.Query(r.Context(), `
		SELECT p.id, p.user_id, COALESCE(ltrim(u.username, '@'), ''),
		       u.displayusername, COALESCE(u.avatar_url, '/assets/noavatar.png'),
		       p.body, p.created_at, p.ai_generated, p.markdown_enabled,
		       (SELECT count(*) FROM post_likes l WHERE l.post_id = p.id),
		       (SELECT count(*) FROM comments c WHERE c.post_id = p.id),
		       (SELECT count(*) FROM post_images i WHERE i.post_id = p.id),
		       p.hidden, p.hidden_reason, p.hidden_at
		FROM posts p LEFT JOIN users u ON u.id = p.user_id`+whereSQL+`
		ORDER BY p.created_at DESC, p.id DESC
		LIMIT `+limitPos+` OFFSET `+offsetPos, args...)
	if err != nil {
		log.Printf("admin posts query: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not load posts")
		return
	}
	defer rows.Close()

	items := []adminPost{}
	for rows.Next() {
		var p adminPost
		if err := rows.Scan(&p.ID, &p.UserID, &p.AuthorLogin, &p.AuthorName, &p.AvatarURL,
			&p.Body, &p.CreatedAt, &p.AIGenerated, &p.MarkdownEnabled, &p.Likes, &p.Comments, &p.Images,
			&p.Hidden, &p.HiddenReason, &p.HiddenAt); err != nil {
			log.Printf("admin posts scan: %v", err)
			continue
		}
		p.ClientCommands = clientCommandsForPost(p.Body)
		p.ClientCommand, _ = clientUpdateForPost(p.Body)
		p.BodyHTML = renderPostBody(p.Body, p.MarkdownEnabled)
		items = append(items, p)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"posts": items, "total": total, "limit": limit, "offset": offset,
	})
}

func (s *server) handleAdminPostDelete(w http.ResponseWriter, r *http.Request) {
	adminID := r.Context().Value(userIDKey).(int64)
	postID, ok := pathID(r, "id")
	if !ok {
		jsonErr(w, http.StatusBadRequest, "bad_request", "invalid post id")
		return
	}
	ctx := r.Context()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not delete post")
		return
	}
	defer tx.Rollback(ctx)

	mediaPaths := []string{}
	if rows, err := tx.Query(ctx, `SELECT path, COALESCE(thumb_path, '') FROM post_images WHERE post_id = $1`, postID); err == nil {
		for rows.Next() {
			var path, thumb string
			if rows.Scan(&path, &thumb) == nil {
				if path != "" {
					mediaPaths = append(mediaPaths, path)
				}
				if thumb != "" {
					mediaPaths = append(mediaPaths, thumb)
				}
			}
		}
		rows.Close()
	}

	tag, err := tx.Exec(ctx, `DELETE FROM posts WHERE id = $1`, postID)
	if err != nil {
		log.Printf("admin post delete: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not delete post")
		return
	}
	if tag.RowsAffected() == 0 {
		jsonErr(w, http.StatusNotFound, "not_found", "post not found")
		return
	}
	var actioned int64
	if repTag, repErr := tx.Exec(ctx, `
		UPDATE reports SET status = 'actioned', reviewed_at = now(), reviewed_by = $2
		WHERE target_type = 'post' AND target_id = $1 AND status <> 'actioned'`, postID, adminID); repErr == nil {
		actioned = repTag.RowsAffected()
	}
	if err := tx.Commit(ctx); err != nil {
		log.Printf("admin post delete commit: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not delete post")
		return
	}
	removed := removeUploadFiles(mediaPaths)
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "id": postID, "reports_actioned": actioned, "media_deleted": removed})
}

func (s *server) handleAdminCommentDelete(w http.ResponseWriter, r *http.Request) {
	adminID := r.Context().Value(userIDKey).(int64)
	commentID, ok := pathID(r, "id")
	if !ok {
		jsonErr(w, http.StatusBadRequest, "bad_request", "invalid comment id")
		return
	}
	ctx := r.Context()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not delete comment")
		return
	}
	defer tx.Rollback(ctx)

	tag, err := tx.Exec(ctx, `DELETE FROM comments WHERE id = $1`, commentID)
	if err != nil {
		log.Printf("admin comment delete: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not delete comment")
		return
	}
	if tag.RowsAffected() == 0 {
		jsonErr(w, http.StatusNotFound, "not_found", "comment not found")
		return
	}
	var actioned int64
	if repTag, repErr := tx.Exec(ctx, `
		UPDATE reports SET status = 'actioned', reviewed_at = now(), reviewed_by = $2
		WHERE target_type = 'comment' AND target_id = $1 AND status <> 'actioned'`, commentID, adminID); repErr == nil {
		actioned = repTag.RowsAffected()
	}
	if err := tx.Commit(ctx); err != nil {
		log.Printf("admin comment delete commit: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not delete comment")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "id": commentID, "reports_actioned": actioned})
}

type adminReport struct {
	ID              int64      `json:"id"`
	ReporterID      int64      `json:"reporter_id"`
	ReporterLogin   string     `json:"reporter_login"`
	TargetType      string     `json:"target_type"`
	TargetID        int64      `json:"target_id"`
	TargetExcerpt   *string    `json:"target_excerpt"`
	Reason          string     `json:"reason"`
	Details         *string    `json:"details"`
	Status          string     `json:"status"`
	CreatedAt       time.Time  `json:"created_at"`
	ReviewedAt      *time.Time `json:"reviewed_at"`
	ReviewedBy      *int64     `json:"reviewed_by"`
	ReviewedByLogin string     `json:"reviewed_by_login"`
}

func (s *server) handleAdminReports(w http.ResponseWriter, r *http.Request) {
	limit, offset := pagination(r)
	status := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("status")))
	where := " WHERE TRUE"
	args := []any{}
	if status != "" && status != "all" {
		switch status {
		case "open", "reviewed", "dismissed", "actioned":
			args = append(args, status)
			where = " WHERE r.status = $1"
		default:
			jsonErr(w, http.StatusBadRequest, "invalid_status", "status must be open, reviewed, dismissed, actioned or all")
			return
		}
	}

	var total int64
	if err := s.pool.QueryRow(r.Context(), `SELECT count(*) FROM reports r`+where, args...).Scan(&total); err != nil {
		log.Printf("admin reports count: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not load reports")
		return
	}

	args = append(args, limit, offset)
	limitPos := "$" + strconv.Itoa(len(args)-1)
	offsetPos := "$" + strconv.Itoa(len(args))
	rows, err := s.pool.Query(r.Context(), `
		SELECT r.id, r.reporter_id, COALESCE(ltrim(rep.username, '@'), ''),
		       r.target_type, r.target_id,
		       CASE r.target_type
		           WHEN 'post' THEN (SELECT left(p.body, 500) FROM posts p WHERE p.id = r.target_id)
		           WHEN 'comment' THEN (SELECT left(c.body, 500) FROM comments c WHERE c.id = r.target_id)
		           WHEN 'user' THEN (SELECT ltrim(u.username, '@') FROM users u WHERE u.id = r.target_id)
		           WHEN 'message' THEN ('сообщение #' || r.target_id)
		           ELSE NULL
		       END AS target_excerpt,
		       r.reason, r.details, r.status, r.created_at, r.reviewed_at, r.reviewed_by,
		       COALESCE(ltrim(rev.username, '@'), '')
		FROM reports r
		LEFT JOIN users rep ON rep.id = r.reporter_id
		LEFT JOIN users rev ON rev.id = r.reviewed_by`+where+`
		ORDER BY r.created_at DESC, r.id DESC
		LIMIT `+limitPos+` OFFSET `+offsetPos, args...)
	if err != nil {
		log.Printf("admin reports query: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not load reports")
		return
	}
	defer rows.Close()

	items := []adminReport{}
	for rows.Next() {
		var rep adminReport
		if err := rows.Scan(&rep.ID, &rep.ReporterID, &rep.ReporterLogin, &rep.TargetType, &rep.TargetID,
			&rep.TargetExcerpt, &rep.Reason, &rep.Details, &rep.Status, &rep.CreatedAt,
			&rep.ReviewedAt, &rep.ReviewedBy, &rep.ReviewedByLogin); err != nil {
			log.Printf("admin reports scan: %v", err)
			continue
		}
		items = append(items, rep)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"reports": items, "total": total, "limit": limit, "offset": offset,
	})
}

func (s *server) handleAdminReportUpdate(w http.ResponseWriter, r *http.Request) {
	adminID := r.Context().Value(userIDKey).(int64)
	reportID, ok := pathID(r, "id")
	if !ok {
		jsonErr(w, http.StatusBadRequest, "bad_request", "invalid report id")
		return
	}
	var req struct {
		Status string `json:"status"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonErr(w, http.StatusBadRequest, "bad_request", "invalid JSON body")
		return
	}
	status := strings.ToLower(strings.TrimSpace(req.Status))
	switch status {
	case "open", "reviewed", "dismissed", "actioned":
	default:
		jsonErr(w, http.StatusBadRequest, "invalid_status", "status must be open, reviewed, dismissed or actioned")
		return
	}

	var reviewedAt *time.Time
	var reviewedBy *int64
	var err error
	if status == "open" {
		err = s.pool.QueryRow(r.Context(), `
			UPDATE reports SET status = 'open', reviewed_at = NULL, reviewed_by = NULL
			WHERE id = $1 RETURNING reviewed_at, reviewed_by`, reportID).Scan(&reviewedAt, &reviewedBy)
	} else {
		err = s.pool.QueryRow(r.Context(), `
			UPDATE reports SET status = $2, reviewed_at = now(), reviewed_by = $3
			WHERE id = $1 RETURNING reviewed_at, reviewed_by`, reportID, status, adminID).Scan(&reviewedAt, &reviewedBy)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		jsonErr(w, http.StatusNotFound, "not_found", "report not found")
		return
	}
	if err != nil {
		log.Printf("admin report update: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not update report")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok", "id": reportID, "report_status": status,
		"reviewed_at": reviewedAt, "reviewed_by": reviewedBy,
	})
}
