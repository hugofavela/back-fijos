package imgopt

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	_ "image/png" // register PNG decoder
	"math"
	"net/http"
	"sync"

	_ "golang.org/x/image/webp"
)

const (
	// maxDecodedPixels guards against image decompression bombs (~40 MP).
	maxDecodedPixels = 40_000_000
	// maxReceiptWidth keeps tall narrow receipt text sharp without excessive width.
	maxTallReceiptWidth = 1200
)

var (
	ErrUnsupportedFormat = errors.New("unsupported image format: only JPG, PNG and WebP are allowed")
	ErrImageTooLarge     = errors.New("image dimensions exceed safe processing limits")
	ErrCorruptImage      = errors.New("corrupt or unreadable image file")
)

var bufPool = sync.Pool{
	New: func() any {
		return bytes.NewBuffer(make([]byte, 0, 128*1024))
	},
}

// Options configures receipt image optimization.
type Options struct {
	MaxDimension int // target max edge for normal aspect ratios (e.g., 1600)
	JPEGQuality  int // JPEG compression quality 40..100 (e.g., 82)
}

// Result contains the optimized image bytes and compression telemetry.
type Result struct {
	Data                 []byte
	MIMEType             string
	OriginalFormat       string
	OriginalBytes        int
	OptimizedBytes       int
	SavingsPercent       float64
	OriginalWidth        int
	OriginalHeight       int
	OutputWidth          int
	OutputHeight         int
	OrientationCorrected bool
}

// Optimizer validates and compresses receipt images.
type Optimizer struct {
	maxDim  int
	quality int
}

// New creates a new Optimizer with safe defaults.
func New(opts Options) *Optimizer {
	maxDim := opts.MaxDimension
	if maxDim < 256 {
		maxDim = 1600
	}
	quality := opts.JPEGQuality
	if quality < 40 || quality > 100 {
		quality = 82
	}
	return &Optimizer{
		maxDim:  maxDim,
		quality: quality,
	}
}

// Optimize validates the input bytes as JPG/PNG/WebP, fixes EXIF orientation,
// resizes large images while preserving text legibility on tall receipts,
// and re-encodes as compact JPEG.
func (o *Optimizer) Optimize(raw []byte) (*Result, error) {
	if len(raw) == 0 {
		return nil, ErrCorruptImage
	}

	detectedMIME := http.DetectContentType(raw)
	if detectedMIME != "image/jpeg" && detectedMIME != "image/png" && detectedMIME != "image/webp" {
		return nil, ErrUnsupportedFormat
	}

	// Inspect header dimensions first to reject decompression bombs before full decode.
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrCorruptImage, err)
	}
	if format != "jpeg" && format != "png" && format != "webp" {
		return nil, ErrUnsupportedFormat
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 65535 || cfg.Height > 65535 || int64(cfg.Width)*int64(cfg.Height) > maxDecodedPixels {
		return nil, ErrImageTooLarge
	}

	orientation := 1
	if format == "jpeg" {
		orientation = readJPEGExifOrientation(raw)
	}

	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrCorruptImage, err)
	}

	origW := img.Bounds().Dx()
	origH := img.Bounds().Dy()

	// Compute dimensions in portrait orientation, but downsample before
	// rotating. This avoids two full-resolution RGBA copies on iPhone photos.
	orientationCorrected := orientation > 1 && orientation <= 8
	swapped := orientation >= 5 && orientation <= 8
	curW, curH := origW, origH
	if swapped {
		curW, curH = curH, curW
	}
	targetW, targetH := computeReceiptTargetSize(curW, curH, o.maxDim)
	if targetW != curW || targetH != curH {
		w, h := targetW, targetH
		if swapped {
			w, h = h, w
		}
		img = downscaleAreaBilinear(img, w, h)
	} else if format != "jpeg" {
		img = flattenAlphaOnWhite(img)
	}
	if orientationCorrected {
		img = applyOrientation(img, orientation)
	}

	buf := bufPool.Get().(*bytes.Buffer)
	buf.Reset()
	defer func() {
		if buf.Cap() <= 512<<10 {
			clear(buf.Bytes())
			bufPool.Put(buf)
		}
	}()

	if err := jpeg.Encode(buf, img, &jpeg.Options{Quality: o.quality}); err != nil {
		return nil, fmt.Errorf("encode optimized jpeg: %w", err)
	}

	// Re-encode even small photos to strip EXIF (including GPS) before upload.
	outData := bytes.Clone(buf.Bytes())

	origBytes := len(raw)
	optBytes := len(outData)
	savings := 0.0
	if origBytes > 0 {
		savings = math.Round((1.0-float64(optBytes)/float64(origBytes))*1000) / 10
	}

	return &Result{
		Data:                 outData,
		MIMEType:             "image/jpeg",
		OriginalFormat:       detectedMIME,
		OriginalBytes:        origBytes,
		OptimizedBytes:       optBytes,
		SavingsPercent:       savings,
		OriginalWidth:        origW,
		OriginalHeight:       origH,
		OutputWidth:          targetW,
		OutputHeight:         targetH,
		OrientationCorrected: orientationCorrected,
	}, nil
}

