package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const clientUpdateShortcode = "@#@Client/Update"

// Только явные команды: клиент не должен исполнять произвольный код/ссылки
// из произвольного текста. Список можно расширять, когда появятся новые сценарии.
var allowedClientCommands = map[string]bool{
	"Client/Update": true,
}

type adminClientCommandRequest struct {
	Command string `json:"command"`
	Version string `json:"version"`
	URL     string `json:"url"`
	Title   string `json:"title"`
	Text    string `json:"text"`
}

type adminClientCommand struct {
	Command   string
	Version   string
	URL       string
	Title     string
	Text      string
	Shortcode string
}

func buildClientShortcode(command, version, link string) string {
	if command != "Client/Update" {
		return clientUpdateShortcode
	}
	values := url.Values{}
	if version != "" {
		values.Set("version", version)
	}
	if link != "" {
		values.Set("url", link)
	}
	if len(values) == 0 {
		return clientUpdateShortcode
	}
	return clientUpdateShortcode + "?" + values.Encode()
}

// parseClientShortcodeToken разбирает уже вырезанный шорткод. Команда
// распознаётся без учёта регистра: @#@client/update и @#@Client/Update —
// одно и то же.
func parseClientShortcodeToken(token string) (command, version, link string, ok bool) {
	token = strings.TrimSpace(token)
	marker := strings.ToLower(clientUpdateShortcode)
	if !strings.HasPrefix(strings.ToLower(token), marker) {
		return "", "", "", false
	}
	rest := token[len(clientUpdateShortcode):]
	if cut := strings.IndexAny(rest, " \t\r\n"); cut >= 0 {
		rest = rest[:cut]
	}
	command = "Client/Update"
	if rest == "" || rest == "?" {
		return command, "", "", true
	}
	if !strings.HasPrefix(rest, "?") {
		return "", "", "", false
	}
	values, err := url.ParseQuery(rest[1:])
	if err != nil {
		return "", "", "", false
	}
	return command, values.Get("version"), values.Get("url"), true
}

// parseClientShortcode понимает @#@Client/Update и @#@Client/Update?version=..&url=..
// Поиск регистронезависимый.
func parseClientShortcode(text string) (command, version, link string, ok bool) {
	marker := strings.ToLower(clientUpdateShortcode)
	idx := strings.Index(strings.ToLower(text), marker)
	if idx < 0 {
		return "", "", "", false
	}
	end := idx + len(clientUpdateShortcode)
	rest := text[end:]
	if cut := strings.IndexAny(rest, " \t\r\n"); cut >= 0 {
		end += cut
	}
	return parseClientShortcodeToken(text[idx:end])
}

func normalizeAdminClientCommand(req adminClientCommandRequest) (adminClientCommand, string) {
	command := strings.TrimSpace(req.Command)
	if command == "" {
		command = "Client/Update"
	}
	if !allowedClientCommands[command] {
		return adminClientCommand{}, "invalid_client_command"
	}
	version := strings.TrimSpace(req.Version)
	link := strings.TrimSpace(req.URL)
	title := strings.TrimSpace(req.Title)
	text := strings.TrimSpace(req.Text)
	if len(version) > 64 {
		return adminClientCommand{}, "invalid_version"
	}
	if len(link) > 1000 {
		return adminClientCommand{}, "invalid_url"
	}
	if link != "" && !strings.HasPrefix(link, "http://") && !strings.HasPrefix(link, "https://") {
		return adminClientCommand{}, "invalid_url"
	}
	if len(title) > 200 {
		return adminClientCommand{}, "invalid_title"
	}
	if len(text) > 5000 {
		return adminClientCommand{}, "invalid_text"
	}

	full := buildClientShortcode(command, version, link)
	lowerText := strings.ToLower(text)
	marker := strings.ToLower(clientUpdateShortcode)
	if idx := strings.Index(lowerText, marker); idx >= 0 {
		end := idx + len(clientUpdateShortcode)
		after := text[end:]
		if cut := strings.IndexAny(after, " \t\r\n"); cut >= 0 {
			after = after[:cut]
		}
		if strings.HasPrefix(after, "?") {
			token := text[idx : end+len(after)]
			scCommand, scVersion, scURL, ok := parseClientShortcodeToken(token)
			if !ok {
				return adminClientCommand{}, "invalid_shortcode"
			}
			if scCommand != command {
				return adminClientCommand{}, "client_command_mismatch"
			}
			if scVersion != "" {
				version = scVersion
			}
			if scURL != "" {
				link = scURL
			}
			full = buildClientShortcode(command, version, link)
			text = text[:idx] + full + text[end+len(after):]
		} else {
			text = text[:idx] + full + text[end:]
		}
	} else {
		if text == "" {
			text = "Доступно обновление клиента"
		}
		text = strings.TrimSpace(text + "\n\n" + full)
	}
	return adminClientCommand{
		Command: command, Version: version, URL: link, Title: title,
		Text: text, Shortcode: full,
	}, ""
}

