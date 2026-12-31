// kitteeplus-mcp — MCP-сервер (stdio) для нейросетей и агентов.
// Даёт инструменты для работы с API Kittee Plus: лента, рекомендации,
// посты, лайки, комментарии, профили, чаты, друзья, уведомления.
//
// Переменные окружения:
//
//	KITTEEPLUS_API_URL — базовый URL API (по умолчанию http://127.0.0.1:8494)
//	KITTEEPLUS_TOKEN   — Bearer-токен сессии для приватных методов
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const protocolVersion = "2024-11-05"

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type toolDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

type apiClient struct {
	baseURL string
	token   string
	http    *http.Client
}

func schema(props map[string]any, required ...string) map[string]any {
	s := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func pString(desc string) map[string]any {
	return map[string]any{"type": "string", "description": desc}
}

func pInt(desc string) map[string]any {
	return map[string]any{"type": "integer", "description": desc}
}

func pBool(desc string) map[string]any {
	return map[string]any{"type": "boolean", "description": desc}
}

func pIntArray(desc string) map[string]any {
	return map[string]any{"type": "array", "items": map[string]any{"type": "integer"}, "description": desc}
}

func tools() []toolDef {
	return []toolDef{
		{"get_config", "Публичная конфигурация инстанса Kittee Plus", schema(map[string]any{})},
		{"health", "Проверка доступности API и БД", schema(map[string]any{})},
		{"get_feed", "Лента постов", schema(map[string]any{"limit": pInt("Сколько постов (1-50)"), "offset": pInt("Смещение")})},
		{"get_recommendations", "Умные рекомендации постов для текущего пользователя", schema(map[string]any{"limit": pInt("Сколько постов (1-50)"), "offset": pInt("Смещение")})},
		{"get_me", "Профиль текущего пользователя", schema(map[string]any{})},
		{"create_post", "Создать пост (всегда помечается как сгенерированный ИИ: ai_generated=true)", schema(map[string]any{"body": pString("Текст поста"), "image_ids": pIntArray("ID загруженных изображений"), "group_id": pInt("ID группы (необязательно)")}, "body")},
		{"like_post", "Поставить лайк посту", schema(map[string]any{"post_id": pInt("ID поста")}, "post_id")},
		{"unlike_post", "Убрать лайк с поста", schema(map[string]any{"post_id": pInt("ID поста")}, "post_id")},
		{"get_comments", "Комментарии к посту", schema(map[string]any{"post_id": pInt("ID поста")}, "post_id")},
		{"add_comment", "Добавить комментарий к посту", schema(map[string]any{"post_id": pInt("ID поста"), "body": pString("Текст комментария")}, "post_id", "body")},
		{"delete_comment", "Удалить свой комментарий", schema(map[string]any{"comment_id": pInt("ID комментария")}, "comment_id")},
		{"get_profile", "Профиль пользователя", schema(map[string]any{"user_id": pInt("ID пользователя")}, "user_id")},
		{"get_user_posts", "Посты пользователя", schema(map[string]any{"user_id": pInt("ID пользователя")}, "user_id")},
		{"follow_user", "Подписаться на пользователя", schema(map[string]any{"user_id": pInt("ID пользователя")}, "user_id")},
		{"unfollow_user", "Отписаться от пользователя", schema(map[string]any{"user_id": pInt("ID пользователя")}, "user_id")},
		{"get_groups", "Список групп", schema(map[string]any{})},
		{"create_group", "Создать группу", schema(map[string]any{"name": pString("Название группы"), "description": pString("Описание")}, "name")},
		{"join_group", "Вступить в группу", schema(map[string]any{"group_id": pInt("ID группы")}, "group_id")},
		{"get_chats", "Список чатов пользователя", schema(map[string]any{})},
		{"open_chat", "Открыть или создать личный чат с другом", schema(map[string]any{"user_id": pInt("ID пользователя")}, "user_id")},
		{"create_chat_request", "Отправить заявку на чат", schema(map[string]any{"user_id": pInt("ID пользователя")}, "user_id")},
		{"create_group_chat", "Создать групповой чат", schema(map[string]any{"name": pString("Название чата"), "member_ids": pIntArray("ID участников")}, "name")},
		{"get_messages", "Сообщения чата", schema(map[string]any{"chat_id": pInt("ID чата")}, "chat_id")},
		{"send_message", "Отправить сообщение в чат", schema(map[string]any{"chat_id": pInt("ID чата"), "body": pString("Текст сообщения")}, "chat_id", "body")},
		{"get_friends", "Список друзей и заявок", schema(map[string]any{})},
		{"send_friend_request", "Отправить заявку в друзья", schema(map[string]any{"user_id": pInt("ID пользователя")}, "user_id")},
		{"accept_friend_request", "Принять заявку в друзья", schema(map[string]any{"user_id": pInt("ID пользователя")}, "user_id")},
		{"get_notifications", "Уведомления пользователя", schema(map[string]any{"limit": pInt("Сколько уведомлений (1-100)"), "offset": pInt("Смещение")})},
		{"mark_notification_read", "Отметить уведомление прочитанным", schema(map[string]any{"notification_id": pInt("ID уведомления")}, "notification_id")},
		{"mark_all_notifications_read", "Отметить все уведомления прочитанными", schema(map[string]any{})},
		{"do_i_need_to_verify_email", "Нужно ли подтверждение почты; если да — письмо отправляется повторно", schema(map[string]any{"email": pString("Email аккаунта (для авторизованного пользователя необязателен)")})},
		{"resend_verification", "Повторно отправить письмо подтверждения", schema(map[string]any{"email": pString("Email аккаунта")}, "email")},
		{"create_mcp_token", "Создать MCP-токен для текущего аккаунта (токен возвращается один раз)", schema(map[string]any{"name": pString("Название токена")})},
		{"list_mcp_tokens", "Список MCP-токенов текущего аккаунта", schema(map[string]any{})},
		{"create_mcp_bot", "Создать бота без email/пароля: только @username и токен", schema(map[string]any{"username": pString("@username бота (3-32 символа)"), "kind": pString("mcp или regular (по умолчанию mcp)"), "name": pString("Отображаемое имя")}, "username")},
		{"list_mcp_bots", "Список созданных вами ботов", schema(map[string]any{})},
		{"get_privacy", "Настройки конфиденциальности текущего пользователя", schema(map[string]any{})},
		{"update_privacy", "Обновить настройки конфиденциальности (who_can_message_first: all|request|nobody, who_can_friend_request: all|friends_of_friends|nobody, who_can_comment: all|friends|nobody)", schema(map[string]any{"who_can_message_first": pString("all, request или nobody"), "who_can_friend_request": pString("all, friends_of_friends или nobody"), "who_can_comment": pString("all, friends или nobody")})},
		{"report_content", "Пожаловаться на пост, комментарий, пользователя или сообщение", schema(map[string]any{"target_type": pString("post, comment, user или message"), "target_id": pInt("ID цели"), "reason": pString("Краткая причина"), "details": pString("Подробности")}, "target_type", "target_id", "reason")},
	}
}

func adminTools() []toolDef {
	return []toolDef{
		{"admin_overview", "Админ-обзор: статистика инстанса Kittee Plus", schema(map[string]any{})},
		{"admin_users", "Список пользователей: q (поиск), filter (all/admins/moderators/banned/muted/bots), limit/offset", schema(map[string]any{
			"q":      pString("Поиск по логину, отображению, имени или почте"),
			"filter": pString("all, admins, moderators, banned, muted или bots"),
			"limit":  pInt("Количество записей (по умолчанию 20, максимум 100)"),
			"offset": pInt("Смещение"),
		})},
		{"admin_user_update", "Обновить пользователя: роли, бан, муть, верификация; передавайте только нужные поля", schema(map[string]any{
			"user_id":        pInt("ID пользователя"),
			"is_admin":       pBool("Назначить/снять администратора"),
			"is_moder":       pBool("Назначить/снять модератора"),
			"is_banned":      pBool("Забанить/разбанить"),
			"banned_reason":  pString("Причина бана (до 500 символов)"),
			"is_muted":       pBool("Заглушить/разглушить"),
			"muted_until":    pString("Срок мута в RFC3339; если не указан и is_muted=true — без срока"),
			"muted_reason":   pString("Причина мута (до 500 символов)"),
			"verifica":       pBool("Поставить/снять верификацию"),
			"maxed_verifica": pBool("Поставить/снять максимальную верификацию"),
			"kittee_account": pBool("Привязать/отвязать аккаунт Kittee"),
		}, "user_id")},
		{"admin_request_email", "Отправить пользователю письмо для запроса почты", schema(map[string]any{
			"user_id": pInt("ID пользователя"),
		}, "user_id")},
		{"admin_delete_user", "Удалить аккаунт администратором (hard delete, своё удаление запрещено)", schema(map[string]any{
			"user_id": pInt("ID пользователя"),
		}, "user_id")},
		{"admin_posts", "Список публикаций для модерации: q (поиск), limit/offset", schema(map[string]any{
			"q":      pString("Поиск по тексту или автору"),
			"limit":  pInt("Количество записей (по умолчанию 20, максимум 100)"),
			"offset": pInt("Смещение"),
		})},
		{"admin_post_hide", "Скрыть публикацию с причиной", schema(map[string]any{
			"post_id": pInt("ID публикации"),
			"reason":  pString("Причина скрытия (до 500 символов)"),
		}, "post_id", "reason")},
		{"admin_post_unhide", "Восстановить скрытую публикацию", schema(map[string]any{
			"post_id": pInt("ID публикации"),
		}, "post_id")},
		{"admin_post_delete", "Удалить публикацию вместе с медиа (необратимо)", schema(map[string]any{
			"post_id": pInt("ID публикации"),
		}, "post_id")},
		{"admin_reports", "Список жалоб: status (all/open/reviewed/dismissed/actioned), limit/offset", schema(map[string]any{
			"status": pString("all, open, reviewed, dismissed или actioned"),
			"limit":  pInt("Количество записей (по умолчанию 20, максимум 100)"),
			"offset": pInt("Смещение"),
		})},
		{"admin_report_update", "Обновить статус жалобы", schema(map[string]any{
			"report_id": pInt("ID жалобы"),
			"status":    map[string]any{"type": "string", "enum": []string{"open", "reviewed", "dismissed", "actioned"}, "description": "Новый статус"},
		}, "report_id", "status")},
		{"admin_comment_delete", "Удалить комментарий администратором", schema(map[string]any{
			"comment_id": pInt("ID комментария"),
		}, "comment_id")},
		{"admin_support_messages", "Обращения поддержки: status (all/open/in_review/resolved/rejected), limit/offset", schema(map[string]any{
			"status": pString("all, open, in_review, resolved или rejected"),
			"limit":  pInt("Количество записей (по умолчанию 50, максимум 100)"),
			"offset": pInt("Смещение"),
		})},
		{"admin_support_reply", "Ответить на обращение поддержки", schema(map[string]any{
			"message_id": pInt("ID обращения"),
			"body":       pString("Текст ответа (1-5000 символов)"),
		}, "message_id", "body")},
		{"admin_support_resolve", "Закрыть или отклонить обращение; unban=true только для ban_appeal", schema(map[string]any{
			"message_id": pInt("ID обращения"),
			"status":     map[string]any{"type": "string", "enum": []string{"resolved", "rejected"}, "description": "Новый статус"},
			"unban":      pBool("Снять бан (только для ban_appeal)"),
		}, "message_id", "status")},
		{"admin_create_post", "Опубликовать пост от имени администратора", schema(map[string]any{
			"body":         pString("Текст поста (1-10000 символов)"),
			"image_ids":    pIntArray("ID загруженных изображений (до 4)"),
			"markdown":     map[string]any{"type": "boolean", "description": "Рендерить Markdown (по умолчанию true)"},
			"ai_generated": map[string]any{"type": "boolean", "description": "Помечить пост как сгенерированный ИИ"},
		}, "body")},
		{"admin_post_preview", "Предпросмотр поста и распознавания шорткодов", schema(map[string]any{
			"body":     pString("Текст поста"),
			"markdown": map[string]any{"type": "boolean", "description": "Рендерить Markdown (по умолчанию true)"},
		}, "body")},
		{"admin_client_command", "Отправить всем командой клиента (Client/Update) с версией и ссылкой", schema(map[string]any{
			"command": pString("Команда (по умолчанию Client/Update)"),
			"version": pString("Версия клиента"),
			"url":     pString("Ссылка https://… на скачивание/описание"),
			"title":   pString("Заголовок уведомления (до 200 символов)"),
			"text":    pString("Текст уведомления (до 5000 символов)"),
		}, "version", "url")},
	}
}

func (c *apiClient) request(method, path string, body any) (any, error) {
	client := c.http
	if client == nil {
		client = http.DefaultClient
	}
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.baseURL+path, reader)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	var parsed any
	if len(bytes.TrimSpace(raw)) > 0 {
		_ = json.Unmarshal(raw, &parsed)
	}
	if resp.StatusCode >= 400 {
		msg := strings.TrimSpace(string(raw))
		if msg == "" {
			msg = resp.Status
		}
		return nil, fmt.Errorf("API %d: %s", resp.StatusCode, msg)
	}
	if parsed == nil {
		parsed = map[string]any{"status": "ok"}
	}
	return parsed, nil
}

