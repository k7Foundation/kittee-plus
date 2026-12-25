package main

import (
	"hash/fnv"
	"log"
	"math"
	"net/http"
	"sort"
	"strconv"
	"time"
)

func queryInt(r *http.Request, name string, def int) int {
	v := r.URL.Query().Get(name)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}

type recommendedPost struct {
	feedPost
	affinityLikes    int64
	affinityComments int64
}

// handleRecommendations — умная лента: интересы, вовлечённость, подписки,
// свежесть, история просмотров и разнообразие авторов.
func (s *server) handleRecommendations(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(userIDKey).(int64)
	limit := queryInt(r, "limit", 20)
	offset := queryInt(r, "offset", 0)
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}

	interests := make(map[string]float64)
	viewed := make(map[int64]bool)
	if rows, err := s.pool.Query(r.Context(), `SELECT keyword, weight FROM user_interests WHERE user_id = $1`, userID); err == nil {
		for rows.Next() {
			var kw string
			var weight float64
			if rows.Scan(&kw, &weight) == nil {
				interests[kw] = weight
			}
		}
		rows.Close()
	}
	if rows, err := s.pool.Query(r.Context(), `SELECT post_id FROM post_views WHERE user_id = $1`, userID); err == nil {
		for rows.Next() {
			var id int64
			if rows.Scan(&id) == nil {
				viewed[id] = true
			}
		}
		rows.Close()
	}
	authorViews := make(map[int64]int64)
	if rows, err := s.pool.Query(r.Context(), `
		SELECT p.user_id, COUNT(*)
		FROM post_views v
		JOIN posts p ON p.id = v.post_id
		WHERE v.user_id = $1
		GROUP BY p.user_id`, userID); err == nil {
		for rows.Next() {
			var authorID, count int64
			if rows.Scan(&authorID, &count) == nil {
				authorViews[authorID] = count
			}
		}
		rows.Close()
	}

	rows, err := s.pool.Query(r.Context(), `
		SELECT p.id, p.body, p.created_at, p.ai_generated, p.markdown_enabled,
		       u.id, ltrim(u.username, '@'), u.displayusername, COALESCE(u.avatar_url, '/assets/noavatar.png'),
		       COALESCE(a.is_admin, false), COALESCE(a.is_moder, false),
		       COALESCE(a.verifica, false), COALESCE(a.maxed_verifica, false),
		       COALESCE(a.kittee_account, false),
		       (SELECT count(*) FROM post_likes l WHERE l.post_id = p.id),
		       (SELECT count(*) FROM comments c WHERE c.post_id = p.id),
		       EXISTS (SELECT 1 FROM post_likes l WHERE l.post_id = p.id AND l.user_id = $1),
		       p.group_id, g.name,
		       (SELECT count(*) FROM post_images pi WHERE pi.post_id = p.id),
		       EXISTS (SELECT 1 FROM followers f WHERE f.follower_id = $1 AND f.followed_id = p.user_id),
		       (SELECT count(*) FROM post_likes l2 JOIN posts p2 ON p2.id = l2.post_id
		        WHERE l2.user_id = $1 AND p2.user_id = p.user_id),
		       (SELECT count(*) FROM comments c2 JOIN posts p3 ON p3.id = c2.post_id
		        WHERE c2.user_id = $1 AND p3.user_id = p.user_id)
		FROM posts p
		JOIN users u ON u.id = p.user_id
		LEFT JOIN advcusers a ON a.user_id = u.id
		LEFT JOIN conversations g ON g.id = p.group_id
		WHERE u.is_active AND COALESCE(a.is_banned, false) = false AND p.hidden = false
		ORDER BY p.created_at DESC
		LIMIT 300`, userID)
	if err != nil {
		log.Printf("recommendations query: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not load recommendations")
		return
	}
	defer rows.Close()

	now := time.Now()
	posts := []recommendedPost{}
	visibleAuthors := make(map[int64]bool)
	for rows.Next() {
		var rp recommendedPost
		p := &rp.feedPost
		var admin, moder, verifica, maxed, account, following bool
		var imageCount int64
		if err := rows.Scan(
			&p.ID, &p.Body, &p.CreatedAt, &p.AIGenerated, &p.MarkdownEnabled,
			&p.Author.ID, &p.Author.Login, &p.Author.DisplayName, &p.Author.AvatarURL,
			&admin, &moder, &verifica, &maxed, &account,
			&p.Likes, &p.Comments, &p.Liked, &p.GroupID, &p.GroupName,
			&imageCount, &following, &rp.affinityLikes, &rp.affinityComments,
		); err != nil {
			continue
		}
		allowed, seen := visibleAuthors[p.Author.ID]
		if !seen {
			var perr error
			allowed, perr = s.canViewPosts(r.Context(), userID, p.Author.ID)
			if perr != nil {
				log.Printf("recommendations privacy: %v", perr)
				allowed = false
			}
			visibleAuthors[p.Author.ID] = allowed
		}
		if !allowed {
			continue
		}
		p.Author.Badges = badgePaths(admin, moder, verifica, maxed, account)
		p.Images = []feedImage{}
		p.ClientCommands = clientCommandsForPost(p.Body)
		p.ClientCommand, _ = clientUpdateForPost(p.Body)
		p.BodyHTML = renderPostBody(p.Body, p.MarkdownEnabled)
		reasons := []string{}

		ageHours := now.Sub(p.CreatedAt).Hours()
		if ageHours < 0 {
			ageHours = 0
		}
		// Свежесть: экспоненциальное затухание, период полураспада ~36 часов.
		score := 4.5 * math.Exp(-ageHours/52)
		// Комментарии повышают рейтинг, но лайки не дают бонуса:
		// иначе старый пост с лайком мог вставать выше более нового.
		score += 2.6 * math.Log1p(float64(p.Comments))
		// Интересы пользователя по ключевым словам поста.
		interestScore := 0.0
		for _, kw := range keywords(p.Body) {
			interestScore += interests[kw]
		}
		if interestScore != 0 {
			score += interestScore * 0.9
			if interestScore > 0 {
				reasons = append(reasons, "interests")
			}
		}
		// Близость к автору: подписка + прошлые лайки/комментарии его постов.
		if following {
			score += 3.0
			reasons = append(reasons, "following")
		}
		affinity := float64(rp.affinityLikes)*0.6 + float64(rp.affinityComments)*0.8
		if affinity > 0 {
			if affinity > 4 {
				affinity = 4
			}
			score += affinity
			reasons = append(reasons, "author_affinity")
		}
		// Автора, которого пользователь чаще смотрел, поднимаем в рекомендациях.
		if views := authorViews[p.Author.ID]; views > 0 {
			score += math.Min(float64(views), 10) * 1.5
			reasons = append(reasons, "author_watch")
		}
		if imageCount > 0 {
			score += 0.35
		}
		if maxed {
			score += 0.8
		}
		if admin {
			score += 0.4
		}
		// Уже просмотренное понижаем, лайкнутое — почти исключаем.
		if viewed[p.ID] {
			score -= 3.2
		}
		if p.Liked {
			score -= 9
		}
		// Небольшой детерминированный шум для исследования (exploration).
		h := fnv.New64a()
		h.Write([]byte(strconv.FormatInt(userID, 10) + ":" + strconv.FormatInt(p.ID, 10)))
		score += (float64(h.Sum64()%1000)/1000.0 - 0.5) * 0.6

		if score < 0 {
			score = 0
		}
		p.Score = math.Round(score*1000) / 1000
		p.Reasons = reasons
		posts = append(posts, rp)
	}

	sort.SliceStable(posts, func(i, j int) bool {
		return posts[i].feedPost.Score > posts[j].feedPost.Score
	})

	// Диверсификация: не больше двух постов одного автора подряд в выдаче,
	// насколько это возможно без потери релевантности.
	ordered := make([]recommendedPost, 0, len(posts))
	authorCount := make(map[int64]int)
	used := make([]bool, len(posts))
	for len(ordered) < len(posts) {
		best := -1
		bestAdjusted := -1.0
		for i := range posts {
			if used[i] {
				continue
			}
			penalty := 1.0
			if c := authorCount[posts[i].Author.ID]; c >= 1 {
				penalty = 1.0 / float64(c+1)
			}
			adjusted := posts[i].feedPost.Score * penalty
			if adjusted > bestAdjusted {
				bestAdjusted = adjusted
				best = i
			}
		}
		if best == -1 {
			break
		}
		used[best] = true
		authorCount[posts[best].Author.ID]++
		ordered = append(ordered, posts[best])
	}

	if offset > len(ordered) {
		offset = len(ordered)
	}
	end := offset + limit
	if end > len(ordered) {
		end = len(ordered)
	}
	page := make([]feedPost, 0, end-offset)
	ids := make([]int64, 0, end-offset)
	for i := offset; i < end; i++ {
		page = append(page, ordered[i].feedPost)
		ids = append(ids, ordered[i].feedPost.ID)
	}

	if len(ids) > 0 {
		imageRows, err := s.pool.Query(r.Context(), `
			SELECT id, post_id, path, COALESCE(thumb_path, ''), position
			FROM post_images WHERE post_id = ANY($1) ORDER BY post_id, position`, ids)
		if err == nil {
			imagesByPost := make(map[int64][]feedImage)
			for imageRows.Next() {
				var image feedImage
				var postID int64
				if imageRows.Scan(&image.ID, &postID, &image.Path, &image.ThumbPath, &image.Position) == nil {
					imagesByPost[postID] = append(imagesByPost[postID], image)
				}
			}
			imageRows.Close()
			for i := range page {
				if images := imagesByPost[page[i].ID]; images != nil {
					page[i].Images = images
				}
			}
		}
		_, _ = s.pool.Exec(r.Context(), `
			INSERT INTO post_views (user_id, post_id, viewed_at)
			SELECT $1, unnest($2::bigint[]), now()
			ON CONFLICT (user_id, post_id) DO UPDATE SET viewed_at = excluded.viewed_at`, userID, ids)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"posts":     page,
		"limit":     limit,
		"offset":    offset,
		"algorithm": "hybrid-v1",
	})
}