// parseClientUpdateFromText ищет валидный @#@Client/Update в произвольном тексте.
func parseClientUpdateFromText(text string) (version, link string, ok bool) {
	_, version, link, ok = parseClientShortcode(text)
	return version, link, ok
}

// clientUpdateForPost возвращает параметры команды, если в посте есть валидный
// шорткод @#@Client/Update (регистр не важен). Пост не меняется: шорткод
// рендерится как кнопка в body_html, а параметры отдаются в client_command.
func clientUpdateForPost(body string) (map[string]string, bool) {
	version, link, ok := parseClientUpdateFromText(body)
	if !ok {
		return nil, false
	}
	return map[string]string{
		"command":   "Client/Update",
		"version":   version,
		"url":       link,
		"title":     "",
		"shortcode": buildClientShortcode("Client/Update", version, link),
	}, true
}

func (s *server) broadcastClientCommand(ctx context.Context, actorID int64, params map[string]string, message string) (int64, int64, error) {
	paramsJSON, _ := json.Marshal(params)

	var actorLogin, actorAvatar string
	var actorAdmin, actorModer, actorVerifica, actorMaxed, actorAccount bool
	if err := s.pool.QueryRow(ctx, `
		SELECT ltrim(u.username, '@'), COALESCE(u.avatar_url, '/assets/noavatar.png'),
		       COALESCE(a.is_admin,false), COALESCE(a.is_moder,false), COALESCE(a.verifica,false),
		       COALESCE(a.maxed_verifica,false), COALESCE(a.kittee_account,false)
		FROM users u LEFT JOIN advcusers a ON a.user_id = u.id
		WHERE u.id = $1`, actorID).
		Scan(&actorLogin, &actorAvatar, &actorAdmin, &actorModer, &actorVerifica, &actorMaxed, &actorAccount); err != nil {
		return 0, 0, err
	}
	actorBadges := badgePaths(actorAdmin, actorModer, actorVerifica, actorMaxed, actorAccount)
	actorIDPtr := actorID

	rows, err := s.pool.Query(ctx, `
		INSERT INTO notifications (user_id, actor_id, type, template, params, message)
		SELECT u.id, $1, 'client_command', 'client_update', $2::jsonb, $3
		FROM users u LEFT JOIN advcusers a ON a.user_id = u.id
		WHERE u.is_active AND COALESCE(a.is_banned, false) = false AND COALESCE(u.is_bot, false) = false
		RETURNING id, user_id, created_at`, actorID, string(paramsJSON), message)
	if err != nil {
		return 0, 0, err
	}
	defer rows.Close()

	count := int64(0)
	var firstID int64
	for rows.Next() {
		var nID, recipientID int64
		var createdAt time.Time
		if err := rows.Scan(&nID, &recipientID, &createdAt); err != nil {
			continue
		}
		if count == 0 {
			firstID = nID
		}
		count++
		if s.hub == nil {
			continue
		}
		n := Notification{
			ID: nID, Type: "client_command", Template: "client_update", Params: params,
			ActorID: &actorIDPtr, ActorLogin: &actorLogin, ActorAvatarURL: &actorAvatar,
			ActorBadges: actorBadges, Message: message, CreatedAt: createdAt,
		}
		if payload, err := json.Marshal(n); err == nil {
			s.hub.sendToUser(recipientID, payload)
		}
	}
	if err := rows.Err(); err != nil {
		return firstID, count, err
	}
	return firstID, count, nil
}

func (s *server) handleAdminClientCommand(w http.ResponseWriter, r *http.Request) {
	adminID := r.Context().Value(userIDKey).(int64)
	var req adminClientCommandRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonErr(w, http.StatusBadRequest, "bad_request", "invalid JSON body")
		return
	}
	cmd, code := normalizeAdminClientCommand(req)
	if code != "" {
		jsonErr(w, http.StatusBadRequest, code, "invalid client command")
		return
	}

	params := map[string]string{
		"command":   cmd.Command,
		"version":   cmd.Version,
		"url":       cmd.URL,
		"title":     cmd.Title,
		"shortcode": cmd.Shortcode,
	}
	firstID, notified, err := s.broadcastClientCommand(r.Context(), adminID, params, cmd.Text)
	if err != nil {
		log.Printf("admin client command broadcast: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not create command")
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"status":    "ok",
		"id":        firstID,
		"notified":  notified,
		"command":   cmd.Command,
		"version":   cmd.Version,
		"url":       cmd.URL,
		"shortcode": cmd.Shortcode,
	})
}
