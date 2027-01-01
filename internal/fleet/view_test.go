package fleet

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/config"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/panel"
)

// windowed is a panel with a schedule; only the two requests below matter.
type windowed struct {
	Client
	alert  string
	err    error
	uptime int64
	asked  int
}

func (w *windowed) View(context.Context, config.Panel) (*panel.View, error) {
	w.asked++
	return &panel.View{Minute: w.asked}, w.err
}

// minutes lets the panel answer once a minute for a while.
func (w *windowed) minutes(f *Fleet, count int) {
	for range count {
		w.uptime += 60
		f.answered(0, panel.Status{Alert: w.alert, Uptime: w.uptime}, time.Now())
		f.readView(context.Background(), 0)
		time.Sleep(time.Minute)
	}
}

func TestView(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := &windowed{alert: "clear"}
		f := New([]config.Panel{{Name: "a"}}, w, turns{}, &lists{}, &noHistory{}, nil)
		check := func(what string, asked int) {
			t.Helper()
			if w.asked != asked {
				t.Errorf("%s: %d requests instead of %d", what, w.asked, asked)
			}
		}
		w.minutes(f, 10)
		check("every five minutes", 2)
		w.alert = "active"
		w.minutes(f, 30)
		check("none during an alert", 2)
		w.alert, w.err = "clear", panel.ErrRefused
		w.minutes(f, 60)
		check("once an hour after a refusal", 3)
		if entries, _ := f.Snapshot(time.Now()); entries[0].View == nil || entries[0].View.Minute != 2 {
			t.Errorf("the last view is lost: %+v", entries[0].View)
		}
		w.minutes(f, 1)
		w.uptime, w.err = 0, nil
		w.minutes(f, 1)
		check("again after a restart", 5)
		w.err = panel.ErrNoAnswer
		w.minutes(f, 15)
		check("soon after a failure", 8)
	})
}