func argString(args map[string]any, key string) string {
	if v, ok := args[key]; ok {
		switch t := v.(type) {
		case string:
			return t
		case float64:
			return strconv.FormatFloat(t, 'f', -1, 64)
		}
	}
	return ""
}

func argInt64(args map[string]any, key string) (int64, bool) {
	if v, ok := args[key]; ok {
		switch t := v.(type) {
		case float64:
			return int64(t), true
		case string:
			n, err := strconv.ParseInt(t, 10, 64)
			if err == nil {
				return n, true
			}
		case json.Number:
			n, err := t.Int64()
			if err == nil {
				return n, true
			}
		}
	}
	return 0, false
}

func argBool(args map[string]any, key string) (bool, bool) {
	if v, ok := args[key]; ok {
		b, ok := v.(bool)
		return b, ok
	}
	return false, false
}

func argStringPresent(args map[string]any, key string) (string, bool) {
	if v, ok := args[key]; ok {
		s, ok := v.(string)
		return s, ok
	}
	return "", false
}

func argInt64Slice(args map[string]any, key string) []int64 {
	out := []int64{}
	if arr, ok := args[key].([]any); ok {
		for _, item := range arr {
			if f, ok := item.(float64); ok {
				out = append(out, int64(f))
			}
		}
	}
	return out
}

