package web

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/config"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/find"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/setup"
)

// maxSetup is the longest new setup accepted, in bytes.
const maxSetup = 128 * 1024

var (
	// ErrOldSetup means that somebody else has changed the setup meanwhile.
	ErrOldSetup = errors.New("the setup was changed in another window")
	// ErrRestarting means that the Hub starts again with a setup just saved.
	ErrRestarting = errors.New("the Hub is starting again, try once more")
	// ErrNotSaved means that the setup is good but was not written.
	ErrNotSaved = errors.New("the setup was not written")
)

// Setup is the setup as the page gets it, without secrets.
type Setup struct {
	File     *config.File `json:"file"`
	Known    KnownSecrets `json:"known"`
	Revision string       `json:"revision"` // the page sends it back
}

// KnownSecrets says which secrets the Hub has.
type KnownSecrets struct {
	Calendars     map[string]bool `json:"calendars"`
	Proxmox       bool            `json:"proxmox"`
	HomeAssistant bool            `json:"homeAssistant"`
	Values        bool            `json:"values"`
	Telegram      bool            `json:"telegram"`
	Ntfy          bool            `json:"ntfy"`
	AlertKey      bool            `json:"alertKey"`
	AlertsInUA    bool            `json:"alertsInUa"`
}

// SetupChange is a new setup from the page. An empty secret keeps the old one.
type SetupChange struct {
	File     json.RawMessage `json:"file"`
	Secrets  setup.Secrets   `json:"secrets"`
	Revision string          `json:"revision"`
}

// Editor reads and changes the setup.
type Editor interface {
	Setup() Setup
	Save(change SetupChange) error
}

// Finder looks for panels in the home network. find.Finder is the real one.
type Finder interface {
	Search(ctx context.Context, known []string, panels []config.Panel) ([]find.Found, error)
}

// addSetup adds the addresses that show and change the setup. A foreign web
// page cannot use them through the browser of the owner.
func addSetup(mux *http.ServeMux, editor Editor, finder Finder) {
	own := http.NewCrossOriginProtection()
	mux.HandleFunc("GET /api/setup", func(w http.ResponseWriter, _ *http.Request) { send(w, editor.Setup()) })
	mux.Handle("PUT /api/setup", own.Handler(saveSetup(editor)))
	mux.Handle("POST /api/find", own.Handler(findPanels(editor, finder)))
}

// saveSetup answers PUT /api/setup. After a good answer the Hub starts again.
func saveSetup(editor Editor) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var change SetupChange
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxSetup)).Decode(&change); err != nil {
			http.Error(w, "This is not a setup.", http.StatusBadRequest)
			return
		}
		err := editor.Save(change)
		switch {
		case err == nil:
			w.WriteHeader(http.StatusNoContent)
		case errors.Is(err, ErrOldSetup):
			http.Error(w, err.Error(), http.StatusConflict)
		case errors.Is(err, ErrRestarting):
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
		case errors.Is(err, ErrNotSaved):
			slog.Error("the setup was not saved", "error", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
		default:
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		}
	}
}

// findPanels answers POST /api/find with the panels that are not listed yet.
func findPanels(editor Editor, finder Finder) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		found, err := finder.Search(r.Context(), []string{r.Host}, editor.Setup().File.Panels)
		if errors.Is(err, find.ErrBusy) {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		send(w, found)
	}
}
