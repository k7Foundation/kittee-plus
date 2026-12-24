package main

import (
	"context"
	"regexp"
	"strings"
)

var wordRE = regexp.MustCompile(`[a-zA-Zа-яА-ЯёЁ0-9_]{3,}`)

var stopWords = map[string]bool{
	"the": true, "and": true, "for": true, "with": true, "that": true, "this": true,
	"you": true, "are": true, "not": true, "but": true, "have": true, "has": true,
	"это": true, "что": true, "для": true, "как": true, "она": true, "они": true,
	"ного": true, "или": true, "если": true, "быть": true, "уже": true, "еще": true,
	"очень": true, "все": true, "всего": true, "был": true, "была": true, "были": true,
}

// keywords extracts a small set of meaningful tokens from post text.
func keywords(text string) []string {
	parts := wordRE.FindAllString(strings.ToLower(text), -1)
	seen := make(map[string]bool, len(parts))
	out := make([]string, 0, 12)
	for _, part := range parts {
		if stopWords[part] || seen[part] {
			continue
		}
		seen[part] = true
		out = append(out, part)
		if len(out) == 12 {
			break
		}
	}
	return out
}

// adjustInterests updates the learned interest profile after a like/unlike.
func (s *server) adjustInterests(ctx context.Context, userID int64, body string, delta float64) error {
	for _, keyword := range keywords(body) {
		_, err := s.pool.Exec(ctx, `
			INSERT INTO user_interests (user_id, keyword, weight)
			VALUES ($1, $2, $3)
			ON CONFLICT (user_id, keyword) DO UPDATE SET
				weight = GREATEST(-10, LEAST(10, user_interests.weight + EXCLUDED.weight))`,
			userID, keyword, delta)
		if err != nil {
			return err
		}
	}
	return nil
}
