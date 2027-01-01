package fleet

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/panel"
)

const (
	maxNotices = 5                // that wait for one panel; the newest stay
	noticeTime = 10 * time.Minute // after it a message is no news any more
)

// notice is a message that waits for a panel.
type notice struct {
	text  string
	until time.Time
}

// Notice shows a message on some panels. Each gets it with its next answer: a panel never has two requests at a time.
func (f *Fleet) Notice(names []string, text string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.entries {
		entry := &f.entries[i]
		if slices.Contains(names, entry.Name) {
			entry.notices = newest(append(entry.notices, notice{text, time.Now().Add(noticeTime)}))
		}
	}
}

// sendNotice sends the oldest message that waits, when the panel has no alert.
// Others wait for the next minute: a panel shows one at a time. A message that
// fails waits too, until it is too old. One that the panel refuses is dropped.
func (f *Fleet) sendNotice(ctx context.Context, index int) {
	if _, isCalm := f.calm(index); !isCalm {
		return
	}
	next, isThere := f.takeNotice(index)
	if !isThere {
		return
	}
	if err := f.client.Notify(ctx, f.panels[index], next.text); err != nil {
		slog.Warn("a message was not shown", "panel", f.panels[index].Name, "error", err)
		if errors.Is(err, panel.ErrRefused) {
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		f.entries[index].notices = newest(append([]notice{next}, f.entries[index].notices...))
	}
}

// newest leaves only as many messages as may wait.
func newest(all []notice) []notice { return all[max(0, len(all)-maxNotices):] }

// takeNotice takes the oldest message that is still news out of the list.
func (f *Fleet) takeNotice(index int) (notice, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	entry := &f.entries[index]
	for len(entry.notices) > 0 {
		next := entry.notices[0]
		entry.notices = entry.notices[1:]
		if time.Now().Before(next.until) {
			return next, true
		}
	}
	return notice{}, false
}
