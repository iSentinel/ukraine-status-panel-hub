package fleet

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/config"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/panel"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/values"
)

var start = time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)

// one makes a fleet of a single panel that is not asked by itself.
func one() *Fleet {
	return New([]config.Panel{{Name: "Kitchen", Host: "a"}}, nil, nil, nil, &noHistory{}, nil)
}

// good is an answer of a panel that works for `uptime` seconds.
func good(uptime int64) panel.Status {
	return panel.Status{Alert: "active", Version: "0.6.2", Uptime: uptime, Restart: "power"}
}

// kinds lists the events of a fleet in short.
func kinds(f *Fleet) string {
	_, events := f.Snapshot(start)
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
	entries, _ := f.Snapshot(start)
	if entries[0].State != Online || kinds(f) != "" {
		t.Errorf("state %s, events %q", entries[0].State, kinds(f))
	}
	if entries[0].Status.Alert != "unknown" || entries[0].Status.Version != "0.6.2" {
		t.Errorf("the alert must be unknown, the rest kept: %+v", entries[0].Status)
	}
	f.answered(0, good(220), start.Add(2*time.Minute))
	f.failed(0, panel.ErrNoAnswer, start.Add(3*time.Minute))
	if entries, _ = f.Snapshot(start); entries[0].State != Online {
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
	if entries, _ := f.Snapshot(start); entries[0].Reason != "" || entries[0].State != Online {
		t.Errorf("still marked: %+v", entries[0])
	}
}

func TestPanelThatNeverAnswered(t *testing.T) {
	f := one()
	f.failed(0, panel.ErrNoAnswer, start)
	f.failed(0, panel.ErrNoAnswer, start)
	entries, _ := f.Snapshot(start)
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
		"restart soon after a start":  {30, 50, time.Minute, true},
		"no restart after a start":    {30, 82, time.Minute, false}, // the first answer came late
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
	for i := range MaxEvents + 50 {
		f.note(start, "Kitchen", Restarted, fmt.Sprint(i))
	}
	_, events := f.Snapshot(start)
	if len(events) != MaxEvents || events[0].Detail != "50" {
		t.Errorf("%d events, the first is %q", len(events), events[0].Detail)
	}
}

// slowReader never answers for the panel "stuck" and counts the others.
type slowReader struct {
	asked  chan string
	shown  []string // what the panel "fine" has got
	busy   error    // its answer to the values
	events []string // the lists of events it has got
}

// turns is a board with values for one panel only.
type turns struct{}

func (turns) Next(name string, _ time.Time) values.Turn {
	if name != "fine" {
		return values.Turn{}
	}
	return values.Turn{Source: "ups", Body: []byte("{}"), Fresh: 3 * time.Minute}
}

func (r *slowReader) Show(_ context.Context, target config.Panel, body []byte) error {
	r.shown = append(r.shown, target.Name+string(body))
	return r.busy
}

func (r *slowReader) SendEvents(_ context.Context, target config.Panel, list string) error {
	r.events = append(r.events, target.Name+": "+list)
	return r.busy
}

func (*slowReader) Change(context.Context, config.Panel, []byte) error { return nil }

func (*slowReader) Turn(context.Context, config.Panel, string) error { return nil }

func (*slowReader) View(context.Context, config.Panel) (*panel.View, error) {
	return nil, panel.ErrRefused // old firmware
}

func (*slowReader) Notify(context.Context, config.Panel, string) error { return nil }

func (*slowReader) Settings(context.Context, config.Panel) ([]byte, error) { return nil, nil }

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
		f := New([]config.Panel{{Name: "stuck"}, {Name: "fine"}}, reader, turns{}, &lists{}, &noHistory{}, nil)
		ctx, cancel := context.WithTimeout(context.Background(), 10*Interval+time.Second)
		defer cancel()
		f.Run(ctx)
		if len(reader.asked) != 11 { // at the start and ten more times
			t.Errorf("asked %d times", len(reader.asked))
		}
		if entries, _ := f.Snapshot(time.Now()); entries[0].State != Waiting {
			t.Error("stopping the Hub must not count as a failure of a panel")
		} else if entries[0].Shown != nil || entries[1].Shown.Source != "ups" || entries[1].Shown.Reason != "off" {
			t.Errorf("wrong values sent: %+v", entries[1].Shown)
		}
		if len(reader.shown) != 11 || reader.shown[0] != "fine{}" {
			t.Errorf("sent %v", reader.shown)
		}
	})
}

// oneTurn is a board that has values only once: fresh for 3 minutes, then
// shown as old ones for 2 more.
type oneTurn struct{ used bool }

func (o *oneTurn) Next(string, time.Time) values.Turn {
	if o.used {
		return values.Turn{}
	}
	o.used = true
	return values.Turn{Source: "ups", Body: []byte("{}"), Fresh: 3 * time.Minute, Keep: 2 * time.Minute}
}

