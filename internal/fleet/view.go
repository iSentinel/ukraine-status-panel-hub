package fleet

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/panel"
)

const (
	viewEvery = 5 * time.Minute // between two requests for the schedule and the weather, also after a failure
	retryView = time.Hour       // after a refusal: old firmware does not have them
)

// readView asks a panel that has just answered for the outage schedule and the
// weather. During an alert this waits. The last ones stay, and their readers look
// at the age.
func (f *Fleet) readView(ctx context.Context, index int) {
	now := time.Now()
	f.mu.RLock()
	next := f.entries[index].nextView
	f.mu.RUnlock()
	if _, isCalm := f.calm(index); !isCalm || now.Before(next) {
		return
	}
	view, err := f.client.View(ctx, f.panels[index])
	f.mu.Lock()
	defer f.mu.Unlock()
	entry := &f.entries[index]
	entry.nextView = now.Add(viewEvery)
	if err != nil {
		slog.Debug("the schedule was not read", "panel", entry.Name, "error", err)
		if errors.Is(err, panel.ErrRefused) {
			entry.nextView = now.Add(retryView)
		}
		return
	}
	entry.View = view
}
