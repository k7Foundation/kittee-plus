package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// Notification is a single real-time or stored user notification.
type Notification struct {
	ID             int64             `json:"id"`
	Type           string            `json:"type"`
	Template       string            `json:"template"`
	Params         map[string]string `json:"params"`
	ActorID        *int64            `json:"actor_id,omitempty"`
	ActorLogin     *string           `json:"actor_login,omitempty"`
	ActorAvatarURL *string           `json:"actor_avatar_url,omitempty"`
	ActorBadges    []string          `json:"actor_badges,omitempty"`
	PostID         *int64            `json:"post_id,omitempty"`
	CommentID      *int64            `json:"comment_id,omitempty"`
	Message        string            `json:"message"`
	CreatedAt      time.Time         `json:"created_at"`
	ReadAt         *time.Time        `json:"read_at,omitempty"`
}

type wsClient struct {
	userID int64
	conn   *websocket.Conn
	send   chan []byte
	hub    *notificationHub
}

type notificationHub struct {
	mu      sync.RWMutex
	clients map[int64]map[*wsClient]struct{}
}

func newNotificationHub() *notificationHub {
	return &notificationHub{clients: make(map[int64]map[*wsClient]struct{})}
}

func (h *notificationHub) register(c *wsClient) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.clients[c.userID] == nil {
		h.clients[c.userID] = make(map[*wsClient]struct{})
	}
	h.clients[c.userID][c] = struct{}{}
}

func (h *notificationHub) unregister(c *wsClient) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if conns := h.clients[c.userID]; conns != nil {
		delete(conns, c)
		if len(conns) == 0 {
			delete(h.clients, c.userID)
		}
	}
}

func (h *notificationHub) sendToUser(userID int64, payload []byte) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for c := range h.clients[userID] {
		select {
		case c.send <- payload:
		default:
			// Медленный клиент — дропаем сообщение, чтобы не блокировать остальных.
		}
	}
}

// SendNotification сохраняет уведомление в БД и пушит его получателю по WebSocket.
// template — стабильный ключ шаблона (like_post, like_photos, comment_post, follow_user),
// message — шаблонный текст с плейсхолдерами ({actor}, {preview}) для клиентов,
// params — значения плейсхолдеров. Клиенты сами локализуют текст.
func (s *server) SendNotification(ctx context.Context, recipientID, actorID int64, typ, template string, postID, commentID *int64, params map[string]string) {
	if recipientID == 0 || recipientID == actorID {
		return
	}
	templates := map[string]string{
		"like_post":     "{actor} liked your post",
		"like_photos":   "{actor} liked your photos",
		"comment_post":  "{actor} commented on your post: {preview}",
		"post_hidden":   "{actor} hid your post: {reason}",
		"request_email": "{actor} asked you to add an email",
		"follow_user":   "{actor} started following you",
	}
	message := templates[template]
	if message == "" {
		message = "{actor}"
	}
	if params == nil {
		params = map[string]string{}
	}
	paramsJSON, _ := json.Marshal(params)
	var n Notification
	err := s.pool.QueryRow(ctx, `
		INSERT INTO notifications (user_id, actor_id, type, template, params, post_id, comment_id, message)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id, created_at`, recipientID, actorID, typ, template, paramsJSON, postID, commentID, message).
		Scan(&n.ID, &n.CreatedAt)
	if err != nil {
		log.Printf("notification insert: %v", err)
		return
	}
	n.Type = typ
	n.Template = template
	n.Params = params
	n.Message = message
	n.PostID = postID
	n.CommentID = commentID
	n.ActorID = &actorID
	var admin, moder, verifica, maxed, account bool
	_ = s.pool.QueryRow(ctx, `
		SELECT ltrim(u.username, '@'), COALESCE(u.avatar_url, '/assets/noavatar.png'),
		       COALESCE(a.is_admin,false), COALESCE(a.is_moder,false), COALESCE(a.verifica,false),
		       COALESCE(a.maxed_verifica,false), COALESCE(a.kittee_account,false)
		FROM users u LEFT JOIN advcusers a ON a.user_id = u.id
		WHERE u.id = $1`, actorID).
		Scan(&n.ActorLogin, &n.ActorAvatarURL, &admin, &moder, &verifica, &maxed, &account)
	n.ActorBadges = badgePaths(admin, moder, verifica, maxed, account)
	if s.hub == nil {
		return
	}
	payload, err := json.Marshal(n)
	if err != nil {
		return
	}
	s.hub.sendToUser(recipientID, payload)
}