// computeReceiptTargetSize scales large photos down while preserving horizontal text legibility
// on tall, narrow supermarket receipts.
func computeReceiptTargetSize(w, h, maxDim int) (int, int) {
	if w <= 0 || h <= 0 {
		return w, h
	}

	// Tall receipt heuristic: if height is > 2x width, preserve up to 1200px width
	// and allow height up to 2 * maxDim so small printed text remains sharp.
	if h > w*2 {
		maxW := maxTallReceiptWidth
		if maxDim < maxW {
			maxW = maxDim
		}
		maxH := maxDim * 2
		scale := 1.0
		if w > maxW {
			scale = math.Min(scale, float64(maxW)/float64(w))
		}
		if h > maxH {
			scale = math.Min(scale, float64(maxH)/float64(h))
		}
		if scale >= 1.0 {
			return w, h
		}
		return maxInt(1, int(math.Round(float64(w)*scale))), maxInt(1, int(math.Round(float64(h)*scale)))
	}

	longest := w
	if h > longest {
		longest = h
	}
	if longest <= maxDim {
		return w, h
	}

	scale := float64(maxDim) / float64(longest)
	return maxInt(1, int(math.Round(float64(w)*scale))), maxInt(1, int(math.Round(float64(h)*scale)))
}

// downscaleAreaBilinear performs crisp area-averaged downscaling onto a white-backed RGBA image,
// preventing aliasing on small receipt text.
func downscaleAreaBilinear(src image.Image, dstW, dstH int) *image.RGBA {
	bounds := src.Bounds()
	srcW, srcH := bounds.Dx(), bounds.Dy()
	// Keep only a stripe of composited pixels. A full-size RGBA copy
	// of a 12 MP camera image would use another 48 MB.
	rows := min(srcH, max(64, (srcH+dstH-1)/dstH+1))
	srcRGBA := image.NewRGBA(image.Rect(0, 0, srcW, rows))
	first, end := 0, 0

	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	xRatio := float64(srcW) / float64(dstW)
	yRatio := float64(srcH) / float64(dstH)

	for dy := 0; dy < dstH; dy++ {
		sy0 := float64(dy) * yRatio
		sy1 := float64(dy+1) * yRatio
		iy0 := int(math.Floor(sy0))
		iy1 := int(math.Ceil(sy1))
		if iy1 > srcH {
			iy1 = srcH
		}

		if iy1 > end {
			first, end = iy0, min(srcH, iy0+rows)
			strip := image.Rect(0, 0, srcW, end-first)
			draw.Draw(srcRGBA, strip, image.White, image.Point{}, draw.Src)
			draw.Draw(srcRGBA, strip, src, bounds.Min.Add(image.Pt(0, first)), draw.Over)
		}
		dstRowOff := dy * dst.Stride
		for dx := 0; dx < dstW; dx++ {
			sx0 := float64(dx) * xRatio
			sx1 := float64(dx+1) * xRatio
			ix0 := int(math.Floor(sx0))
			ix1 := int(math.Ceil(sx1))
			if ix1 > srcW {
				ix1 = srcW
			}

			var rSum, gSum, bSum, weightSum float64
			for sy := iy0; sy < iy1; sy++ {
				wy := math.Min(float64(sy+1), sy1) - math.Max(float64(sy), sy0)
				if wy <= 0 {
					continue
				}
				srcRowOff := (sy - first) * srcRGBA.Stride
				for sx := ix0; sx < ix1; sx++ {
					wx := math.Min(float64(sx+1), sx1) - math.Max(float64(sx), sx0)
					if wx <= 0 {
						continue
					}
					w := wx * wy
					off := srcRowOff + sx*4
					rSum += float64(srcRGBA.Pix[off]) * w
					gSum += float64(srcRGBA.Pix[off+1]) * w
					bSum += float64(srcRGBA.Pix[off+2]) * w
					weightSum += w
				}
			}

			dOff := dstRowOff + dx*4
			if weightSum > 0 {
				dst.Pix[dOff] = uint8(math.Round(rSum / weightSum))
				dst.Pix[dOff+1] = uint8(math.Round(gSum / weightSum))
				dst.Pix[dOff+2] = uint8(math.Round(bSum / weightSum))
			} else {
				dst.Pix[dOff] = 255
				dst.Pix[dOff+1] = 255
				dst.Pix[dOff+2] = 255
			}
			dst.Pix[dOff+3] = 255
		}
	}
	return dst
}

