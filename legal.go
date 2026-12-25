package main

import (
	_ "embed"
	"net/http"
	"os"
	"strings"
)

// Для нового инстанса без собственных документов отдаём шаблоны-заглушки.
//
//go:embed privacy.example.md
var privacyExampleMarkdown string

//go:embed terms.example.md
var termsExampleMarkdown string

const legalUpdatedAt = "2026-12-25"

type legalDocument struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Format    string `json:"format"`
	UpdatedAt string `json:"updated_at"`
	URL       string `json:"url"`
	Content   string `json:"content,omitempty"`
}

// readLegalFile берёт текст из локального файла инстанса (privacy.md / PRIVACY.md),
// который не хранится в Git, и откатывается на пример, если файла нет.
func readLegalFile(candidates []string, fallback string) string {
	for _, name := range candidates {
		if b, err := os.ReadFile(name); err == nil && strings.TrimSpace(string(b)) != "" {
			return string(b)
		}
	}
	return fallback
}

func legalDocuments() map[string]legalDocument {
	return map[string]legalDocument{
		"privacy": {
			ID:        "privacy",
			Title:     "Политика конфиденциальности",
			Format:    "markdown",
			UpdatedAt: legalUpdatedAt,
			URL:       "/api/v1/legal/privacy",
			Content:   readLegalFile([]string{"privacy.md", "PRIVACY.md"}, privacyExampleMarkdown),
		},
		"terms": {
			ID:        "terms",
			Title:     "Условия использования",
			Format:    "markdown",
			UpdatedAt: legalUpdatedAt,
			URL:       "/api/v1/legal/terms",
			Content:   readLegalFile([]string{"terms.md", "TERMS.md"}, termsExampleMarkdown),
		},
	}
}

func (s *server) handleLegal(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		jsonErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
		return
	}
	docs := legalDocuments()
	writeJSON(w, http.StatusOK, map[string]any{
		"privacy": map[string]any{
			"title":      docs["privacy"].Title,
			"url":        docs["privacy"].URL,
			"updated_at": docs["privacy"].UpdatedAt,
		},
		"terms": map[string]any{
			"title":      docs["terms"].Title,
			"url":        docs["terms"].URL,
			"updated_at": docs["terms"].UpdatedAt,
		},
	})
}

func (s *server) handleLegalDocument(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		jsonErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
		return
	}
	id := r.PathValue("doc")
	doc, ok := legalDocuments()[id]
	if !ok {
		jsonErr(w, http.StatusNotFound, "not_found", "legal document not found")
		return
	}
	if r.URL.Query().Get("format") == "markdown" || r.URL.Query().Get("format") == "md" {
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(doc.Content))
		return
	}
	writeJSON(w, http.StatusOK, doc)
}
