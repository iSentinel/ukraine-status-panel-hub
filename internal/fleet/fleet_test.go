package fleet

import (
	"context"
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/config"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/panel"
)

var start = time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)

// one makes a fleet of a single panel that is not asked by itself.
func one() *Fleet { return New([]config.Panel{{Name: "Kitchen", Host: "a"}}, nil, nil) }

// good is an answer of a panel that works for `uptime` seconds.
func good(uptime int64) panel.Status {
	return panel.Status{Alert: "active", Version: "0.6.2", Uptime: uptime, Restart: "power"}
}

// kinds lists the events of a fleet in short.
func kinds(f *Fleet) string {
	_, events := f.Snapshot()
	text := ""
	for _, event := range events {
		text += fmt.Sprintf("%s:%s ", event.Kind, event.Detail)
	}
	return text
}

func TestOneLostRequestIsNotOffline(t *testing.T) {
	f := one()
	f.answered(0, good(100), start)
	f.failed(0, panel.ErrNoAnswer, start.Add(time.Minute))
	entries, _ := f.Snapshot()
	if entries[0].State != Online || kinds(f) != "" {
		t.Errorf("state %s, events %q", entries[0].State, kinds(f))
	}
	if entries[0].Status.Alert != "unknown" || entries[0].Status.Version != "0.6.2" {
		t.Errorf("the alert must be unknown, the rest kept: %+v", entries[0].Status)
	}
	f.answered(0, good(220), start.Add(2*time.Minute))
	f.failed(0, panel.ErrNoAnswer, start.Add(3*time.Minute))
	if entries, _ = f.Snapshot(); entries[0].State != Online {
		t.Error("the failures were not in a row")
	}
}

func TestOfflineAndBack(t *testing.T) {
	f := one()
	f.answered(0, good(100), start)
	for i := 1; i <= 4; i++ {
		f.failed(0, fmt.Errorf("%w: x", panel.ErrLogin), start.Add(time.Duration(i)*time.Minute))
	}
	f.answered(0, good(400), start.Add(5*time.Minute))
	if got := kinds(f); got != "offline:login online: " {
		t.Errorf("events %q", got)
	}
	if entries, _ := f.Snapshot(); entries[0].Reason != "" || entries[0].State != Online {
		t.Errorf("still marked: %+v", entries[0])
	}
}

func TestPanelThatNeverAnswered(t *testing.T) {
	f := one()
	f.failed(0, panel.ErrNoAnswer, start)
	f.failed(0, panel.ErrNoAnswer, start)
	entries, _ := f.Snapshot()
	if entries[0].State != Offline || entries[0].Status != nil || entries[0].Seen != nil {
		t.Errorf("wrong entry: %+v", entries[0])
	}
}

func TestRestarts(t *testing.T) {
	for name, test := range map[string]struct {
		before, after int64
		between       time.Duration
		want          bool
	}{
		"no restart":                  {1000, 1060, time.Minute, false},
		"clock a little slow":         {1000, 1030, time.Minute, false},
		"smaller uptime":              {1000, 5, time.Minute, true},
		"restart in a long silence":   {100, 3000, time.Hour, true},
		"long silence, no restart":    {100, 3700, time.Hour, false},
		"asked twice in a short time": {100, 100, time.Millisecond, false},
	} {
		if got := hasRestarted(good(test.before), good(test.after), test.between); got != test.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestFirmwareChange(t *testing.T) {
	f := one()
	f.answered(0, good(1000), start)
	next := good(10)
	next.Version, next.Restart = "0.7.0", "update"
	f.answered(0, next, start.Add(time.Minute))
	if got := kinds(f); got != "restart:update firmware:0.7.0 " {
		t.Errorf("events %q", got)
	}
}

func TestEventsAreLimited(t *testing.T) {
	f := one()
	for i := range maxEvents + 50 {
		f.note(start, "Kitchen", Restarted, fmt.Sprint(i))
	}
	_, events := f.Snapshot()
	if len(events) != maxEvents || events[0].Detail != "50" {
		t.Errorf("%d events, the first is %q", len(events), events[0].Detail)
	}
}

// slowReader never answers for the panel "stuck" and counts the others.
type slowReader struct {
	asked chan string
	shown []string // what the panel "fine" has got
	busy  error    // its answer to the values
}

// turns is a board with values for one panel only.
type turns struct{}

func (turns) Next(name string, _ time.Time) (string, []byte) {
	if name != "fine" {
		return "", nil
	}
	return "ups", []byte("{}")
}

func (r *slowReader) Show(_ context.Context, target config.Panel, body []byte) error {
	r.shown = append(r.shown, target.Name+string(body))
	return r.busy
}

func (r *slowReader) Read(ctx context.Context, target config.Panel) (panel.Status, error) {
	if target.Name == "stuck" {
		<-ctx.Done()
		return panel.Status{}, panel.ErrNoAnswer
	}
	r.asked <- target.Name
	return good(1), nil
}

func TestStuckPanelDoesNotDelayOthers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		reader := &slowReader{asked: make(chan string, 100), busy: panel.ErrOff}
		f := New([]config.Panel{{Name: "stuck"}, {Name: "fine"}}, reader, turns{})
		ctx, cancel := context.WithTimeout(context.Background(), 10*Interval+time.Second)
		defer cancel()
		f.Run(ctx)
		if len(reader.asked) != 11 { // at the start and ten more times
			t.Errorf("asked %d times", len(reader.asked))
		}
		if entries, _ := f.Snapshot(); entries[0].State != Waiting {
			t.Error("stopping the Hub must not count as a failure of a panel")
		} else if entries[0].Shown != nil || *entries[1].Shown != (Shown{"ups", "off"}) {
			t.Errorf("wrong values sent: %+v", entries[1].Shown)
		}
		if len(reader.shown) != 11 || reader.shown[0] != "fine{}" {
			t.Errorf("sent %v", reader.shown)
		}
	})
}