// TestShownValuesEnd: without new values the page must not go on saying that
// the panel shows the last ones.
func TestShownValuesEnd(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := New([]config.Panel{{Name: "Kitchen"}}, &slowReader{}, &oneTurn{}, &lists{}, &noHistory{}, nil)
		reason := func() string {
			entries, _ := f.Snapshot(time.Now())
			if entries[0].Shown == nil {
				return "nothing"
			}
			return entries[0].Shown.Reason
		}
		begin := time.Now()
		f.answered(0, good(100), begin)
		f.show(t.Context(), 0)
		for _, step := range []struct {
			after time.Duration
			want  string
		}{{0, ""}, {179, ""}, {180, "old"}, {299, "old"}, {300, "nothing"}} {
			time.Sleep(time.Until(begin.Add(step.after * time.Second)))
			f.show(t.Context(), 0) // there is no replacement
			if got := reason(); got != step.want {
				t.Errorf("after %d s: %q, want %q", step.after, got, step.want)
			}
		}
	})
}

func TestShownValuesAfterLossAndRestart(t *testing.T) {
	f := New([]config.Panel{{Name: "Kitchen"}}, &slowReader{}, &oneTurn{}, &lists{}, &noHistory{}, nil)
	now := time.Now()
	f.answered(0, good(1000), now)
	f.show(t.Context(), 0)
	f.failed(0, panel.ErrNoAnswer, now)
	if entries, _ := f.Snapshot(now); entries[0].Shown == nil || entries[0].Shown.Reason != "unknown" {
		t.Errorf("after a lost request: %+v", entries[0].Shown)
	}
	f.answered(0, good(5), now.Add(time.Minute))
	if entries, _ := f.Snapshot(now); entries[0].Shown != nil {
		t.Errorf("after a restart: %+v", entries[0].Shown)
	}
}

// lists is a set of calendars with one list for every panel.
type lists struct{ text string }

func (l *lists) List(string, time.Time) string { return l.text }

func TestEventsAreSentWhenNeeded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client, calendars := &slowReader{}, &lists{}
		f := New([]config.Panel{{Name: "Kitchen"}}, client, turns{}, calendars, &noHistory{}, nil)
		uptime := int64(1000)
		// step lets time pass, then the panel answers and gets its list.
		step := func(name string, after time.Duration, want int) {
			t.Helper()
			time.Sleep(after)
			uptime += int64(after.Seconds())
			f.answered(0, good(uptime), time.Now())
			client.events = nil
			f.sendEvents(t.Context(), 0)
			if len(client.events) != want {
				t.Errorf("%s: sent %d times", name, len(client.events))
			}
		}
		step("no calendar was read", 0, 0)
		calendars.text = "a\nb"
		step("the first list", time.Minute, 1)
		if entries, _ := f.Snapshot(time.Now()); entries[0].Events.Count != 2 {
			t.Errorf("wrong count: %+v", entries[0].Events)
		}
		step("the same list", time.Minute, 0)
		step("the same list an hour later", time.Hour, 1)
		calendars.text = "\n"
		step("no events any more", time.Minute, 1)
		client.busy = panel.ErrBusy
		calendars.text = "c"
		step("the panel is busy", time.Minute, 1)
		client.busy = panel.ErrRefused
		step("a minute later it refuses", time.Minute, 1)
		step("it is not asked every minute", time.Minute, 0)
		uptime = 0
		step("after a restart", time.Minute, 1)
	})
}

// noHistory counts what it would have to keep.
type noHistory struct {
	mu              sync.Mutex
	polls, failures int
	events, before  []Event
}

func (h *noHistory) Poll(_ string, status *panel.Status, _ time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.polls++
	if status == nil {
		h.failures++
	}
}
func (h *noHistory) Event(event Event) { h.events = append(h.events, event) }
func (h *noHistory) Events() []Event   { return h.before }

// lostReader answers nothing.
type lostReader struct{ slowReader }

func (*lostReader) Read(context.Context, config.Panel) (panel.Status, error) {
	return panel.Status{}, panel.ErrNoAnswer
}

func TestHistoryGetsEverything(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		history := &noHistory{before: []Event{{Panel: "Kitchen", Kind: CameBack}}}
		f := New([]config.Panel{{Name: "Kitchen"}}, &lostReader{}, turns{}, &lists{}, history, nil)
		ctx, cancel := context.WithTimeout(t.Context(), 2*Interval+time.Second)
		defer cancel()
		f.Run(ctx)
		if history.polls != 3 || history.failures != 3 || len(history.events) != 1 {
			t.Errorf("wrong history: %+v", history)
		}
		if kinds(f) != "online: offline:no-answer " {
			t.Errorf("events %q", kinds(f))
		}
	})
}
