package openrouter

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAnalyzeReceiptSendsStrictSchemaAndParsesResult(t *testing.T) {
	var capturedAuth string
	var capturedModel string
	var capturedStrict bool
	var capturedSchemaType string
	var capturedImagePrefix string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		capturedAuth = r.Header.Get("Authorization")

		var req struct {
			Model          string `json:"model"`
			ResponseFormat struct {
				Type       string `json:"type"`
				JSONSchema struct {
					Name   string `json:"name"`
					Strict bool   `json:"strict"`
				} `json:"json_schema"`
			} `json:"response_format"`
			Messages []struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		capturedModel = req.Model
		capturedSchemaType = req.ResponseFormat.Type
		capturedStrict = req.ResponseFormat.JSONSchema.Strict

		var parts []struct {
			Type     string `json:"type"`
			ImageURL *struct {
				URL string `json:"url"`
			} `json:"image_url"`
		}
		if len(req.Messages) >= 2 {
			_ = json.Unmarshal(req.Messages[1].Content, &parts)
			for _, p := range parts {
				if p.Type == "image_url" && p.ImageURL != nil {
					capturedImagePrefix = p.ImageURL.URL
				}
			}
		}

		receiptJSON := `{
			"is_receipt": true,
			"document_type": "receipt",
			"language": "es",
			"category": "groceries",
			"merchant": {"name": "Super Mercado", "legal_name": null, "tax_id": "SME010203ABC", "branch": "Centro", "address": null, "city": "CDMX", "state": null, "postal_code": null, "country": "MX", "phone": null, "website": null},
			"transaction": {"date": "2026-12-05", "time": "14:22:00", "receipt_number": "A-10492", "order_number": null, "register_id": "03", "cashier": "ANA"},
			"currency": "MXN",
			"items": [
				{"name": "Leche Entera 1L", "raw_text": "LECHE ENT 1L", "sku": "750105530001", "category": "dairy", "quantity": 2, "unit": "unit", "unit_price": 28.50, "discount": null, "tax_rate": 0, "tax_amount": 0, "total_price": 57.00},
				{"name": "Cafe Molido", "raw_text": "CAFE MOL 250G", "sku": null, "category": "beverage", "quantity": 1, "unit": "unit", "unit_price": 93.00, "discount": null, "tax_rate": 16, "tax_amount": 14.88, "total_price": 93.00}
			],
			"taxes": [{"name": "IVA", "rate": 16, "taxable_base": 93.00, "amount": 14.88}],
			"totals": {"subtotal": 150.00, "discount_total": null, "tax_total": 14.88, "tip": null, "service_charge": null, "rounding": null, "total": 164.88, "item_count": 3},
			"payment": {"method": "credit_card", "card_brand": "Visa", "card_last4": "4242", "authorization_code": "987654", "amount_tendered": 164.88, "change_due": 0},
			"confidence": {"overall": 0.97, "image_quality": "high", "warnings": []}
		}`

		resp := map[string]any{
			"id":    "gen-123",
			"model": "openai/gpt-6-luna",
			"choices": []map[string]any{
				{
					"finish_reason": "stop",
					"message": map[string]any{
						"role":    "assistant",
						"content": receiptJSON,
					},
				},
			},
			"usage": map[string]any{
				"prompt_tokens":     512,
				"completion_tokens": 240,
				"total_tokens":      752,
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	client := NewClient(Config{
		APIKey:  "test-key",
		BaseURL: srv.URL,
		Model:   "openai/gpt-6-luna",
		Timeout: 5 * time.Second,
	})

	res, err := client.AnalyzeReceipt(context.Background(), []byte("fake-jpeg-bytes"), "image/jpeg")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if capturedAuth != "Bearer test-key" {
		t.Fatalf("expected Bearer auth, got %q", capturedAuth)
	}
	if capturedModel != "openai/gpt-6-luna" {
		t.Fatalf("expected model openai/gpt-6-luna, got %q", capturedModel)
	}
	if capturedSchemaType != "json_schema" || !capturedStrict {
		t.Fatalf("expected strict json_schema, got type=%q strict=%v", capturedSchemaType, capturedStrict)
	}
	if !strings.HasPrefix(capturedImagePrefix, "data:image/jpeg;base64,") {
		t.Fatalf("expected base64 data URI, got %q", capturedImagePrefix)
	}
	if !res.Receipt.IsReceipt || len(res.Receipt.Items) != 2 {
		t.Fatalf("unexpected receipt parse: %+v", res.Receipt)
	}
	if res.Receipt.Validation == nil || res.Receipt.Validation.MatchesTotal == nil || !*res.Receipt.Validation.MatchesTotal {
		t.Fatalf("expected math validation to match total: %+v", res.Receipt.Validation)
	}
	if res.Usage == nil || res.Usage.TotalTokens != 752 {
		t.Fatalf("unexpected usage: %+v", res.Usage)
	}
}
