package web

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/restore"
)

const (
	maxRestore  = 1024                            // bytes of a request
	restoreTime = restore.MaxTime + 5*time.Second // the page waits longer, see copies.js
)

// Restorer puts a copy back on a panel. restore.Restorer is the real one.
type Restorer interface {
	Restore(ctx context.Context, name, id, host string) error
}

// restoreCopy answers POST /api/settings/ID/restore with the name of the panel
// and, for a new panel in its place, the address.
func restoreCopy(restorer Restorer) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var wanted struct{ Panel, Host string }
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRestore)).Decode(&wanted); err != nil {
			http.Error(w, "The name of the panel is missing.", http.StatusBadRequest)
			return
		}
		if err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(restoreTime)); err != nil {
			slog.Debug("the time for the answer stays short", "error", err)
		}
		err := restorer.Restore(r.Context(), wanted.Panel, r.PathValue("id"), wanted.Host)
		switch {
		case err == nil:
			w.WriteHeader(http.StatusNoContent)
		case errors.Is(err, restore.ErrNoCopy), errors.Is(err, restore.ErrNoPanel):
			http.Error(w, err.Error(), http.StatusNotFound)
		case errors.Is(err, restore.ErrAlert), errors.Is(err, restore.ErrBusy), errors.Is(err, restore.ErrTaken):
			http.Error(w, err.Error(), http.StatusConflict)
		case errors.Is(err, restore.ErrUnsure):
			slog.Warn("the panel did not confirm its settings", "panel", wanted.Panel, "error", err)
			http.Error(w, err.Error(), http.StatusGatewayTimeout)
		default:
			slog.Warn("the settings were not restored", "panel", wanted.Panel, "error", err)
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		}
	}
}
