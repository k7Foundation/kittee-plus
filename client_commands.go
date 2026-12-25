package main

import (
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

// parseClientShortcode понимает @#@Client/Update и @#@Client/Update?version=..&url=..
func parseClientShortcode(text string) (command, version, link string, ok bool) {
	idx := strings.Index(text, clientUpdateShortcode)
	if idx < 0 {
		return "", "", "", false
	}
	rest := text[idx+len(clientUpdateShortcode):]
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
	if idx := strings.Index(text, clientUpdateShortcode); idx >= 0 {
		after := text[idx+len(clientUpdateShortcode):]
		if cut := strings.IndexAny(after, " \t\r\n"); cut >= 0 {
			after = after[:cut]
		}
		if strings.HasPrefix(after, "?") {
			scCommand, scVersion, scURL, ok := parseClientShortcode(text)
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
			text = text[:idx] + full + text[idx+len(clientUpdateShortcode)+len(after):]
		} else {
			text = text[:idx] + full + text[idx+len(clientUpdateShortcode):]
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
	paramsJSON, _ := json.Marshal(params)

	var actorLogin, actorAvatar string
	var actorAdmin, actorModer, actorVerifica, actorMaxed, actorAccount bool
	if err := s.pool.QueryRow(r.Context(), `
		SELECT ltrim(u.username, '@'), COALESCE(u.avatar_url, '/assets/noavatar.png'),
		       COALESCE(a.is_admin,false), COALESCE(a.is_moder,false), COALESCE(a.verifica,false),
		       COALESCE(a.maxed_verifica,false), COALESCE(a.kittee_account,false)
		FROM users u LEFT JOIN advcusers a ON a.user_id = u.id
		WHERE u.id = $1`, adminID).
		Scan(&actorLogin, &actorAvatar, &actorAdmin, &actorModer, &actorVerifica, &actorMaxed, &actorAccount); err != nil {
		jsonErr(w, http.StatusInternalServerError, "internal", "could not load admin")
		return
	}

	rows, err := s.pool.Query(r.Context(), `
		INSERT INTO notifications (user_id, actor_id, type, template, params, message)
		SELECT u.id, $1, 'client_command', 'client_update', $2::jsonb, $3
		FROM users u LEFT JOIN advcusers a ON a.user_id = u.id
		WHERE u.is_active AND COALESCE(a.is_banned, false) = false AND COALESCE(u.is_bot, false) = false
		RETURNING id, user_id, created_at`, adminID, string(paramsJSON), cmd.Text)
	if err != nil {
		log.Printf("admin client command insert: %v", err)
		jsonErr(w, http.StatusInternalServerError, "internal", "could not create command")
		return
	}
	defer rows.Close()

	count := 0
	var firstID int64
	actorID := adminID
	actorBadges := badgePaths(actorAdmin, actorModer, actorVerifica, actorMaxed, actorAccount)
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
			ActorID: &actorID, ActorLogin: &actorLogin, ActorAvatarURL: &actorAvatar,
			ActorBadges: actorBadges, Message: cmd.Text, CreatedAt: createdAt,
		}
		if payload, err := json.Marshal(n); err == nil {
			s.hub.sendToUser(recipientID, payload)
		}
	}
	if err := rows.Err(); err != nil {
		log.Printf("admin client command rows: %v", err)
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"status":    "ok",
		"id":        firstID,
		"notified":  count,
		"command":   cmd.Command,
		"version":   cmd.Version,
		"url":       cmd.URL,
		"shortcode": cmd.Shortcode,
	})
}
