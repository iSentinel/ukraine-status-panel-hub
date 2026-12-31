package fleet

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/copies"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/panel"
)

const (
	copyEvery  = 24 * time.Hour // between two requests for the settings
	retryCopy  = time.Hour      // after a failure
	notWritten = "not-written"  // the Hub could not save the copy
	hasSecret  = "has-secret"   // the panel sent a password or a key
)

// Copies saves the settings of the panels. copies.Store is the real one.
type Copies interface {
	Save(panel string, settings []byte, now time.Time) error
}

// Copied says how the last request for the settings of a panel went.
type Copied struct {
	Time   time.Time `json:"time"`
	Reason string    `json:"reason"` // why there is no copy, or ""
}

// isDue says whether the settings are to be read again.
func (c *Copied) isDue(now time.Time) bool {
	if c == nil {
		return true
	}
	wait := copyEvery
	if c.Reason != "" {
		wait = retryCopy
	}
	return now.Sub(c.Time) >= wait
}

// copySettings saves the settings of a panel that has just answered, once a
// day. The answer takes some memory of the panel, so during an alert, or
// while its state is not known, the copy waits. It is a step of the loop, see
// show.
func (f *Fleet) copySettings(ctx context.Context, index int, alert string) {
	target, now := f.panels[index], time.Now()
	f.mu.RLock()
	last := f.entries[index].Copied
	f.mu.RUnlock()
	if f.copies == nil || alert != "clear" || !last.isDue(now) {
		return
	}
	next := &Copied{Time: now}
	settings, err := f.client.Settings(ctx, target)
	if err != nil {
		next.Reason = reasonOf(err)
	} else if err = f.copies.Save(target.Name, settings, now); errors.Is(err, copies.ErrNotSettings) {
		next.Reason = reasonOf(panel.ErrBadAnswer)
	} else if errors.Is(err, copies.ErrSecret) {
		next.Reason = hasSecret
	} else if err != nil {
		next.Reason = notWritten
	}
	if err != nil {
		slog.Warn("the settings were not copied", "panel", target.Name, "error", err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.entries[index].Copied = next
}
