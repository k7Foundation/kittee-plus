package main

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

// checkMuted возвращает true, если аккаунт заглушён и срок не истёк.
func (s *server) checkMuted(ctx context.Context, userID int64) (bool, string, *time.Time, error) {
	var muted bool
	var reason string
	var until *time.Time
	err := s.pool.QueryRow(ctx, `
		SELECT a.muted, COALESCE(a.muted_reason, ''), a.muted_until
		FROM advcusers a WHERE a.user_id = $1`, userID).
		Scan(&muted, &reason, &until)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, "", nil, nil
	}
	if err != nil {
		return false, "", nil, err
	}
	if !muted {
		return false, "", nil, nil
	}
	if until != nil && !until.After(time.Now()) {
		return false, "", nil, nil
	}
	return true, reason, until, nil
}

func writeMutedError(w http.ResponseWriter, reason string, until *time.Time) {
	writeJSON(w, http.StatusForbidden, map[string]any{
		"error":       "account is muted",
		"code":        "account_muted",
		"reason":      reason,
		"muted_until": until,
	})
}
