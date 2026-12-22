package account

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/kushima-takeshi/code-learning-companion/backend/internal/auth"
)

type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

// RegisterRoutes keeps account deletion behind a Web session, never a connection token.
func (h *Handler) RegisterRoutes(mux *http.ServeMux, requireAuth func(http.Handler) http.Handler, trustedOrigin string) error {
	protection := http.NewCrossOriginProtection()
	if err := protection.AddTrustedOrigin(trustedOrigin); err != nil {
		return err
	}
	protection.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "cross_origin_forbidden"})
	}))
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, ok := auth.UserFromContext(r.Context())
		if !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		h.delete(w, r, user.ID)
	})
	inner := requireAuth(protection.Handler(handler))
	mux.Handle("POST /web/account/delete", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		inner.ServeHTTP(w, r)
	}))
	return nil
}

func (h *Handler) delete(w http.ResponseWriter, r *http.Request, userID string) {
	err := h.service.DeleteAccount(r.Context(), userID)
	switch {
	case errors.Is(err, ErrUnauthorized):
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
	case err != nil:
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal_error"})
	default:
		clearSessionCookie(w)
		w.WriteHeader(http.StatusNoContent)
	}
}

func clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     "session",
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		Expires:  time.Unix(1, 0),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
