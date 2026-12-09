package learningrecord

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/google/uuid"
)

func (h *Handler) setReviewEnded(w http.ResponseWriter, r *http.Request, userID string) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_record_id"})
		return
	}

	var input struct {
		Ended *bool `json:"ended"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxReviewBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || input.Ended == nil || decoder.Decode(new(json.RawMessage)) != io.EOF {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_json"})
		return
	}

	review, err := h.service.setReviewEnded(r.Context(), userID, id.String(), *input.Ended)
	if checkGetRecordError(w, err) {
		writeJSON(w, http.StatusOK, struct {
			Review reviewStatus `json:"review"`
		}{Review: review})
	}
}
