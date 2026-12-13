package openrouter

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestProtectProviderData(t *testing.T) {
	var redirected atomic.Bool
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redirect/chat/completions":
			http.Redirect(w, r, "/sink", http.StatusTemporaryRedirect)
		case "/sink":
			redirected.Store(true)
		case "/error/chat/completions":
			http.Error(w, "private sample", http.StatusUnauthorized)
		case "/large/chat/completions":
			w.Write([]byte(strings.Repeat("x", (4<<20)+1)))
		}
	}))
	defer provider.Close()
	for _, path := range []string{"/redirect", "/error", "/large"} {
		c := NewClient(Config{BaseURL: provider.URL + path, APIKey: "dummy"})
		_, err := c.AnalyzeReceipt(context.Background(), []byte("fake"), "image/jpeg")
		if err == nil || strings.Contains(err.Error(), "private sample") || redirected.Load() {
			t.Fatalf("provider protection failed: %s", path)
		}
	}
}
