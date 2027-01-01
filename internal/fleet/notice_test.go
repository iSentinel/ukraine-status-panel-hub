package fleet

import (
	"context"
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/config"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/panel"
)

// board shows messages, or refuses them.
type board struct {
	Client
	err error
	got []string
}

func (b *board) Notify(_ context.Context, target config.Panel, text string) error {
	if b.err == nil {
		b.got = append(b.got, target.Name+" "+text)
	}
	return b.err
}

func TestNotices(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := &board{}
		f := New([]config.Panel{{Name: "a"}, {Name: "b"}}, b, turns{}, &lists{}, &noHistory{}, nil)
		minute := func(alert string, want ...string) {
			t.Helper()
			b.got = nil
			for i := range f.panels {
				f.answered(i, panel.Status{Alert: alert}, time.Now())
				f.sendNotice(t.Context(), i)
			}
			if !slices.Equal(b.got, want) {
				t.Errorf("got %q instead of %q", b.got, want)
			}
			time.Sleep(time.Minute)
		}
		f.Notice([]string{"b"}, "one")
		f.Notice([]string{"a", "b"}, "two")
		minute("active") // an alert comes first
		minute("clear", "a two", "b one")
		minute("clear", "b two")
		minute("clear")

		f.Notice([]string{"a"}, "again")
		b.err = errors.New("no memory")
		minute("clear")
		b.err = nil
		minute("clear", "a again")

		f.Notice([]string{"a"}, "refused")
		b.err = panel.ErrRefused
		minute("clear")
		b.err = nil
		minute("clear") // it is not sent again

		f.Notice([]string{"a"}, "late")
		time.Sleep(noticeTime)
		minute("clear")
		for range maxNotices + 3 {
			f.Notice([]string{"a"}, "many")
		}
		if count := len(f.entries[0].notices); count != maxNotices {
			t.Errorf("%d messages wait", count)
		}
	})
}