func (c *wsClient) writePump() {
	ticker := time.NewTicker(30 * time.Second)
	defer func() {
		ticker.Stop()
		_ = c.conn.Close()
	}()
	for {
		select {
		case msg, ok := <-c.send:
			_ = c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if !ok {
				_ = c.conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}
			if err := c.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
		case <-ticker.C:
			_ = c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

func (s *server) wsAuthUser(r *http.Request) (int64, bool) {
	token := ""
	if header := r.Header.Get("Authorization"); strings.HasPrefix(header, "Bearer ") {
		token = strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
	}
	if token == "" {
		token = strings.TrimSpace(r.URL.Query().Get("token"))
	}
	if token == "" {
		return 0, false
	}
	var userID int64
	var emailVerified, banned bool
	var isBot bool
	err := s.pool.QueryRow(r.Context(), `
		SELECT u.id, u.email_verified, COALESCE(a.is_banned, false), COALESCE(u.is_bot, false)
		FROM users u
		LEFT JOIN advcusers a ON a.user_id = u.id
		WHERE u.id = COALESCE(
			(SELECT s.user_id FROM sessions s WHERE s.token_hash = $1 AND s.expires_at > now() LIMIT 1),
			(SELECT t.user_id FROM mcp_tokens t WHERE t.token_hash = $1 AND t.revoked_at IS NULL LIMIT 1)
		)`, hashToken(token)).
		Scan(&userID, &emailVerified, &banned, &isBot)
	if err != nil || banned {
		return 0, false
	}
	if s.cfg.RequireEmailVerification && !emailVerified && !isBot {
		return 0, false
	}
	return userID, true
}

var wsUpgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	CheckOrigin:     func(r *http.Request) bool { return true },
}

func (s *server) handleWebSocket(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.wsAuthUser(r)
	if !ok {
		jsonErr(w, http.StatusUnauthorized, "unauthorized", "valid session token required")
		return
	}
	conn, err := wsUpgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("ws upgrade: %v", err)
		return
	}
	if s.hub == nil {
		s.hub = newNotificationHub()
	}
	client := &wsClient{userID: userID, conn: conn, send: make(chan []byte, 32), hub: s.hub}
	s.hub.register(client)
	go client.writePump()

	// При подключении отправляем непрочитанные уведомления, чтобы клиент не терял их.
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		rows, err := s.pool.Query(ctx, `
			SELECT n.id, n.type, n.template, n.params, n.actor_id, ltrim(u.username, '@'), COALESCE(u.avatar_url, '/assets/noavatar.png'),
			       COALESCE(a.is_admin,false), COALESCE(a.is_moder,false), COALESCE(a.verifica,false),
			       COALESCE(a.maxed_verifica,false), COALESCE(a.kittee_account,false),
			       n.post_id, n.comment_id, n.message, n.created_at, n.read_at
			FROM notifications n
			LEFT JOIN users u ON u.id = n.actor_id
			LEFT JOIN advcusers a ON a.user_id = n.actor_id
			WHERE n.user_id = $1 AND n.read_at IS NULL
			ORDER BY n.created_at DESC LIMIT 50`, userID)
		if err != nil {
			return
		}
		defer rows.Close()
		for rows.Next() {
			var n Notification
			var paramsRaw []byte
			var admin, moder, verifica, maxed, account bool
			if rows.Scan(&n.ID, &n.Type, &n.Template, &paramsRaw, &n.ActorID, &n.ActorLogin, &n.ActorAvatarURL,
				&admin, &moder, &verifica, &maxed, &account,
				&n.PostID, &n.CommentID, &n.Message, &n.CreatedAt, &n.ReadAt) != nil {
				continue
			}
			_ = json.Unmarshal(paramsRaw, &n.Params)
			if n.Params == nil {
				n.Params = map[string]string{}
			}
			n.ActorBadges = badgePaths(admin, moder, verifica, maxed, account)
			if payload, err := json.Marshal(n); err == nil {
				select {
				case client.send <- payload:
					// Помечаем доставленное прочитанным, иначе при каждом
					// переподключении клиент получал бы те же уведомления.
					if _, err := s.pool.Exec(ctx, `
						UPDATE notifications SET read_at = now()
						WHERE id = $1 AND user_id = $2 AND read_at IS NULL`, n.ID, userID); err != nil {
						log.Printf("ws mark notification read: %v", err)
					}
				default:
				}
			}
		}
	}()

	conn.SetReadLimit(4096)
	_ = conn.SetReadDeadline(time.Now().Add(90 * time.Second))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(90 * time.Second))
	})
	for {
		if _, _, err := conn.ReadMessage(); err != nil {
			break
		}
		_ = conn.SetReadDeadline(time.Now().Add(90 * time.Second))
	}
	s.hub.unregister(client)
	close(client.send)
	_ = conn.Close()
}

