package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"back-fijos/internal/firebaseaccess"
	"back-fijos/internal/imgopt"
	"back-fijos/internal/openrouter"
	"back-fijos/internal/receipt"
)

const multipartOverheadBytes = 64 * 1024 // 64 KB headroom for multipart headers and boundary

// ReceiptAnalyzer abstracts the AI vision client for easy testing.
type ReceiptAnalyzer interface {
	AnalyzeReceipt(ctx context.Context, imageBytes []byte, mimeType string) (*openrouter.AnalyzeResult, error)
}

type ScanAccess interface {
	IntegrationStore
	Verify(ctx context.Context, idToken string) (string, error)
	Reserve(ctx context.Context, uid string) (bool, error)
}

// Handler holds dependencies for the HTTP API endpoints.
type Handler struct {
	zone           *time.Location
	allowedUIDs    map[string]bool
	access         ScanAccess
	analyzer       ReceiptAnalyzer
	optimizer      *imgopt.Optimizer
	logger         *slog.Logger
	maxUploadBytes int64
	model          string
}

// NewHandler wires the HTTP API handler.
func NewHandler(analyzer ReceiptAnalyzer, access ScanAccess, optimizer *imgopt.Optimizer, logger *slog.Logger, maxUploadBytes int64, model string) *Handler {
	return &Handler{
		zone:           time.UTC,
		access:         access,
		analyzer:       analyzer,
		optimizer:      optimizer,
		logger:         logger,
		maxUploadBytes: maxUploadBytes,
		model:          model,
	}
}

// AnalyzeResponse is the structured payload returned to the frontend.
type AnalyzeResponse struct {
	Details  map[string]any   `json:"receiptDetails"`
	Receipt  *receipt.Receipt `json:"receipt"`
	Metadata ResponseMetadata `json:"metadata"`
}

// ResponseMetadata provides observability and optimization metrics for each request.
type ResponseMetadata struct {
	RequestID    string            `json:"request_id"`
	Model        string            `json:"model"`
	ProcessingMS int64             `json:"processing_ms"`
	Image        ImageMetrics      `json:"image"`
	Usage        *openrouter.Usage `json:"usage,omitempty"`
}

// ImageMetrics reports compression and resizing results.
type ImageMetrics struct {
	OriginalFormat       string  `json:"original_format"`
	OutputFormat         string  `json:"output_format"`
	OriginalBytes        int     `json:"original_bytes"`
	OptimizedBytes       int     `json:"optimized_bytes"`
	SavingsPercent       float64 `json:"savings_percent"`
	OriginalWidth        int     `json:"original_width"`
	OriginalHeight       int     `json:"original_height"`
	OutputWidth          int     `json:"output_width"`
	OutputHeight         int     `json:"output_height"`
	OrientationCorrected bool    `json:"orientation_corrected"`
}

type errorResponse struct {
	Error errorBody `json:"error"`
}

type errorBody struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	RequestID string `json:"request_id,omitempty"`
}

// Health handles GET /health.
func (h *Handler) Health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":           "ok",
		"model":            h.model,
		"max_upload_bytes": h.maxUploadBytes,
		"allowed_formats":  []string{"image/jpeg", "image/png", "image/webp"},
	})
}

// AnalyzeReceipt handles POST /api/v1/receipts/analyze.
func (h *Handler) AnalyzeReceipt(w http.ResponseWriter, r *http.Request) {
	h.analyze(w, r, false)
}

