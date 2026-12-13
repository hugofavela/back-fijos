package imgopt

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

func makeTestPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if (x/20+y/20)%2 == 0 {
				img.SetNRGBA(x, y, color.NRGBA{R: 245, G: 245, B: 245, A: 255})
			} else {
				img.SetNRGBA(x, y, color.NRGBA{R: 30, G: 30, B: 30, A: 255})
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func makeTestJPEG(t *testing.T, w, h, quality int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{
				R: uint8((x * 255) / maxInt(1, w)),
				G: uint8((y * 255) / maxInt(1, h)),
				B: 200,
				A: 255,
			})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
		t.Fatalf("encode jpeg: %v", err)
	}
	return buf.Bytes()
}

func TestOptimizeResizesLargeJPEG(t *testing.T) {
	raw := makeTestJPEG(t, 2400, 1800, 95)
	opt := New(Options{MaxDimension: 1200, JPEGQuality: 80})

	res, err := opt.Optimize(raw)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.MIMEType != "image/jpeg" {
		t.Fatalf("expected image/jpeg, got %s", res.MIMEType)
	}
	if res.OutputWidth != 1200 || res.OutputHeight != 900 {
		t.Fatalf("expected 1200x900, got %dx%d", res.OutputWidth, res.OutputHeight)
	}
	if res.OptimizedBytes >= res.OriginalBytes {
		t.Fatalf("expected smaller output: orig=%d opt=%d", res.OriginalBytes, res.OptimizedBytes)
	}
}

func TestOptimizePreservesTallReceiptWidth(t *testing.T) {
	raw := makeTestPNG(t, 1000, 2600)
	opt := New(Options{MaxDimension: 1600, JPEGQuality: 82})

	res, err := opt.Optimize(raw)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Tall receipt (1000x2600) is within maxTallReceiptWidth(1200) and 2*maxDim(3200),
	// so dimensions remain crisp while converting PNG -> JPEG.
	if res.OutputWidth != 1000 || res.OutputHeight != 2600 {
		t.Fatalf("expected 1000x2600 preserved, got %dx%d", res.OutputWidth, res.OutputHeight)
	}
	if res.OriginalFormat != "image/png" || res.MIMEType != "image/jpeg" {
		t.Fatalf("unexpected formats: orig=%s out=%s", res.OriginalFormat, res.MIMEType)
	}
}

func TestOptimizeRejectsUnsupportedFormat(t *testing.T) {
	opt := New(Options{MaxDimension: 1600, JPEGQuality: 82})
	_, err := opt.Optimize([]byte("<html>not an image</html>"))
	if !errors.Is(err, ErrUnsupportedFormat) {
		t.Fatalf("expected ErrUnsupportedFormat, got %v", err)
	}
}

func TestOptimizePhoneJPEG(t *testing.T) {
	// EXIF orientation 6, camera stored landscape pixels.
	raw := makeTestJPEG(t, 1200, 400, 85)
	exif := []byte{0xff, 0xe1, 0, 34, 'E', 'x', 'i', 'f', 0, 0, 'I', 'I', 42, 0, 8, 0, 0, 0, 1, 0, 0x12, 1, 3, 0, 1, 0, 0, 0, 6, 0, 0, 0, 0, 0, 0, 0}
	input := append(append([]byte{0xff, 0xd8}, exif...), raw[2:]...)
	result, err := New(Options{MaxDimension: 300}).Optimize(input)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(result.Data))
	if err != nil || !result.OrientationCorrected || cfg.Width != 200 || cfg.Height != 600 || bytes.Contains(result.Data, []byte("Exif")) {
		t.Fatalf("phone JPEG: %+v, %v", cfg, err)
	}
}

func TestOptimizeWebP(t *testing.T) {
	// A single pixel in lossless WebP format.
	raw, err := base64.StdEncoding.DecodeString("UklGRhoAAABXRUJQVlA4TA0AAAAvAAAAEAcQERGIiP4HAA==")
	if err != nil {
		t.Fatal(err)
	}
	result, err := New(Options{}).Optimize(raw)
	if err != nil {
		t.Fatal(err)
	}
	if result.OriginalFormat != "image/webp" || result.MIMEType != "image/jpeg" {
		t.Fatalf("unexpected formats: %s -> %s", result.OriginalFormat, result.MIMEType)
	}
}

func TestStripeBoundaries(t *testing.T) {
	// Exercise fractional row boundaries and shared chroma rows at odd offsets.
	raw := makeTestJPEG(t, 417, 719, 90)
	photo, err := jpeg.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	alpha := image.NewNRGBA(image.Rect(0, 0, 417, 719))
	for i := range alpha.Pix {
		alpha.Pix[i] = uint8(i * 17)
	}
	for _, src := range []image.Image{photo, alpha} {
		full := flattenAlphaOnWhite(src)
		for _, h := range []int{1, 199, 313, 701} {
			got := downscaleAreaBilinear(src, 157, h)
			want := downscaleAreaBilinear(full, 157, h)
			if !bytes.Equal(got.Pix, want.Pix) {
				t.Fatalf("unexpected color conversion %T h=%d", src, h)
			}
		}
	}
}
