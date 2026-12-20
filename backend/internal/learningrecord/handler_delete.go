package learningrecord

import (
	"net/http"

	"github.com/google/uuid"
)

func (h *Handler) deleteWeb(w http.ResponseWriter, r *http.Request, userID string) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_record_id"})
		return
	}
	err = h.service.deleteLearningRecord(r.Context(), userID, id.String())
	if checkGetRecordError(w, err) {
		w.WriteHeader(http.StatusNoContent)
	}
}
