package fleet

import (
	"context"
	"log/slog"
	"time"
)

const (
	viewEvery = 5 * time.Minute // between two requests for the schedule and the weather
	retryView = time.Hour       // after a failure; old firmware always refuses
)

// readView asks a panel that has just answered for the outage schedule and the
// weather. During an alert this waits, and the last ones stay.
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
	if err != nil {
		slog.Debug("the schedule was not read", "panel", entry.Name, "error", err)
		entry.nextView = now.Add(retryView)
		return
	}
	entry.View, entry.nextView = view, now.Add(viewEvery)
}
