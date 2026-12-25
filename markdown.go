package main

import (
	"bytes"
	"html"
	"regexp"
	"sort"
	"strings"

	"github.com/microcosm-cc/bluemonday"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
)

var postMarkdownRenderer = goldmark.New(
	goldmark.WithExtensions(extension.GFM),
)

// UGCPolicy безопасная для пользовательского контента: сохраняет разметку
// Markdown, но выкидывает script/style/inline handlers и опасные схемы URL.
var postHTMLPolicy = bluemonday.UGCPolicy()

// Сохраняем язык кода и чекбоксы задач: они часть Markdown, а не исполняемый HTML.
func init() {
	postHTMLPolicy.AllowAttrs("class").OnElements("pre", "code")
	postHTMLPolicy.AllowAttrs("type", "checked", "disabled").OnElements("input")
}

var codeBlockRes = []*regexp.Regexp{
	regexp.MustCompile(`(?is)<pre\b[^>]*>.*?</pre>`),
	regexp.MustCompile(`(?is)<code\b[^>]*>.*?</code>`),
}

// renderCommandButton превращает @#@-шорткод в кнопку. Поддерживаемые
// команды — синие, неизвестные — серые с пометкой "Не поддерживаемая":
// их обработает только кастомный клиент или официальный, если он умеет.
func renderCommandButton(token string) string {
	command, version, link, ok := parseClientCommandToken(token)
	if !ok {
		return ""
	}
	shortcodeAttr := ` data-shortcode="` + html.EscapeString(token) + `"`

	if isSupportedClientCommand(command) {
		attrs := ` class="client-update-button" data-client-update-command="` + html.EscapeString(command) + `"` + shortcodeAttr
		if version != "" {
			attrs += ` data-version="` + html.EscapeString(version) + `"`
		}
		if link != "" {
			attrs += ` data-url="` + html.EscapeString(link) + `"`
		}
		label := "Проверить обновления"
		if link != "" {
			label = "Обновить клиент"
		}
		return `<button type="button"` + attrs + `>` + label + `</button>`
	}

	title := "Команда " + command + " не поддерживается этим клиентом. Её обработает только кастомный клиент или официальный, если он поддерживает."
	attrs := ` class="client-update-button client-update-button--unsupported" data-command="` + html.EscapeString(command) + `"` + shortcodeAttr
	attrs += ` data-unsupported="true" data-handled-by="custom-or-official"`
	return `<button type="button" disabled aria-disabled="true" title="` + html.EscapeString(title) + `"` + attrs + `>Не поддерживаемая</button>`
}

func replaceClientShortcodes(segment string) string {
	return clientCommandTokenRe.ReplaceAllStringFunc(segment, func(match string) string {
		token := html.UnescapeString(match)
		button := renderCommandButton(token)
		if button == "" {
			return match
		}
		return button
	})
}

func replaceClientShortcodesOutsideCode(doc string) string {
	type span struct{ start, end int }
	var spans []span
	for _, re := range codeBlockRes {
		for _, loc := range re.FindAllStringIndex(doc, -1) {
			spans = append(spans, span{loc[0], loc[1]})
		}
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i].start < spans[j].start })

	var b strings.Builder
	last := 0
	for _, sp := range spans {
		if sp.start < last {
			continue
		}
		b.WriteString(replaceClientShortcodes(doc[last:sp.start]))
		b.WriteString(doc[sp.start:sp.end])
		last = sp.end
	}
	b.WriteString(replaceClientShortcodes(doc[last:]))
	return b.String()
}

// RenderMarkdown превращает Markdown поста в безопасный HTML. Raw HTML из
// источника не исполняется: goldmark по умолчанию его экранирует, результат
// дополнительно прогоняется через bluemonday.
func RenderMarkdown(body string) string {
	body = strings.TrimSpace(body)
	if body == "" {
		return ""
	}
	var buf bytes.Buffer
	if err := postMarkdownRenderer.Convert([]byte(body), &buf); err != nil {
		return "<p>" + html.EscapeString(body) + "</p>"
	}
	return replaceClientShortcodesOutsideCode(postHTMLPolicy.Sanitize(buf.String()))
}

// renderPlainText используется, когда в посте отключён Markdown: текст
// показывается как есть, без разметки, но переносы строк сохраняются.
func renderPlainText(body string) string {
	body = strings.TrimSpace(body)
	if body == "" {
		return ""
	}
	escaped := html.EscapeString(strings.ReplaceAll(body, "\r\n", "\n"))
	escaped = strings.ReplaceAll(escaped, "\n", "<br>")
	htmlDoc := postHTMLPolicy.Sanitize("<p>" + escaped + "</p>")
	return replaceClientShortcodesOutsideCode(htmlDoc)
}

func renderPostBody(body string, markdownEnabled bool) string {
	if markdownEnabled {
		return RenderMarkdown(body)
	}
	return renderPlainText(body)
}
