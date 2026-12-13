package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"back-fijos/internal/imgopt"
	"back-fijos/internal/openrouter"
	"back-fijos/internal/receipt"
)

type stubAccess struct {
	IntegrationStore
	limitReached bool
	unavailable  bool
	reservedFor  string
}

func (a *stubAccess) Verify(_ context.Context, token string) (string, error) {
	if token == "valid-token" {
		return "firebase-user", nil
	}
	return "", nil
}

func (a *stubAccess) Reserve(_ context.Context, uid string) (bool, error) {
	a.reservedFor = uid
	if a.unavailable {
		return false, errors.New("firestore unavailable")
	}
	return !a.limitReached, nil
}

type stubAnalyzer struct {
	fn func(ctx context.Context, imageBytes []byte, mimeType string) (*openrouter.AnalyzeResult, error)
}

func (s *stubAnalyzer) AnalyzeReceipt(ctx context.Context, imageBytes []byte, mimeType string) (*openrouter.AnalyzeResult, error) {
	return s.fn(ctx, imageBytes, mimeType)
}

func makeMultipartRequest(t *testing.T, fieldName, fileName string, content []byte) *http.Request {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile(fieldName, fileName)
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatalf("write part: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close writer: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/receipts/analyze", &body)
	req.Header.Set("Authorization", "Bearer valid-token")
	req.Header.Set("Content-Type", writer.FormDataContentType())
	return req
}

func makeSmallPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 120, 180))
	for y := 0; y < 180; y++ {
		for x := 0; x < 120; x++ {
			img.Set(x, y, color.RGBA{R: 250, G: 250, B: 250, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func TestAnalyzeReceiptSuccess(t *testing.T) {
	total := 42.50
	store := "Coffee Lab"
	stub := &stubAnalyzer{
		fn: func(ctx context.Context, imageBytes []byte, mimeType string) (*openrouter.AnalyzeResult, error) {
			if mimeType != "image/jpeg" {
				t.Errorf("expected optimized image/jpeg, got %s", mimeType)
			}
			r := &receipt.Receipt{
				IsReceipt:    true,
				DocumentType: "receipt",
				Category:     "cafe",
				Merchant:     receipt.Merchant{Name: &store},
				Items:        []receipt.LineItem{{Name: "Flat White", Quantity: 1, TotalPrice: &total}},
				Totals:       receipt.Totals{Total: &total},
				Confidence:   receipt.Confidence{Overall: 0.99, ImageQuality: "high"},
			}
			r.ComputeValidation()
			return &openrouter.AnalyzeResult{
				Receipt: r,
				Model:   "openai/gpt-6-luna",
				Usage:   &openrouter.Usage{PromptTokens: 200, CompletionTokens: 100, TotalTokens: 300},
			}, nil
		},
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	access := &stubAccess{}
	h := NewHandler(stub, access, imgopt.New(imgopt.Options{MaxDimension: 1600, JPEGQuality: 82}), logger, 2<<20, "openai/gpt-6-luna")
	router := NewRouter(h, RouterOptions{Logger: logger, CORSAllowedOrigins: "*", MaxConcurrentRequests: 4})

	req := makeMultipartRequest(t, "image", "ticket.png", makeSmallPNG(t))
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rr.Code, rr.Body.String())
	}

	if access.reservedFor != "firebase-user" {
		t.Fatalf("wrong quota owner: %q", access.reservedFor)
	}
	var resp AnalyzeResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.Receipt == nil || !resp.Receipt.IsReceipt {
		t.Fatalf("expected valid receipt: %+v", resp)
	}
	if resp.Metadata.Model != "openai/gpt-6-luna" {
		t.Fatalf("unexpected model: %s", resp.Metadata.Model)
	}
	if resp.Metadata.Image.OutputFormat != "image/jpeg" {
		t.Fatalf("expected jpeg output format, got %s", resp.Metadata.Image.OutputFormat)
	}
}

func TestAnalyzeReceiptRejectsOversizedFile(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := NewHandler(&stubAnalyzer{}, &stubAccess{}, imgopt.New(imgopt.Options{}), logger, 1024, "openai/gpt-6-luna")
	router := NewRouter(h, RouterOptions{Logger: logger, CORSAllowedOrigins: "*", MaxConcurrentRequests: 4})

	oversized := bytes.Repeat([]byte{0xFF}, 2048)
	req := makeMultipartRequest(t, "image", "big.jpg", oversized)
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)

	if rr.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413, got %d: %s", rr.Code, rr.Body.String())
	}
}

func TestAnalyzeReceiptRejectsNonImage(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := NewHandler(&stubAnalyzer{}, &stubAccess{}, imgopt.New(imgopt.Options{}), logger, 2<<20, "openai/gpt-6-luna")
	router := NewRouter(h, RouterOptions{Logger: logger, CORSAllowedOrigins: "*", MaxConcurrentRequests: 4})

	req := makeMultipartRequest(t, "image", "doc.pdf", []byte("%PDF-1.7 fake pdf content"))
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)

	if rr.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("expected 415, got %d: %s", rr.Code, rr.Body.String())
	}
}

func TestAccessRequiredBeforeAnalysis(t *testing.T) {
	for _, tc := range []struct {
		name, authorization string
		access              stubAccess
		status              int
	}{
		{"missing", "", stubAccess{}, 401},
		{"invalid", "Bearer bad", stubAccess{}, 401},
		{"wrong scheme", "Basic valid-token", stubAccess{}, 401},
		{"over quota", "Bearer valid-token", stubAccess{limitReached: true}, 429},
		{"unavailable", "Bearer valid-token", stubAccess{unavailable: true}, 503},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logger := slog.New(slog.NewTextHandler(io.Discard, nil))
			h := NewHandler(&stubAnalyzer{}, &tc.access, imgopt.New(imgopt.Options{}), logger, 5<<20, "test")
			req := makeMultipartRequest(t, "image", "ticket.png", makeSmallPNG(t))
			req.Header.Set("Authorization", tc.authorization)
			rr := httptest.NewRecorder()
			h.AnalyzeReceipt(rr, req)
			if rr.Code != tc.status || (tc.status == 401 && tc.access.reservedFor != "") {
				t.Fatalf("status=%d, quota owner=%q", rr.Code, tc.access.reservedFor)
			}
		})
	}
}

func TestHealthEndpoint(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := NewHandler(&stubAnalyzer{}, &stubAccess{}, imgopt.New(imgopt.Options{}), logger, 2<<20, "openai/gpt-6-luna")
	router := NewRouter(h, RouterOptions{Logger: logger, CORSAllowedOrigins: "*", MaxConcurrentRequests: 4})

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rr.Code)
	}
}
