package main

import (
	"errors"
	"log"
	"math"
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

type feedAuthor struct {
	ID          int64    `json:"id"`
	Login       string   `json:"login"`
	DisplayName *string  `json:"display_username"`
	AvatarURL   *string  `json:"avatar_url"`
	Badges      []string `json:"badges"`
}

type feedImage struct {
	ID        int64  `json:"id"`
	Path      string `json:"path"`
	ThumbPath string `json:"thumb_path"`
	Position  int    `json:"position"`
}

type feedPost struct {
	ID          int64       `json:"id"`
	Body        string      `json:"body"`
	CreatedAt   time.Time   `json:"created_at"`
	AIGenerated bool        `json:"ai_generated"`
	Author      feedAuthor  `json:"author"`
	Likes       int64       `json:"likes"`
	Comments    int64       `json:"comments"`
	Liked       bool        `json:"liked"`
	GroupID     *int64      `json:"group_id"`
	GroupName   *string     `json:"group_name"`
	Images      []feedImage `json:"images"`
	Score       float64     `json:"score,omitempty"`
	Reasons     []string    `json:"reasons,omitempty"`

	score float64
}

func badgePaths(admin, moder, verifica, maxed, account bool) []string {
	paths := []string{}
	if admin {
		paths = append(paths, "/assets/badge/Admin.png")
	}
	if moder {
		paths = append(paths, "/assets/badge/Moderator.png")
	}
	if verifica {
		paths = append(paths, "/assets/badge/Verified.png")
	}
	if maxed {
		paths = append(paths, "/assets/badge/MaxVerified.png")
	}
	if account {
		paths = append(paths, "/assets/badge/KitteeAccount.png")
	}
	return paths
}

func (s *server) handleFeed(w http.ResponseWriter, r *http.Request) {
	userID, _ := r.Context().Value(userIDKey).(int64)
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}

	interests := make(map[string]float64)
	viewed := make(map[int64]bool)
	var rows pgx.Rows
	var err error

	if userID != 0 {
		rows, err = s.pool.Query(r.Context(), `SELECT keyword, weight FROM user_interests WHERE user_id = $1`, userID)
		if err == nil {
			for rows.Next() {
				var keyword string
				var weight float64
				if rows.Scan(&keyword, &weight) == nil {
					interests[keyword] = weight
				}
			}
			rows.Close()
		}

		rows, err = s.pool.Query(r.Context(), `SELECT post_id FROM post_views WHERE user_id = $1`, userID)
		if err == nil {
			for rows.Next() {
				var id int64
				if rows.Scan(&id) == nil {
					viewed[id] = true
				}
			}
			rows.Close()
		}
	}

	rows, err = s.pool.Query(r.Context(), `
		SELECT p.id, p.body, p.created_at, p.ai_generated,
		       u.id, ltrim(u.username, '@'), u.displayusername, COALESCE(u.avatar_url, '/assets/noavatar.png'),
		       COALESCE(a.is_admin, false), COALESCE(a.is_moder, false),
		       COALESCE(a.verifica, false), COALESCE(a.maxed_verifica, false),
		       COALESCE(a.kittee_account, false),
		       (SELECT count(*) FROM post_likes l WHERE l.post_id = p.id),
		       (SELECT count(*) FROM comments c WHERE c.post_id = p.id),
		       EXISTS (SELECT 1 FROM post_likes l WHERE l.post_id = p.id AND l.user_id = $1),
		       p.group_id, g.name
		FROM posts p
		JOIN users u ON u.id = p.user_id
		LEFT JOIN advcusers a ON a.user_id = u.id
		LEFT JOIN conversations g ON g.id = p.group_id
		WHERE u.is_active AND COALESCE(a.is_banned, false) = false AND p.hidden = false
		ORDER BY p.created_at DESC
		LIMIT 200`, userID)
	if err != nil {
		log.Printf("feed query: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not load feed")
		return
	}
	defer rows.Close()

	posts := []feedPost{}
	visibleAuthors := make(map[int64]bool)
	for rows.Next() {
		var post feedPost
		var admin, moder, verifica, maxed, account bool
		if err := rows.Scan(
			&post.ID, &post.Body, &post.CreatedAt, &post.AIGenerated,
			&post.Author.ID, &post.Author.Login, &post.Author.DisplayName, &post.Author.AvatarURL,
			&admin, &moder, &verifica, &maxed, &account,
			&post.Likes, &post.Comments, &post.Liked, &post.GroupID, &post.GroupName,
		); err != nil {
			log.Printf("feed scan: %v", err)
			continue
		}
		allowed, seen := visibleAuthors[post.Author.ID]
		if !seen {
			allowed, err = s.canViewPosts(r.Context(), userID, post.Author.ID)
			if err != nil {
				log.Printf("feed privacy: %v", err)
				allowed = false
			}
			visibleAuthors[post.Author.ID] = allowed
		}
		if !allowed {
			continue
		}
		post.Author.Badges = badgePaths(admin, moder, verifica, maxed, account)
		post.Images = []feedImage{}

		// Порядок ленты — свежесть и интересы; лайки намеренно не дают бонуса,
		// иначе старый пост с лайком мог вставать выше более нового.
		hours := time.Since(post.CreatedAt).Hours()
		score := math.Max(0, 48-hours) / 48 * 6
		for _, keyword := range keywords(post.Body) {
			score += interests[keyword]
		}
		if maxed {
			score += 1
		}
		if admin {
			score += 0.5
		}
		if viewed[post.ID] {
			score -= 4
		}
		post.score = score
		posts = append(posts, post)
	}

	sort.SliceStable(posts, func(i, j int) bool {
		return posts[i].score > posts[j].score
	})
	if offset > len(posts) {
		offset = len(posts)
	}
	end := offset + limit
	if end > len(posts) {
		end = len(posts)
	}
	page := posts[offset:end]

	ids := make([]int64, 0, len(page))
	for _, post := range page {
		ids = append(ids, post.ID)
	}
	imagesByPost := make(map[int64][]feedImage)
	if len(ids) > 0 {
		imageRows, err := s.pool.Query(r.Context(), `
			SELECT id, post_id, path, COALESCE(thumb_path, ''), position
			FROM post_images WHERE post_id = ANY($1) ORDER BY post_id, position`, ids)
		if err == nil {
			for imageRows.Next() {
				var image feedImage
				var postID int64
				if imageRows.Scan(&image.ID, &postID, &image.Path, &image.ThumbPath, &image.Position) == nil {
					imagesByPost[postID] = append(imagesByPost[postID], image)
				}
			}
			imageRows.Close()
		}
		for i := range page {
			if images := imagesByPost[page[i].ID]; images != nil {
				page[i].Images = images
			}
		}
		if userID != 0 {
			_, _ = s.pool.Exec(r.Context(), `
				INSERT INTO post_views (user_id, post_id, viewed_at)
				SELECT $1, unnest($2::bigint[]), now()
				ON CONFLICT (user_id, post_id) DO UPDATE SET viewed_at = excluded.viewed_at`, userID, ids)
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"posts":  page,
		"limit":  limit,
		"offset": offset,
	})
}

