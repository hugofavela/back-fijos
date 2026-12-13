package httpapi

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"back-fijos/internal/firebaseaccess"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type scriptedVerification struct {
	*stubAccess
	results []error
	calls   int
}

func (a *scriptedVerification) VerifyKey(ctx context.Context, token string) (firebaseaccess.Caller, error) {
	err := a.results[a.calls]
	a.calls++
	if err != nil {
		return firebaseaccess.Caller{}, err
	}
	return firebaseaccess.Caller{UID: "demo-user", KeyID: "demo-key"}, nil
}

func TestShortcutVerification(t *testing.T) {
	outage := status.Error(codes.Unavailable, "sensitive detail")
	for _, tc := range []struct {
		name    string
		results []error
		want    int
	}{
		{"temporary outage", []error{outage, nil}, 415},
		{"timeout", []error{context.DeadlineExceeded, nil}, 415},
		{"outage", []error{outage, outage}, 503},
		{"denied", []error{status.Error(codes.PermissionDenied, "sensitive detail")}, 503},
		{"revoked", []error{firebaseaccess.ErrKey}, 401},
		{"revoked during retry", []error{outage, firebaseaccess.ErrKey}, 401},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var log bytes.Buffer
			logger := slog.New(slog.NewJSONHandler(&log, nil))
			access := &scriptedVerification{stubAccess: &stubAccess{}, results: tc.results}
			h := NewHandler(nil, access, nil, logger, 1024, "test")
			router := NewRouter(h, RouterOptions{Logger: logger, MaxConcurrentRequests: 1})
			// No image, so successful authentication stops at media type validation.
			req := httptest.NewRequest(http.MethodPost, "/api/v1/receipts/analyze-and-save", nil)
			req.Header.Set("Authorization", "Bearer ff_private-example")
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if (w.Header().Get("WWW-Authenticate") == "Bearer") != (tc.want == http.StatusUnauthorized) {
				t.Fatalf("unexpected authentication challenge for %d", w.Code)
			}
			if w.Code != tc.want || access.calls != len(tc.results) || access.reservedFor != "" {
				t.Fatalf("status=%d calls=%d", w.Code, access.calls)
			}
			combined := log.String() + w.Body.String()
			if strings.Contains(combined, "sensitive detail") || strings.Contains(combined, "ff_private-example") {
				t.Fatal("sensitive data leaked")
			}
			if w.Code == 503 && (!strings.Contains(w.Body.String(), "auth_unavailable") || !strings.Contains(log.String(), "access verification failed") || !strings.Contains(w.Body.String(), "Ref. "+w.Header().Get("X-Request-ID"))) {
				t.Fatal("missing diagnostic reference")
			}
		})
	}
}