func queryParams(pairs ...string) string {
	q := url.Values{}
	for i := 0; i+1 < len(pairs); i += 2 {
		if pairs[i+1] != "" {
			q.Set(pairs[i], pairs[i+1])
		}
	}
	if enc := q.Encode(); enc != "" {
		return "?" + enc
	}
	return ""
}

func (c *apiClient) withToken(token string) *apiClient {
	clone := *c
	clone.token = token
	return &clone
}

func (c *apiClient) callTool(name string, args map[string]any) (string, bool) {
	var (
		res any
		err error
	)
	idOr := func(key string) string {
		if n, ok := argInt64(args, key); ok {
			return strconv.FormatInt(n, 10)
		}
		return ""
	}
	limit := func() string {
		if n, ok := argInt64(args, "limit"); ok {
			return strconv.FormatInt(n, 10)
		}
		return ""
	}
	offset := func() string {
		if n, ok := argInt64(args, "offset"); ok {
			return strconv.FormatInt(n, 10)
		}
		return ""
	}
	if strings.HasPrefix(name, "admin_") && !c.isAdmin() {
		return "admin: administrator access required", true
	}

	switch name {
	case "get_config":
		res, err = c.request("GET", "/config", nil)
	case "health":
		res, err = c.request("GET", "/health", nil)
	case "get_feed":
		res, err = c.request("GET", "/api/v1/feed"+queryParams("limit", limit(), "offset", offset()), nil)
	case "get_recommendations":
		res, err = c.request("GET", "/api/v1/recommendations"+queryParams("limit", limit(), "offset", offset()), nil)
	case "get_me":
		res, err = c.request("GET", "/api/v1/me", nil)
	case "create_post":
		body := map[string]any{"body": argString(args, "body"), "ai_generated": true}
		if ids := argInt64Slice(args, "image_ids"); len(ids) > 0 {
			body["image_ids"] = ids
		}
		if gid, ok := argInt64(args, "group_id"); ok {
			body["group_id"] = gid
		}
		res, err = c.request("POST", "/api/v1/posts", body)
	case "like_post":
		res, err = c.request("POST", "/api/v1/posts/"+idOr("post_id")+"/like", map[string]any{})
	case "unlike_post":
		res, err = c.request("DELETE", "/api/v1/posts/"+idOr("post_id")+"/like", nil)
	case "get_comments":
		res, err = c.request("GET", "/api/v1/posts/"+idOr("post_id")+"/comments", nil)
	case "add_comment":
		res, err = c.request("POST", "/api/v1/posts/"+idOr("post_id")+"/comments", map[string]any{"body": argString(args, "body")})
	case "delete_comment":
		res, err = c.request("DELETE", "/api/v1/comments/"+idOr("comment_id"), nil)
	case "get_profile":
		res, err = c.request("GET", "/api/v1/users/"+idOr("user_id")+"/profile", nil)
	case "get_user_posts":
		res, err = c.request("GET", "/api/v1/users/"+idOr("user_id")+"/posts", nil)
	case "follow_user":
		res, err = c.request("POST", "/api/v1/users/"+idOr("user_id")+"/follow", map[string]any{})
	case "unfollow_user":
		res, err = c.request("DELETE", "/api/v1/users/"+idOr("user_id")+"/follow", nil)
	case "get_groups":
		res, err = c.request("GET", "/api/v1/groups", nil)
	case "create_group":
		res, err = c.request("POST", "/api/v1/groups", map[string]any{"name": argString(args, "name"), "description": argString(args, "description")})
	case "join_group":
		res, err = c.request("POST", "/api/v1/groups/"+idOr("group_id")+"/join", map[string]any{})
	case "get_chats":
		res, err = c.request("GET", "/api/v1/chats", nil)
	case "open_chat":
		res, err = c.request("POST", "/api/v1/chats", map[string]any{"user_id": mustInt(args, "user_id")})
	case "create_chat_request":
		res, err = c.request("POST", "/api/v1/chats/request", map[string]any{"user_id": mustInt(args, "user_id")})
	case "create_group_chat":
		res, err = c.request("POST", "/api/v1/chats/group", map[string]any{"name": argString(args, "name"), "member_ids": argInt64Slice(args, "member_ids")})
	case "get_messages":
		res, err = c.request("GET", "/api/v1/chats/"+idOr("chat_id")+"/messages", nil)
	case "send_message":
		res, err = c.request("POST", "/api/v1/chats/"+idOr("chat_id")+"/messages", map[string]any{"body": argString(args, "body")})
	case "get_friends":
		res, err = c.request("GET", "/api/v1/friends", nil)
	case "send_friend_request":
		res, err = c.request("POST", "/api/v1/friends", map[string]any{"user_id": mustInt(args, "user_id"), "accept": false})
	case "accept_friend_request":
		res, err = c.request("POST", "/api/v1/friends", map[string]any{"user_id": mustInt(args, "user_id"), "accept": true})
	case "get_notifications":
		res, err = c.request("GET", "/api/v1/notifications"+queryParams("limit", limit(), "offset", offset()), nil)
	case "mark_notification_read":
		res, err = c.request("POST", "/api/v1/notifications/"+idOr("notification_id")+"/read", map[string]any{})
	case "mark_all_notifications_read":
		res, err = c.request("POST", "/api/v1/notifications/read-all", map[string]any{})
	case "do_i_need_to_verify_email":
		res, err = c.request("POST", "/api/v1/doineedtoreverifyemail", map[string]any{"email": argString(args, "email")})
	case "resend_verification":
		res, err = c.request("POST", "/api/v1/resend-verification", map[string]any{"email": argString(args, "email")})
	case "create_mcp_token":
		res, err = c.request("POST", "/api/v1/mcp/tokens", map[string]any{"name": argString(args, "name")})
	case "list_mcp_tokens":
		res, err = c.request("GET", "/api/v1/mcp/tokens", nil)
	case "create_mcp_bot":
		res, err = c.request("POST", "/api/v1/mcp/bots", map[string]any{"username": argString(args, "username"), "kind": argString(args, "kind"), "name": argString(args, "name")})
	case "list_mcp_bots":
		res, err = c.request("GET", "/api/v1/mcp/bots", nil)
	case "get_privacy":
		res, err = c.request("GET", "/api/v1/privacy", nil)
	case "update_privacy":
		body := map[string]any{}
		if v := argString(args, "who_can_message_first"); v != "" {
			body["who_can_message_first"] = v
		}
		if v := argString(args, "who_can_friend_request"); v != "" {
			body["who_can_friend_request"] = v
		}
		if v := argString(args, "who_can_comment"); v != "" {
			body["who_can_comment"] = v
		}
		res, err = c.request("PATCH", "/api/v1/privacy", body)
	case "report_content":
		body := map[string]any{"target_type": argString(args, "target_type"), "reason": argString(args, "reason"), "details": argString(args, "details")}
		if id, ok := argInt64(args, "target_id"); ok {
			body["target_id"] = id
		}
		res, err = c.request("POST", "/api/v1/reports", body)
	case "admin_overview":
		res, err = c.request("GET", "/api/admin/overview", nil)
	case "admin_users":
		res, err = c.request("GET", "/api/admin/users"+queryParams("q", argString(args, "q"), "filter", argString(args, "filter"), "limit", limit(), "offset", offset()), nil)
	case "admin_user_update":
		userID, ok := argInt64(args, "user_id")
		if !ok {
			return "admin_user_update: user_id is required", true
		}
		body := map[string]any{}
		addBool := func(k string) {
			if v, ok := argBool(args, k); ok {
				body[k] = v
			}
		}
		addBool("is_admin")
		addBool("is_moder")
		addBool("is_banned")
		addBool("is_muted")
		addBool("verifica")
		addBool("maxed_verifica")
		addBool("kittee_account")
		if v, ok := argStringPresent(args, "banned_reason"); ok {
			body["banned_reason"] = v
		}
		if v, ok := argStringPresent(args, "muted_reason"); ok {
			body["muted_reason"] = v
		}
		if v, ok := argStringPresent(args, "muted_until"); ok && v != "" {
			body["muted_until"] = v
		}
		if len(body) == 0 {
			return "admin_user_update: at least one field is required", true
		}
		res, err = c.request("PATCH", "/api/admin/users/"+strconv.FormatInt(userID, 10), body)
	case "admin_request_email":
		userID, ok := argInt64(args, "user_id")
		if !ok {
			return "admin_request_email: user_id is required", true
		}
		res, err = c.request("POST", "/api/admin/users/"+strconv.FormatInt(userID, 10)+"/request-email", map[string]any{})
	case "admin_delete_user":
		userID, ok := argInt64(args, "user_id")
		if !ok {
			return "admin_delete_user: user_id is required", true
		}
		res, err = c.request("DELETE", "/api/admin/users/"+strconv.FormatInt(userID, 10), nil)
	case "admin_posts":
		res, err = c.request("GET", "/api/admin/posts"+queryParams("q", argString(args, "q"), "limit", limit(), "offset", offset()), nil)
	case "admin_post_hide":
		postID, ok := argInt64(args, "post_id")
		if !ok {
			return "admin_post_hide: post_id is required", true
		}
		reason := strings.TrimSpace(argString(args, "reason"))
		if reason == "" {
			return "admin_post_hide: reason is required", true
		}
		res, err = c.request("POST", "/api/admin/posts/"+strconv.FormatInt(postID, 10)+"/hide", map[string]any{"reason": reason})
	case "admin_post_unhide":
		postID, ok := argInt64(args, "post_id")
		if !ok {
			return "admin_post_unhide: post_id is required", true
		}
		res, err = c.request("POST", "/api/admin/posts/"+strconv.FormatInt(postID, 10)+"/unhide", map[string]any{})
	case "admin_post_delete":
		postID, ok := argInt64(args, "post_id")
		if !ok {
			return "admin_post_delete: post_id is required", true
		}
		res, err = c.request("DELETE", "/api/admin/posts/"+strconv.FormatInt(postID, 10), nil)
	case "admin_reports":
		res, err = c.request("GET", "/api/admin/reports"+queryParams("status", argString(args, "status"), "limit", limit(), "offset", offset()), nil)
	case "admin_report_update":
		reportID, ok := argInt64(args, "report_id")
		if !ok {
			return "admin_report_update: report_id is required", true
		}
		status := strings.ToLower(argString(args, "status"))
		switch status {
		case "open", "reviewed", "dismissed", "actioned":
		default:
			return "admin_report_update: status must be open, reviewed, dismissed or actioned", true
		}
		res, err = c.request("PATCH", "/api/admin/reports/"+strconv.FormatInt(reportID, 10), map[string]any{"status": status})
	case "admin_comment_delete":
		commentID, ok := argInt64(args, "comment_id")
		if !ok {
			return "admin_comment_delete: comment_id is required", true
		}
		res, err = c.request("DELETE", "/api/admin/comments/"+strconv.FormatInt(commentID, 10), nil)
	case "admin_support_messages":
		res, err = c.request("GET", "/api/admin/support-messages"+queryParams("status", argString(args, "status"), "limit", limit(), "offset", offset()), nil)
	case "admin_support_reply":
		messageID, ok := argInt64(args, "message_id")
		if !ok {
			return "admin_support_reply: message_id is required", true
		}
		bodyText := strings.TrimSpace(argString(args, "body"))
		if bodyText == "" {
			return "admin_support_reply: body is required", true
		}
		res, err = c.request("POST", "/api/admin/support-messages/"+strconv.FormatInt(messageID, 10)+"/reply", map[string]any{"body": bodyText})
	case "admin_support_resolve":
		messageID, ok := argInt64(args, "message_id")
		if !ok {
			return "admin_support_resolve: message_id is required", true
		}
		status := strings.ToLower(argString(args, "status"))
		if status != "resolved" && status != "rejected" {
			return "admin_support_resolve: status must be resolved or rejected", true
		}
		unban, _ := argBool(args, "unban")
		res, err = c.request("POST", "/api/admin/support-messages/"+strconv.FormatInt(messageID, 10)+"/resolve", map[string]any{"status": status, "unban": unban})
	case "admin_create_post":
		bodyText := strings.TrimSpace(argString(args, "body"))
		if bodyText == "" {
			return "admin_create_post: body is required", true
		}
		body := map[string]any{"body": bodyText}
		if ids := argInt64Slice(args, "image_ids"); len(ids) > 0 {
			body["image_ids"] = ids
		}
		if v, ok := argBool(args, "markdown"); ok {
			body["markdown"] = v
		}
		if v, ok := argBool(args, "ai_generated"); ok {
			body["ai_generated"] = v
		}
		res, err = c.request("POST", "/api/admin/posts", body)
	case "admin_post_preview":
		bodyText := strings.TrimSpace(argString(args, "body"))
		if bodyText == "" {
			return "admin_post_preview: body is required", true
		}
		body := map[string]any{"body": bodyText}
		if v, ok := argBool(args, "markdown"); ok {
			body["markdown"] = v
		}
		res, err = c.request("POST", "/api/admin/posts/preview", body)
	case "admin_client_command":
		version := strings.TrimSpace(argString(args, "version"))
		url := strings.TrimSpace(argString(args, "url"))
		if version == "" || url == "" {
			return "admin_client_command: version and url are required", true
		}
		command := strings.TrimSpace(argString(args, "command"))
		if command == "" {
			command = "Client/Update"
		}
		res, err = c.request("POST", "/api/admin/client-commands", map[string]any{
			"command": command,
			"version": version,
			"url":     url,
			"title":   argString(args, "title"),
			"text":    argString(args, "text"),
		})
	default:
		return "unknown tool: " + name, true
	}
	if err != nil {
		return err.Error(), true
	}
	b, _ := json.MarshalIndent(res, "", "  ")
	return string(b), false
}