// flattenAlphaOnWhite converts any image.Image to a zero-origin *image.RGBA
// composited onto a solid white background.
func flattenAlphaOnWhite(src image.Image) *image.RGBA {
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), &image.Uniform{C: color.White}, image.Point{}, draw.Src)
	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Over)
	return dst
}

// applyOrientation transforms an image according to EXIF orientation tags 2..8.
func applyOrientation(src image.Image, orientation int) image.Image {
	rgba, ok := src.(*image.RGBA)
	if !ok {
		rgba = flattenAlphaOnWhite(src)
	}
	w := rgba.Bounds().Dx()
	h := rgba.Bounds().Dy()

	var dst *image.RGBA
	if orientation >= 5 && orientation <= 8 {
		dst = image.NewRGBA(image.Rect(0, 0, h, w))
	} else {
		dst = image.NewRGBA(image.Rect(0, 0, w, h))
	}

	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var dx, dy int
			switch orientation {
			case 2: // flip horizontal
				dx, dy = w-1-x, y
			case 3: // rotate 180
				dx, dy = w-1-x, h-1-y
			case 4: // flip vertical
				dx, dy = x, h-1-y
			case 5: // transpose
				dx, dy = y, x
			case 6: // rotate 90 CW
				dx, dy = h-1-y, x
			case 7: // transverse
				dx, dy = h-1-y, w-1-x
			case 8: // rotate 270 CW (90 CCW)
				dx, dy = y, w-1-x
			default:
				dx, dy = x, y
			}
			sOff := y*rgba.Stride + x*4
			dOff := dy*dst.Stride + dx*4
			copy(dst.Pix[dOff:dOff+4], rgba.Pix[sOff:sOff+4])
		}
	}
	return dst
}

// readJPEGExifOrientation scans JPEG APP1 EXIF headers for tag 0x0112 (Orientation).
// Returns 1 (normal) if not found or malformed.
func readJPEGExifOrientation(data []byte) int {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return 1
	}

	offset := 2
	for offset+4 <= len(data) {
		if data[offset] != 0xFF {
			return 1
		}
		// Skip fill bytes
		for offset < len(data) && data[offset] == 0xFF {
			offset++
		}
		if offset >= len(data) {
			return 1
		}
		marker := data[offset]
		offset++

		// Start of Scan or End of Image -> stop scanning headers
		if marker == 0xDA || marker == 0xD9 {
			return 1
		}
		if offset+2 > len(data) {
			return 1
		}
		segLen := int(binary.BigEndian.Uint16(data[offset : offset+2]))
		if segLen < 2 || offset+segLen > len(data) {
			return 1
		}

		// APP1 (0xE1) with "Exif\x00\x00" header
		if marker == 0xE1 && segLen >= 16 {
			seg := data[offset+2 : offset+segLen]
			if bytes.HasPrefix(seg, []byte("Exif\x00\x00")) {
				return parseTIFFOrientation(seg[6:])
			}
		}
		offset += segLen
	}
	return 1
}

func parseTIFFOrientation(tiff []byte) int {
	if len(tiff) < 8 {
		return 1
	}
	var bo binary.ByteOrder
	switch {
	case tiff[0] == 'I' && tiff[1] == 'I':
		bo = binary.LittleEndian
	case tiff[0] == 'M' && tiff[1] == 'M':
		bo = binary.BigEndian
	default:
		return 1
	}
	if bo.Uint16(tiff[2:4]) != 0x002A {
		return 1
	}
	ifdOff := int(bo.Uint32(tiff[4:8]))
	if ifdOff < 8 || ifdOff+2 > len(tiff) {
		return 1
	}
	numEntries := int(bo.Uint16(tiff[ifdOff : ifdOff+2]))
	entryPos := ifdOff + 2
	for i := 0; i < numEntries; i++ {
		if entryPos+12 > len(tiff) {
			return 1
		}
		tag := bo.Uint16(tiff[entryPos : entryPos+2])
		if tag == 0x0112 {
			val := int(bo.Uint16(tiff[entryPos+8 : entryPos+10]))
			if val >= 1 && val <= 8 {
				return val
			}
			return 1
		}
		entryPos += 12
	}
	return 1
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
