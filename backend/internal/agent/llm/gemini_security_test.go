package llm

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGeminiClientSendsKeyInHeaderNotURL(t *testing.T) {
	const testKey = "super-secret-gemini-key"
	var gotPath, gotQuery, gotHeader string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotQuery = r.URL.RawQuery
		gotHeader = r.Header.Get("x-goog-api-key")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"ok"}]}}]}`))
	}))
	defer srv.Close()

	c := NewGeminiClient(GeminiConfig{
		APIKey:  testKey,
		BaseURL: srv.URL + "/v1beta",
		Model:   "gemini-2.5-flash",
	})
	resp, err := c.SimpleChat(context.Background(), "sys", "hello")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp != "ok" {
		t.Fatalf("expected ok, got %q", resp)
	}
	if strings.Contains(gotQuery, testKey) || strings.Contains(gotQuery, "key=") {
		t.Fatalf("API key must NOT appear in URL query string, got %q", gotQuery)
	}
	if gotHeader != testKey {
		t.Fatalf("expected x-goog-api-key header=%q, got %q (path=%s)", testKey, gotHeader, gotPath)
	}
}