func mustInt(args map[string]any, key string) int64 {
	n, _ := argInt64(args, key)
	return n
}

func respond(out *bufio.Writer, id json.RawMessage, result any, rerr *rpcError) {
	if len(id) == 0 {
		return
	}
	resp := rpcResponse{JSONRPC: "2.0", ID: id, Result: result, Error: rerr}
	b, _ := json.Marshal(resp)
	out.Write(b)
	out.WriteByte('\n')
	out.Flush()
}

func (c *apiClient) isAdmin() bool {
	res, err := c.request("GET", "/api/v1/me", nil)
	if err != nil {
		return false
	}
	m, ok := res.(map[string]any)
	if !ok {
		return false
	}
	admin, _ := m["is_admin"].(bool)
	return admin
}

func (c *apiClient) availableTools() []toolDef {
	ts := append([]toolDef(nil), tools()...)
	if c.isAdmin() {
		ts = append(ts, adminTools()...)
	}
	return ts
}

// handleRPC executes one JSON-RPC method. notification=true means the request
// has no response (JSON-RPC notification), used by both stdio and HTTP.
func (c *apiClient) handleRPC(req rpcRequest) (result any, rerr *rpcError, notification bool) {
	switch req.Method {
	case "notifications/initialized", "notifications/cancelled":
		return nil, nil, true
	case "initialize":
		return map[string]any{
			"protocolVersion": protocolVersion,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "kitteeplus-mcp", "version": "0.2.0"},
			"instructions":    "Kittee Plus tools: read feed/profiles/chats/notifications and create posts/comments/messages. Posts created with create_post are marked ai_generated. Administrators additionally get admin_* moderation tools.",
		}, nil, false
	case "ping":
		return map[string]any{}, nil, false
	case "tools/list":
		return map[string]any{"tools": c.availableTools()}, nil, false
	case "tools/call":
		var params struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return nil, &rpcError{Code: -32602, Message: "invalid params"}, false
		}
		text, isErr := c.callTool(params.Name, params.Arguments)
		return map[string]any{
			"content": []map[string]any{{"type": "text", "text": text}},
			"isError": isErr,
		}, nil, false
	default:
		return nil, &rpcError{Code: -32601, Message: "method not found: " + req.Method}, false
	}
}

