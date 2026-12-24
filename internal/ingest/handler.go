// Package ingest receives Telegram webhook calls and queues them for workers.
// It does no business logic, so it stays fast and Telegram's request does not
// time out; anything it cannot queue is rejected so Telegram retries it.
package ingest

import (
	"crypto/subtle"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"

	"github.com/Ramsi97/zare/internal/queue"
)

const maxBody = 1 << 20 // Telegram updates are far smaller than 1 MiB

type Handler struct {
	Secret    string
	Publisher queue.Publisher
	Log       *slog.Logger
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	got := r.Header.Get("X-Telegram-Bot-Api-Secret-Token")
	if h.Secret == "" || subtle.ConstantTimeCompare([]byte(got), []byte(h.Secret)) != 1 {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
	if err != nil || len(body) > maxBody {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var head struct {
		UpdateID int64 `json:"update_id"`
	}
	if err := json.Unmarshal(body, &head); err != nil || head.UpdateID == 0 {
		// Returning 4xx would not make Telegram resend a better body; drop it.
		h.Log.Warn("ignoring malformed update", "err", err)
		w.WriteHeader(http.StatusOK)
		return
	}

	if err := h.Publisher.Publish(r.Context(), head.UpdateID, body); err != nil {
		h.Log.Error("queue publish failed", "update_id", head.UpdateID, "err", err)
		http.Error(w, "unavailable", http.StatusServiceUnavailable) // Telegram will retry
		return
	}
	w.WriteHeader(http.StatusOK)
}