func (s *server) handleNotifications(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(userIDKey).(int64)
	limit := queryInt(r, "limit", 30)
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	offset := queryInt(r, "offset", 0)
	if offset < 0 {
		offset = 0
	}
	rows, err := s.pool.Query(r.Context(), `
		SELECT n.id, n.type, n.template, n.params, n.actor_id, ltrim(u.username, '@'), COALESCE(u.avatar_url, '/assets/noavatar.png'),
		       COALESCE(a.is_admin,false), COALESCE(a.is_moder,false), COALESCE(a.verifica,false),
		       COALESCE(a.maxed_verifica,false), COALESCE(a.kittee_account,false),
		       n.post_id, n.comment_id, n.message, n.created_at, n.read_at
		FROM notifications n
		LEFT JOIN users u ON u.id = n.actor_id
		LEFT JOIN advcusers a ON a.user_id = n.actor_id
		WHERE n.user_id = $1
		ORDER BY n.created_at DESC LIMIT $2 OFFSET $3`, userID, limit, offset)
	if err != nil {
		log.Printf("notifications query: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not load notifications")
		return
	}
	defer rows.Close()
	items := []Notification{}
	for rows.Next() {
		var n Notification
		var paramsRaw []byte
		var admin, moder, verifica, maxed, account bool
		if rows.Scan(&n.ID, &n.Type, &n.Template, &paramsRaw, &n.ActorID, &n.ActorLogin, &n.ActorAvatarURL,
			&admin, &moder, &verifica, &maxed, &account,
			&n.PostID, &n.CommentID, &n.Message, &n.CreatedAt, &n.ReadAt) == nil {
			_ = json.Unmarshal(paramsRaw, &n.Params)
			if n.Params == nil {
				n.Params = map[string]string{}
			}
			n.ActorBadges = badgePaths(admin, moder, verifica, maxed, account)
			items = append(items, n)
		}
	}
	var unread int64
	_ = s.pool.QueryRow(r.Context(), `SELECT count(*) FROM notifications WHERE user_id = $1 AND read_at IS NULL`, userID).Scan(&unread)
	writeJSON(w, http.StatusOK, map[string]any{"notifications": items, "unread": unread})
}

func (s *server) handleNotificationRead(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(userIDKey).(int64)
	if r.URL.Path == "/api/notifications/read-all" {
		if _, err := s.pool.Exec(r.Context(), `UPDATE notifications SET read_at = now() WHERE user_id = $1 AND read_at IS NULL`, userID); err != nil {
			jsonErr(w, http.StatusInternalServerError, "internal", "could not mark notifications read")
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
		return
	}
	id, ok := pathID(r, "id")
	if !ok {
		jsonErr(w, http.StatusBadRequest, "bad_request", "invalid notification id")
		return
	}
	_, err := s.pool.Exec(r.Context(), `UPDATE notifications SET read_at = now() WHERE id = $1 AND user_id = $2 AND read_at IS NULL`, id, userID)
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not mark notification read")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// handleNotificationsClear удаляет уведомления текущего пользователя.
// По умолчанию — все; ?read=true — только прочитанные (непрочитанные остаются).
func (s *server) handleNotificationsClear(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(userIDKey).(int64)
	onlyRead := r.URL.Query().Get("read") == "true" || r.URL.Query().Get("scope") == "read"
	query := `DELETE FROM notifications WHERE user_id = $1`
	args := []any{userID}
	if onlyRead {
		query += ` AND read_at IS NOT NULL`
	}
	res, err := s.pool.Exec(r.Context(), query, args...)
	if err != nil {
		log.Printf("notifications clear: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not clear notifications")
		return
	}
	deleted := res.RowsAffected()
	if s.hub != nil {
		payload, _ := json.Marshal(map[string]any{
			"type": "notifications_cleared", "deleted": deleted, "read_only": onlyRead,
		})
		s.hub.sendToUser(userID, payload)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok", "deleted": deleted, "read_only": onlyRead,
	})
}

// handleNotificationDelete удаляет одно собственное уведомление.
func (s *server) handleNotificationDelete(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(userIDKey).(int64)
	id, ok := pathID(r, "id")
	if !ok {
		jsonErr(w, http.StatusBadRequest, "bad_request", "invalid notification id")
		return
	}
	res, err := s.pool.Exec(r.Context(), `DELETE FROM notifications WHERE id = $1 AND user_id = $2`, id, userID)
	if err != nil {
		log.Printf("notification delete: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not delete notification")
		return
	}
	if res.RowsAffected() == 0 {
		jsonErr(w, http.StatusNotFound, "not_found", "notification not found")
		return
	}
	if s.hub != nil {
		payload, _ := json.Marshal(map[string]any{"type": "notification_deleted", "id": id})
		s.hub.sendToUser(userID, payload)
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "deleted": 1})
}
