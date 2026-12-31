package fleet

import (
	"context"
	"errors"
	"fmt"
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

// errSave marks a failure of the Hub and not of the panel.
var errSave = errors.New("the copy was not saved")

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
// while its state is not known, the copy waits.
func (f *Fleet) copySettings(ctx context.Context, index int) {
	target, now := f.panels[index], time.Now()
	_, isCalm := f.calm(index)
	f.mu.RLock()
	last := f.entries[index].Copied
	f.mu.RUnlock()
	if f.copies == nil || !isCalm || !last.isDue(now) {
		return
	}
	next := &Copied{Time: now}
	settings, err := f.client.Settings(ctx, target)
	if err == nil {
		if err = f.copies.Save(target.Name, settings, now); err != nil {
			err = fmt.Errorf("%w: %w", errSave, err)
		}
	}
	if err != nil {
		next.Reason = settingsReason(err)
		slog.Warn("the settings were not copied", "panel", target.Name, "error", err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.entries[index].Copied = next
}

// settingsReason turns a failure with settings into a word for the page.
func settingsReason(err error) string {
	switch {
	case errors.Is(err, copies.ErrNotSettings):
		return reasonOf(panel.ErrBadAnswer)
	case errors.Is(err, copies.ErrSecret):
		return hasSecret
	case errors.Is(err, errSave):
		return notWritten
	default:
		return reasonOf(err)
	}
}