func main() {
	httpAddr := flag.String("http", "", "run Streamable HTTP MCP on this address (e.g. :8080) instead of stdio")
	flag.Parse()

	apiURL := strings.TrimRight(os.Getenv("KITTEEPLUS_API_URL"), "/")
	if apiURL == "" {
		apiURL = "http://127.0.0.1:8494"
	}
	client := &apiClient{
		baseURL: apiURL,
		token:   strings.TrimSpace(os.Getenv("KITTEEPLUS_TOKEN")),
		http:    &http.Client{Timeout: 30 * time.Second},
	}

	if strings.TrimSpace(*httpAddr) != "" {
		srv := &http.Server{
			Addr:              *httpAddr,
			Handler:           newHTTPMCP(client, os.Getenv("MCP_BEARER_TOKEN")),
			ReadHeaderTimeout: 10 * time.Second,
		}
		log.Printf("mcp http listening on %s", *httpAddr)
		log.Fatalf("mcp http: %v", srv.ListenAndServe())
	}

	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	out := bufio.NewWriter(os.Stdout)

	for in.Scan() {
		line := bytes.TrimSpace(in.Bytes())
		if len(line) == 0 {
			continue
		}
		var req rpcRequest
		if err := json.Unmarshal(line, &req); err != nil {
			respond(out, json.RawMessage("null"), nil, &rpcError{Code: -32700, Message: "parse error"})
			continue
		}
		result, rerr, notification := client.handleRPC(req)
		if notification || len(req.ID) == 0 {
			continue
		}
		respond(out, req.ID, result, rerr)
	}
}
