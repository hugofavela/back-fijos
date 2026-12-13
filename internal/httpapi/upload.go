package httpapi

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
)

// readImage consumes multipart data once. Never spool photos to disk and
// never keep the parsed form alive while waiting for the model.
func (h *Handler) readImage(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	fail := func(code int, reason, message string) ([]byte, bool) {
		writeError(w, r, code, reason, message)
		return nil, false
	}
	tooLarge := func() ([]byte, bool) {
		return fail(413, "file_too_large", fmt.Sprintf("uploaded file exceeds maximum allowed size of %d bytes", h.maxUploadBytes))
	}
	invalid := func(err error) ([]byte, bool) {
		var sizeErr *http.MaxBytesError
		if errors.As(err, &sizeErr) {
			return tooLarge()
		}
		return fail(400, "invalid_multipart", "invalid multipart/form-data request")
	}
	if typ, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); typ != "multipart/form-data" {
		return fail(415, "invalid_content_type", "Content-Type must be multipart/form-data")
	}
	limit := h.maxUploadBytes + multipartOverheadBytes
	if r.ContentLength > limit {
		return tooLarge()
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	reader, err := r.MultipartReader()
	if err != nil {
		return invalid(err)
	}
	var data bytes.Buffer
	found := false
	for count := 0; ; count++ {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil || count >= 16 {
			return invalid(err)
		}
		field := part.FormName()
		if part.FileName() == "" && field != "image" && field != "file" {
			// Skip small metadata fields without buffering their contents.
			if _, err := io.Copy(io.Discard, part); err != nil {
				return invalid(err)
			}
			continue
		}
		if field != "image" && field != "file" || found {
			return invalid(nil)
		}
		found = true
		if r.ContentLength > 0 {
			data.Grow(int(min(r.ContentLength, h.maxUploadBytes)) + bytes.MinRead)
		}
		n, err := io.Copy(&data, io.LimitReader(part, h.maxUploadBytes+1))
		if err != nil {
			return invalid(err)
		}
		if n > h.maxUploadBytes {
			return tooLarge()
		}
	}
	if !found {
		return fail(400, "missing_image", "missing required image file field (use form field 'image' or 'file')")
	}
	if data.Len() == 0 {
		return fail(400, "empty_file", "uploaded image file is empty")
	}
	return data.Bytes(), true
}
