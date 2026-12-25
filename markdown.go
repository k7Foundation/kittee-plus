package main

import (
	"bytes"
	"html"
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
	return postHTMLPolicy.Sanitize(buf.String())
}
