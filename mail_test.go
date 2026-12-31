package main

import (
	"strings"
	"testing"
)

func TestVerificationMailContent(t *testing.T) {
	const code = "012345"
	body := verificationEmailBody(code, "https://example.test/verify", "user@example.com", "tok123")
	for _, want := range []string{
		code,
		"Код подтверждения: " + code,
		"https://example.test/verify?token=tok123",
		"kitteeplus://verify?token=tok123&code=012345&email=user%40example.com",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q in email body:\n%s", want, body)
		}
	}
	if strings.Contains(body, "Перейдите по ссылке") {
		t.Errorf("old link-only body:\n%s", body)
	}
}