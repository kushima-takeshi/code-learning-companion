package learningrecord

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
)

const maxNotificationEmailBodyBytes = 4 << 10

func (h *Handler) getNotificationEmail(w http.ResponseWriter, r *http.Request, userID string) {
	state, err := h.service.getNotificationEmail(r.Context(), userID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal_error"})
		return
	}
	writeJSON(w, http.StatusOK, state)
}

func (h *Handler) registerNotificationEmail(w http.ResponseWriter, r *http.Request, userID string, delivery NotificationEmailDelivery) {
	var input *struct {
		Email string `json:"email"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxNotificationEmailBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || input == nil || decoder.Decode(new(json.RawMessage)) != io.EOF {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_json"})
		return
	}
	if !singleSMTPAddress(input.Email) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_email"})
		return
	}

	state, err := h.service.registerNotificationEmail(r.Context(), userID, input.Email, delivery)
	switch {
	case errors.Is(err, errNotificationEmailUnconfigured):
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "notification_email_unconfigured"})
	case errors.Is(err, errNotificationEmailSend):
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "notification_email_send_failed"})
	case err != nil:
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal_error"})
	default:
		writeJSON(w, http.StatusOK, state)
	}
}

func (h *Handler) setNotificationEmailUnsubscribed(w http.ResponseWriter, r *http.Request, userID string) {
	var input struct {
		Unsubscribed *bool `json:"unsubscribed"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxNotificationEmailBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || input.Unsubscribed == nil || decoder.Decode(new(json.RawMessage)) != io.EOF {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_json"})
		return
	}

	state, err := h.service.setNotificationEmailUnsubscribed(r.Context(), userID, *input.Unsubscribed)
	switch {
	case errors.Is(err, errNotificationEmailNotVerified):
		writeJSON(w, http.StatusConflict, map[string]string{"error": "notification_email_not_verified"})
	case err != nil:
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal_error"})
	default:
		writeJSON(w, http.StatusOK, state)
	}
}

func (h *Handler) confirmNotificationEmail(w http.ResponseWriter, r *http.Request, appOrigin string) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	// ServeMux also matches HEAD requests against a GET pattern.
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}

	result := "invalid"
	if ok, err := h.service.confirmNotificationEmail(r.Context(), r.URL.Query().Get("token")); err != nil {
		result = "error"
		log.Print("could not confirm notification email")
	} else if ok {
		result = "verified"
	}
	http.Redirect(w, r, appOrigin+"/?notification_email="+result, http.StatusFound)
}