// handleDeletePost удаляет публикацию автора. Чужие публикации удалить нельзя —
// для модерации есть DELETE /api/v1/admin/posts/{id}.
func (s *server) handleDeletePost(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(userIDKey).(int64)
	postID, ok := pathID(r, "id")
	if !ok {
		jsonErr(w, http.StatusBadRequest, "bad_request", "invalid post id")
		return
	}
	ctx := r.Context()
	var ownerID int64
	err := s.pool.QueryRow(ctx, `SELECT user_id FROM posts WHERE id = $1`, postID).Scan(&ownerID)
	if errors.Is(err, pgx.ErrNoRows) {
		jsonErr(w, http.StatusNotFound, "not_found", "post not found")
		return
	}
	if err != nil {
		log.Printf("delete post lookup: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not load post")
		return
	}
	if ownerID != userID {
		jsonErr(w, http.StatusForbidden, "forbidden", "only the author can delete this post")
		return
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not delete post")
		return
	}
	defer tx.Rollback(ctx)

	tag, err := tx.Exec(ctx, `DELETE FROM posts WHERE id = $1 AND user_id = $2`, postID, userID)
	if err != nil {
		log.Printf("delete post: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not delete post")
		return
	}
	if tag.RowsAffected() == 0 {
		jsonErr(w, http.StatusNotFound, "not_found", "post not found")
		return
	}
	var actioned int64
	if repTag, repErr := tx.Exec(ctx, `
		UPDATE reports SET status = 'actioned', reviewed_at = now(), reviewed_by = NULL
		WHERE target_type = 'post' AND target_id = $1 AND status <> 'actioned'`, postID); repErr == nil {
		actioned = repTag.RowsAffected()
	}
	if err := tx.Commit(ctx); err != nil {
		log.Printf("delete post commit: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not delete post")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok", "id": postID, "reports_actioned": actioned,
	})
}

func (s *server) handleLike(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(userIDKey).(int64)
	postID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		jsonErr(w, http.StatusBadRequest, "bad_request", "invalid post id")
		return
	}
	var body string
	var ownerID, imageCount int64
	if err := s.pool.QueryRow(r.Context(), `
		SELECT body, user_id, (SELECT count(*) FROM post_images WHERE post_id = posts.id)
		FROM posts WHERE id = $1`, postID).Scan(&body, &ownerID, &imageCount); err != nil {
		if err == pgx.ErrNoRows {
			jsonErr(w, http.StatusNotFound, "not_found", "post not found")
			return
		}
		jsonErr(w, http.StatusInternalServerError, "internal", "could not load post")
		return
	}

	if r.Method == http.MethodDelete {
		result, err := s.pool.Exec(r.Context(), `DELETE FROM post_likes WHERE user_id = $1 AND post_id = $2`, userID, postID)
		if err != nil {
			jsonErr(w, http.StatusInternalServerError, "internal", "could not unlike")
			return
		}
		if result.RowsAffected() > 0 {
			_ = s.adjustInterests(r.Context(), userID, body, -1)
		}
	} else {
		result, err := s.pool.Exec(r.Context(), `
			INSERT INTO post_likes (user_id, post_id) VALUES ($1, $2)
			ON CONFLICT (user_id, post_id) DO NOTHING`, userID, postID)
		if err != nil {
			jsonErr(w, http.StatusInternalServerError, "internal", "could not like")
			return
		}
		if result.RowsAffected() > 0 {
			_ = s.adjustInterests(r.Context(), userID, body, 1)
			var actorLogin string
			_ = s.pool.QueryRow(r.Context(), `SELECT ltrim(username, '@') FROM users WHERE id = $1`, userID).Scan(&actorLogin)
			template := "like_post"
			if imageCount > 0 {
				template = "like_photos"
			}
			s.SendNotification(r.Context(), ownerID, userID, "like", template, &postID, nil,
				map[string]string{"actor": "@" + actorLogin})
		}
	}

	var likes int64
	_ = s.pool.QueryRow(r.Context(), `SELECT count(*) FROM post_likes WHERE post_id = $1`, postID).Scan(&likes)
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "likes": likes})
}
