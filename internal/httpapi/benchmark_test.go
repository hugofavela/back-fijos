package httpapi

import (
	"bytes"
	"image"
	"image/jpeg"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"back-fijos/internal/imgopt"
	"back-fijos/internal/openrouter"
)

// Exercise the real upload, optimizer, request encoding and response parser
// without sending receipt data or paying for OCR.
func BenchmarkReceipt(b *testing.B) {
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		io.WriteString(w, `{"choices":[{"message":{"content":"{\"is_receipt\":true}"}}]}`)
	}))
	defer provider.Close()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	client := openrouter.NewClient(openrouter.Config{APIKey: "test", BaseURL: provider.URL, Model: "test"})
	h := NewHandler(client, &stubAccess{}, imgopt.New(imgopt.Options{}), logger, 5<<20, "test")
	for name, bounds := range map[string]image.Rectangle{"Shortcut": image.Rect(0, 0, 1200, 1600), "Camera": image.Rect(0, 0, 4032, 3024)} {
		b.Run(name, func(b *testing.B) {
			img := image.NewGray(bounds)
			for i := range img.Pix {
				img.Pix[i] = uint8((i%bounds.Dx()/8+i/bounds.Dx()/16)%2*180 + 40)
			}
			var body bytes.Buffer
			form := multipart.NewWriter(&body)
			part, err := form.CreateFormFile("image", "test.jpg")
			if err != nil {
				b.Fatal(err)
			}
			if err = jpeg.Encode(part, img, &jpeg.Options{Quality: 88}); err != nil {
				b.Fatal(err)
			}
			if err = form.Close(); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				r := httptest.NewRequest(http.MethodPost, "/api/v1/receipts/analyze", bytes.NewReader(body.Bytes()))
				r.Header.Set("Content-Type", form.FormDataContentType())
				r.Header.Set("Authorization", "Bearer valid-token")
				w := httptest.NewRecorder()
				h.AnalyzeReceipt(w, r)
				if w.Code != 200 {
					b.Fatal(w.Body.String())
				}
			}
		})
	}
}
