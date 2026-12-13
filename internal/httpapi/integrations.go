package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
	_ "time/tzdata"
	"unicode"
	"unicode/utf8"

	"back-fijos/internal/firebaseaccess"
	"back-fijos/internal/receipt"
)

type IntegrationStore interface {
	Keys(context.Context, string) ([]firebaseaccess.Key, error)
	NewKey(context.Context, string, string) (firebaseaccess.Key, string, error)
	Revoke(context.Context, string, string) error
	VerifyKey(context.Context, string) (firebaseaccess.Caller, error)
	Existing(context.Context, string, string) (string, error)
	Save(context.Context, firebaseaccess.Caller, receipt.Expense, string, string) (firebaseaccess.Result, error)
}

func (h *Handler) authenticate(w http.ResponseWriter, r *http.Request, allowKeys bool) (firebaseaccess.Caller, bool) {
	w.Header().Set("Cache-Control", "no-store")
	var caller firebaseaccess.Caller
	var err error
	var parts []string
	if headers := r.Header.Values("Authorization"); len(headers) == 1 && len(headers[0]) <= 16<<10 {
		parts = strings.Fields(headers[0])
	}
	if len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") {
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		if strings.HasPrefix(parts[1], "ff_") {
			if allowKeys {
				caller, err = h.access.VerifyKey(ctx, parts[1])
			}
		} else {
			caller.UID, err = h.access.Verify(ctx, parts[1])
		}
	}
	if err != nil && !errors.Is(err, firebaseaccess.ErrKey) {
		writeError(w, r, 503, "auth_unavailable", "No se pudo verificar el acceso.")
		return caller, false
	}
	if caller.UID == "" || err != nil {
		writeError(w, r, 401, "unauthenticated", "Sesión o clave de integración inválida.")
		return caller, false
	}
	if h.allowedUIDs != nil && !h.allowedUIDs[caller.UID] {
		writeError(w, r, http.StatusForbidden, "access_denied", "Esta cuenta no tiene acceso al escáner.")
		return firebaseaccess.Caller{}, false
	}
	return caller, true
}

func (h *Handler) Keys(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authenticate(w, r, false)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	switch r.Method {
	case http.MethodGet:
		keys, err := h.access.Keys(ctx, caller.UID)
		if err == nil {
			writeJSON(w, 200, map[string]any{"keys": keys})
			return
		}
	case http.MethodPost:
		var input struct {
			Name string `json:"name"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
		if dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF || strings.TrimSpace(input.Name) == "" || utf8.RuneCountInString(input.Name) > 60 || strings.IndexFunc(input.Name, unicode.IsControl) >= 0 {
			writeError(w, r, 400, "invalid_name", "Usa un nombre de 1 a 60 caracteres.")
			return
		}
		k, secret, err := h.access.NewKey(ctx, caller.UID, strings.TrimSpace(input.Name))
		if errors.Is(err, firebaseaccess.ErrKeyLimit) {
			writeError(w, r, 409, "key_limit", "Límite de 20 claves activas.")
			return
		}
		if err == nil {
			writeJSON(w, 201, map[string]any{"key": k, "token": secret})
			return
		}
	case http.MethodDelete:
		err := h.access.Revoke(ctx, caller.UID, r.PathValue("id"))
		if errors.Is(err, firebaseaccess.ErrKey) {
			writeError(w, r, 404, "key_missing", "Clave no encontrada.")
			return
		}
		if err == nil {
			w.WriteHeader(204)
			return
		}
	}
	writeError(w, r, 503, "keys_unavailable", "No se pudieron actualizar las claves.")
}

func (h *Handler) saveReceipt(w http.ResponseWriter, r *http.Request, c firebaseaccess.Caller, photo string, ticket *receipt.Receipt) {
	if ticket == nil || !ticket.IsReceipt {
		writeError(w, r, 422, "not_receipt", "No se detectó un ticket de compra.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	result, err := h.access.Save(ctx, c, ticket.Expense(time.Now().In(h.zone)), photo, ticket.BusinessID())
	if errors.Is(err, firebaseaccess.ErrKey) {
		writeError(w, r, 401, "unauthenticated", "Se revocó la clave.")
		return
	}
	if err != nil {
		h.logger.Error("receipt write failed", "request_id", RequestIDFromContext(r.Context()))
		writeError(w, r, 503, "save_failed", "No se pudo confirmar el guardado. Reintenta con la misma imagen.")
		return
	}
	code := http.StatusCreated
	if result.Status == "duplicate" {
		code = http.StatusOK
	}
	writeJSON(w, code, result)
}
