package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const clientUpdateShortcode = "@#@Client/Update"

// Только явные команды: клиент не должен исполнять произвольный код/ссылки
// из произвольного текста. Список можно расширять, когда появятся новые сценарии.
var allowedClientCommands = map[string]bool{
	"Client/Update": true,
}

// Команды, которые рендерер умеет превращать в кнопку. Админ-рассылка
// использует allowedClientCommands; это намеренно разные списки.
var renderableClientCommands = map[string]bool{
	"Client/Update": true,
}

// ClientCommandInfo описывает найденный в посте @#@-шорткод: поддерживается
// ли он текущим рендерингом и какие параметры он несёт.
type ClientCommandInfo struct {
	Command   string `json:"command"`
	Supported bool   `json:"supported"`
	Version   string `json:"version,omitempty"`
	URL       string `json:"url,omitempty"`
	Shortcode string `json:"shortcode"`
}

// clientCommandTokenRe находит @#@command[?query]. Команда — буквы, цифры,
// _ / -, поэтому хвостовые знаки препинания не попадают в команду.
var clientCommandTokenRe = regexp.MustCompile(`@#@([A-Za-z0-9_/-]+)(\?[^\s<]*)?`)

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
	if command == "" {
		command = "Client/Update"
	}
	values := url.Values{}
	if version != "" {
		values.Set("version", version)
	}
	if link != "" {
		values.Set("url", link)
	}
	base := "@#@"
	if len(values) == 0 {
		return base + command
	}
	return base + command + "?" + values.Encode()
}

// parseClientCommandToken разбирает любой @#@command[?query]. Команда
// нормализуется к Client/Update без учёта регистра; параметры version/url
// читаются для любой команды, но поддерживаемыми считаются только из
// allowedClientCommands.
func parseClientCommandToken(token string) (command, version, link string, ok bool) {
	token = strings.TrimSpace(token)
	if !strings.HasPrefix(token, "@#@") {
		return "", "", "", false
	}
	rest := token[3:]
	if cut := strings.IndexAny(rest, " \t\r\n"); cut >= 0 {
		rest = rest[:cut]
	}
	if rest == "" {
		return "", "", "", false
	}
	q := strings.Index(rest, "?")
	var commandPart, query string
	if q >= 0 {
		commandPart, query = rest[:q], rest[q+1:]
	} else {
		commandPart, query = rest, ""
	}
	commandPart = strings.TrimSpace(commandPart)
	if commandPart == "" {
		return "", "", "", false
	}
	command = commandPart
	if strings.EqualFold(command, "Client/Update") {
		command = "Client/Update"
	}
	if query != "" {
		values, err := url.ParseQuery(query)
		if err != nil {
			return "", "", "", false
		}
		version = values.Get("version")
		link = values.Get("url")
	}
	return command, version, link, true
}

func isSupportedClientCommand(command string) bool {
	for supported := range renderableClientCommands {
		if strings.EqualFold(command, supported) {
			return true
		}
	}
	return false
}

// parseClientShortcode ищет поддерживаемый @#@Client/Update (регистр не важен).
func parseClientShortcode(text string) (command, version, link string, ok bool) {
	for _, token := range clientCommandTokenRe.FindAllString(text, -1) {
		command, version, link, ok = parseClientCommandToken(token)
		if ok && isSupportedClientCommand(command) {
			return command, version, link, true
		}
	}
	return "", "", "", false
}

// parseClientShortcodeToken — обёртка для админ-команды: только поддерживаемые.
func parseClientShortcodeToken(token string) (command, version, link string, ok bool) {
	command, version, link, ok = parseClientCommandToken(token)
	if !ok || !isSupportedClientCommand(command) {
		return "", "", "", false
	}
	return command, version, link, true
}

// clientCommandsForPost возвращает все @#@-команды в посте, включая
// неподдерживаемые рендерингом.
func clientCommandsForPost(body string) []ClientCommandInfo {
	matches := clientCommandTokenRe.FindAllString(body, -1)
	if len(matches) == 0 {
		return nil
	}
	out := make([]ClientCommandInfo, 0, len(matches))
	seen := make(map[string]bool, len(matches))
	for _, token := range matches {
		if seen[token] {
			continue
		}
		seen[token] = true
		command, version, link, ok := parseClientCommandToken(token)
		if !ok {
			continue
		}
		out = append(out, ClientCommandInfo{
			Command: command, Supported: isSupportedClientCommand(command),
			Version: version, URL: link, Shortcode: token,
		})
	}
	return out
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

// clientUpdateForPost возвращает первую поддерживаемую команду из поста.
// Неподдерживаемые шорткоды остаются для clientCommandsForPost/рендера.
func clientUpdateForPost(body string) (map[string]string, bool) {
	for _, info := range clientCommandsForPost(body) {
		if !info.Supported {
			continue
		}
		return map[string]string{
			"command":   info.Command,
			"version":   info.Version,
			"url":       info.URL,
			"title":     "",
			"shortcode": buildClientShortcode(info.Command, info.Version, info.URL),
		}, true
	}
	return nil, false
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
