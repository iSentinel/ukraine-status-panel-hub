package fleet

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/config"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/copies"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/panel"
)

// settingsPanel counts the requests for its settings; fault is its answer.
type settingsPanel struct {
	slowReader
	asked int
	fault error
}

func (p *settingsPanel) Settings(context.Context, config.Panel) ([]byte, error) {
	p.asked++
	return []byte("{}"), p.fault
}

// shelf counts the copies that it gets; fault is its answer.
type shelf struct {
	saved int
	fault error
}

func (s *shelf) Save(string, []byte, time.Time) error {
	s.saved++
	return s.fault
}

func TestSettingsAreCopiedOnceADay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client, store := &settingsPanel{}, &shelf{}
		f := New([]config.Panel{{Name: "Kitchen"}}, client, turns{}, &lists{}, &noHistory{}, store)
		begin := time.Now()
		for _, step := range []struct {
			name         string
			after        time.Duration
			alert        string
			panel, store error // what goes wrong
			asked        int
			reason       string
		}{
			{"alert", 0, "active", nil, nil, 0, "none"},
			{"alert not known", time.Minute, "unknown", nil, nil, 0, "none"},
			{"clear", time.Minute, "clear", nil, nil, 1, ""},
			{"a minute later", time.Minute, "clear", nil, nil, 0, ""},
			{"a day later", 24 * time.Hour, "clear", panel.ErrNoAnswer, nil, 1, "no-answer"},
			{"soon after a failure", time.Minute, "clear", nil, nil, 0, "no-answer"},
			{"an hour after a failure", time.Hour, "clear", nil, errors.New("disk full"), 1, "not-written"},
			{"other device", time.Hour, "clear", nil, copies.ErrNotSettings, 1, "bad-answer"},
			{"a password inside", time.Hour, "clear", nil, copies.ErrSecret, 1, "has-secret"},
			{"good again", time.Hour, "clear", nil, nil, 1, ""},
		} {
			time.Sleep(step.after)
			client.asked, client.fault, store.fault = 0, step.panel, step.store
			status := good(1000 + int64(time.Since(begin).Seconds()))
			status.Alert = step.alert
			f.answered(0, status, time.Now())
			f.copySettings(t.Context(), 0)
			reason := "none"
			if entries, _ := f.Snapshot(time.Now()); entries[0].Copied != nil {
				reason = entries[0].Copied.Reason
			}
			if client.asked != step.asked || reason != step.reason {
				t.Errorf("%s: asked %d times, reason %q", step.name, client.asked, reason)
			}
		}
		if store.saved != 5 {
			t.Errorf("saved %d times", store.saved)
		}
	})
}

func TestNoCopiesUnlessWanted(t *testing.T) {
	client := &settingsPanel{}
	f := New([]config.Panel{{Name: "Kitchen"}}, client, turns{}, &lists{}, &noHistory{}, nil)
	status := good(1000)
	status.Alert = "clear"
	f.answered(0, status, time.Now())
	f.copySettings(t.Context(), 0)
	if client.asked != 0 {
		t.Error("the panel was asked")
	}
}