func (h *Handler) analyze(w http.ResponseWriter, r *http.Request, save bool) {
	start := time.Now()
	reqID := RequestIDFromContext(r.Context())

	caller, ok := h.authenticate(w, r, save)
	if !ok {
		return
	}
	uid := caller.UID

	rawBytes, ok := h.readImage(w, r)
	if !ok {
		return
	}
	var photo string
	if save {
		photo = fmt.Sprintf("photo:%x", sha256.Sum256(rawBytes))
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		id, err := h.access.Existing(ctx, uid, photo)
		cancel()
		if err != nil {
			writeError(w, r, 503, "lookup_failed", "No se pudo comprobar el ticket.")
			return
		}
		if id != "" {
			writeJSON(w, 200, firebaseaccess.Duplicate(id))
			return
		}
	}
	optImg, err := h.optimizer.Optimize(rawBytes)
	if err != nil {
		switch {
		case errors.Is(err, imgopt.ErrUnsupportedFormat):
			writeError(w, r, http.StatusUnsupportedMediaType, "unsupported_image_format", imgopt.ErrUnsupportedFormat.Error())
		case errors.Is(err, imgopt.ErrImageTooLarge):
			writeError(w, r, http.StatusBadRequest, "image_dimensions_too_large", imgopt.ErrImageTooLarge.Error())
		default:
			writeError(w, r, http.StatusBadRequest, "invalid_image", imgopt.ErrCorruptImage.Error())
		}
		return
	}

	if r.Context().Err() != nil {
		return
	}

	// Reserve only after image validation and before the paid provider call.
	quotaCtx, cancelQuota := context.WithTimeout(r.Context(), 10*time.Second)
	allowed, err := h.access.Reserve(quotaCtx, uid)
	cancelQuota()
	if err != nil {
		h.logger.Error("receipt quota unavailable", "request_id", reqID)
		writeError(w, r, http.StatusServiceUnavailable, "quota_unavailable", "could not verify daily quota")
		return
	}
	if !allowed {
		writeError(w, r, http.StatusTooManyRequests, "daily_limit", "daily receipt limit reached")
		return
	}

	aiRes, err := h.analyzer.AnalyzeReceipt(r.Context(), optImg.Data, optImg.MIMEType)
	if err != nil {
		h.handleAnalyzerError(w, r, err)
		return
	}

	if save {
		h.saveReceipt(w, r, caller, photo, aiRes.Receipt)
		return
	}

	resp := AnalyzeResponse{
		Details: aiRes.Receipt.Details(),
		Receipt: aiRes.Receipt,
		Metadata: ResponseMetadata{
			RequestID:    reqID,
			Model:        aiRes.Model,
			ProcessingMS: time.Since(start).Milliseconds(),
			Image: ImageMetrics{
				OriginalFormat:       optImg.OriginalFormat,
				OutputFormat:         optImg.MIMEType,
				OriginalBytes:        optImg.OriginalBytes,
				OptimizedBytes:       optImg.OptimizedBytes,
				SavingsPercent:       optImg.SavingsPercent,
				OriginalWidth:        optImg.OriginalWidth,
				OriginalHeight:       optImg.OriginalHeight,
				OutputWidth:          optImg.OutputWidth,
				OutputHeight:         optImg.OutputHeight,
				OrientationCorrected: optImg.OrientationCorrected,
			},
			Usage: aiRes.Usage,
		},
	}

	writeJSON(w, http.StatusOK, resp)
}

func (h *Handler) handleAnalyzerError(w http.ResponseWriter, r *http.Request, err error) {
	reqID := RequestIDFromContext(r.Context())
	h.logger.Error("receipt analysis failed", "request_id", reqID)

	if errors.Is(err, context.Canceled) {
		return
	}
	if errors.Is(err, context.DeadlineExceeded) {
		writeError(w, r, http.StatusGatewayTimeout, "upstream_timeout", "OpenRouter request timed out")
		return
	}

	var apiErr *openrouter.APIError
	if errors.As(err, &apiErr) {
		switch apiErr.StatusCode {
		case http.StatusTooManyRequests:
			writeError(w, r, http.StatusTooManyRequests, "upstream_rate_limited", "Provider rate limited")
		case http.StatusUnauthorized, http.StatusForbidden:
			writeError(w, r, http.StatusBadGateway, "upstream_auth_error", "OpenRouter authentication failed")
		case http.StatusPaymentRequired:
			writeError(w, r, http.StatusBadGateway, "upstream_insufficient_credits", "OpenRouter credits exhausted")
		default:
			writeError(w, r, http.StatusBadGateway, "upstream_api_error", "Provider request failed")
		}
		return
	}

	writeError(w, r, http.StatusBadGateway, "analysis_failed", "Receipt analysis failed")
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(payload)
}

func writeError(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	if status == http.StatusUnauthorized {
		w.Header().Set("WWW-Authenticate", "Bearer")
	}
	writeJSON(w, status, errorResponse{
		Error: errorBody{
			Code:      code,
			Message:   message,
			RequestID: RequestIDFromContext(r.Context()),
		},
	})
}
