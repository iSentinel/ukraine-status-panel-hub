package web

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/netip"
	"time"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/alerts"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/fleet"
)

const (
	maxConnect  = 256              // bytes of a request
	connectTime = 20 * time.Second // two requests to a slow panel
)

// Alerts is the alert server. alerts.Server is the real one.
type Alerts interface {
	Snapshot(now time.Time) *alerts.State
}

// Connect tells all panels to use this Hub, which has the address host.
type Connect func(ctx context.Context, host netip.Addr) []fleet.Connected

// alertState gives the state of the alert server, or nothing without one.
func alertState(server Alerts, now time.Time) *alerts.State {
	if server == nil {
		return nil
	}
	return server.Snapshot(now)
}

// connectPanels answers POST /api/connect with what became of every panel. The
// page names the address of the Hub: in Docker the Hub does not know its own.
func connectPanels(connect Connect) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var wanted struct{ Host netip.Addr }
		err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxConnect)).Decode(&wanted)
		if err != nil || !wanted.Host.Is4() || wanted.Host.IsLoopback() || wanted.Host.IsUnspecified() {
			http.Error(w, "This is not an IPv4 address of the Hub at home.", http.StatusUnprocessableEntity)
			return
		}
		if err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(connectTime)); err != nil {
			slog.Debug("the time for the answer stays short", "error", err)
		}
		send(w, connect(r.Context(), wanted.Host))
	}
}
