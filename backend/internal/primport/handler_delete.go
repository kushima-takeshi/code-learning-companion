package primport

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/kushima-takeshi/code-learning-companion/backend/internal/auth"
)

// RegisterDeleteRoute keeps snapshot deletion behind a Web session, never a connection token.
func (h *Handler) RegisterDeleteRoute(mux *http.ServeMux, requireAuth func(http.Handler) http.Handler, trustedOrigin string) error {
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
	mux.Handle("POST /pr-snapshots/{id}/delete", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		inner.ServeHTTP(w, r)
	}))
	return nil
}

func (h *Handler) delete(w http.ResponseWriter, r *http.Request, userID string) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_snapshot_id"})
		return
	}
	err = h.service.Delete(r.Context(), userID, id.String())
	switch {
	case errors.Is(err, ErrSnapshotNotFound):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "snapshot_not_found"})
	case err != nil:
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal_error"})
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
