package httpapi

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"back-fijos/internal/firebaseaccess"
	"back-fijos/internal/imgopt"
	"golang.org/x/time/rate"
)

type keyAccess struct{ *stubAccess }

func (a keyAccess) VerifyKey(context.Context, string) (firebaseaccess.Caller, error) {
	return firebaseaccess.Caller{UID: "firebase-user", KeyID: "key"}, nil
}

func TestAccessPolicy(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	access := keyAccess{&stubAccess{}}
	h := NewHandler(nil, access, imgopt.New(imgopt.Options{}), logger, 1024, "test")
	router := NewRouter(h, RouterOptions{Logger: logger, MaxConcurrentRequests: 1, AllowedUIDs: map[string]bool{"private": true}})
	for _, tc := range []struct {
		path, auth string
		want       int
	}{
		{"keys", "Bearer valid-token", 403}, {"analyze", "Bearer valid-token", 403},
		{"analyze-and-save", "Bearer ff_test", 403}, {"keys", "Bearer ff_test", 401},
		{"analyze", "Bearer ff_test", 401}, {"analyze", "", 401},
	} {
		r := httptest.NewRequest("POST", "/api/v1/receipts/"+tc.path, nil)
		r.Header.Set("Authorization", tc.auth)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != tc.want || access.reservedFor != "" {
			t.Fatalf("%s: %d", tc.path, w.Code)
		}
	}
	h.allowedUIDs = map[string]bool{"firebase-user": true}
	r := httptest.NewRequest("POST", "/api/v1/receipts/analyze", nil)
	r.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, r)
	if w.Code != 415 {
		t.Fatalf("expected authorized request to reach input validation, got %d", w.Code)
	}
}

func TestKeyRequestValidation(t *testing.T) {
	h := NewHandler(nil, &stubAccess{}, nil, nil, 1024, "test")
	for _, body := range []string{`{"name":"x"}{}`, `{"name":"x\n"}`, `{"name":"x"}` + strings.Repeat(" ", 1100), `{"name":"   "}`} {
		r := httptest.NewRequest("POST", "/api/v1/receipts/keys", strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer valid-token")
		w := httptest.NewRecorder()
		h.Keys(w, r)
		if w.Code != 400 {
			t.Errorf("malformed key request returned %d", w.Code)
		}
	}
	r := httptest.NewRequest("GET", "/api/v1/receipts/keys", nil)
	r.Header.Add("Authorization", "Bearer valid-token")
	r.Header.Add("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()
	h.Keys(w, r)
	if w.Code != 401 {
		t.Fatalf("ambiguous credentials returned %d", w.Code)
	}
}

func TestUploadLimitsWithoutContentLength(t *testing.T) {
	h := NewHandler(nil, nil, nil, nil, 128, "test")
	for _, tc := range []struct {
		name              string
		size, files, want int
	}{
		{"exact", 128, 1, 200}, {"oversize", 129, 1, 413}, {"empty", 0, 1, 400}, {"multiple", 10, 2, 400}, {"missing", 10, 0, 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			form := multipart.NewWriter(&buf)
			form.WriteField("metadata", "optional")
			for i := 0; i < tc.files; i++ {
				part, _ := form.CreateFormFile("file", "photo.jpg")
				part.Write(bytes.Repeat([]byte{1}, tc.size))
			}
			form.Close()
			r := httptest.NewRequest("POST", "/", &buf)
			r.ContentLength = -1
			r.Header.Set("Content-Type", form.FormDataContentType())
			w := httptest.NewRecorder()
			data, ok := h.readImage(w, r)
			if w.Code != tc.want || ok != (tc.want == 200) || ok && len(data) != tc.size {
				t.Fatalf("status %d, size %d", w.Code, len(data))
			}
		})
	}
}

func TestRequestPrivacyAndRateLimit(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /keys/{id}", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })
	router := withRequestID(withLogging(logger, withCORS("https://web.example", withRateLimit(rate.NewLimiter(0, 1), mux))))
	for _, tc := range []struct {
		method, path string
		status       int
	}{
		{"GET", "/keys/private-value", 204}, {"GET", "/keys/test", 429}, {"OPTIONS", "/keys/test", 204}, {"GET", "/health", 200},
	} {
		r := httptest.NewRequest(tc.method, tc.path, nil)
		r.Header.Set("Origin", "https://web.example")
		r.Header.Set("X-Request-ID", "ff_private-value")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != tc.status || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("X-Content-Type-Options") != "nosniff" || w.Header().Get("Access-Control-Allow-Origin") != "https://web.example" {
			t.Fatalf("unexpected response %d %v", w.Code, w.Header())
		}
		if strings.Contains(logs.String(), "private-value") || strings.Contains(logs.String(), r.RemoteAddr) {
			t.Fatal("private request values in logs")
		}
	}
}
