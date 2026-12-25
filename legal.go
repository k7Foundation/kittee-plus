package main

import (
	_ "embed"
	"net/http"
)

//go:embed PRIVACY.md
var privacyPolicyMarkdown string

//go:embed TERMS.md
var termsOfUseMarkdown string

const legalUpdatedAt = "2026-12-25"

type legalDocument struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Format    string `json:"format"`
	UpdatedAt string `json:"updated_at"`
	URL       string `json:"url"`
	Content   string `json:"content,omitempty"`
}

func legalDocuments() map[string]legalDocument {
	return map[string]legalDocument{
		"privacy": {
			ID:        "privacy",
			Title:     "Политика конфиденциальности",
			Format:    "markdown",
			UpdatedAt: legalUpdatedAt,
			URL:       "/api/v1/legal/privacy",
			Content:   privacyPolicyMarkdown,
		},
		"terms": {
			ID:        "terms",
			Title:     "Условия использования",
			Format:    "markdown",
			UpdatedAt: legalUpdatedAt,
			URL:       "/api/v1/legal/terms",
			Content:   termsOfUseMarkdown,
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
