// Package fleet keeps the last known state of every panel and a short list
// of what happened to them. A History can keep both over a restart of the Hub.
package fleet

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/config"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/panel"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/values"
)

const (
	// Interval is the time between two requests to one panel. A panel has
	// little memory, and its alert checks must not wait for the Hub.
	Interval = time.Minute
	// missesToOffline is how many requests in a row must fail before a panel
	// counts as not answering: one lost request is normal on Wi-Fi.
	missesToOffline = 2
	// MaxEvents limits the list of events; the oldest ones are dropped.
	MaxEvents = 200
	// How far the uptime of a panel may be behind the clock without a restart,
	// in seconds: an answer can take some of them, and in a long silence the
	// clock of the panel can be a little slow.
	minSlack, maxSlack = 10, 60
	// calmFor is how long "no alert" is believed for changes that can wait. The
	// panels of a group take turns, and a slow one delays those after it.
	calmFor = 30 * time.Second
	// renewEvents is how often the same list of events is sent again: a panel
	// drops its list after a day, or earlier when alerts need the memory.
	renewEvents = time.Hour
)

// State says whether a panel can be read.
type State string

// The states of a panel.
const (
	Waiting State = "waiting" // not known yet
	Online  State = "online"
	Offline State = "offline" // does not answer, or its answer is of no use
)

// EventKind says what happened to a panel.
type EventKind string

// The events.
const (
	WentOffline EventKind = "offline"
	CameBack    EventKind = "online"
	Restarted   EventKind = "restart"  // Detail: the reason
	NewFirmware EventKind = "firmware" // Detail: the new version
)

// Event is one line of the list "what happened".
type Event struct {
	Time   time.Time `json:"time"`
	Panel  string    `json:"panel"`
	Kind   EventKind `json:"kind"`
	Detail string    `json:"detail"`
}

// Entry is what the Hub knows about one panel.
type Entry struct {
	Name     string        `json:"name"`
	Host     string        `json:"host"`
	State    State         `json:"state"`
	Reason   string        `json:"reason"`   // why the last request failed, or ""
	Seen     *time.Time    `json:"seen"`     // the last good answer, or nothing
	Status   *panel.Status `json:"status"`   // from the last good answer, or nothing
	Shown    *Shown        `json:"shown"`    // the last values sent to it, or nothing
	Events   *Events       `json:"calendar"` // the last list of events sent, or nothing
	Copied   *Copied       `json:"settings"` // the last copy of its settings, or nothing
	Together *Together     `json:"together"` // the group of the panel, or nothing
	View     *panel.View   `json:"view"`     // its last schedule and weather, or nothing
	nextView time.Time     // when to ask for them again
	notices  []notice      // messages that wait for the panel
	misses   int           // failed requests in a row
}

// Events says what became of the last list of calendar events for a panel.
type Events struct {
	Count  int    `json:"count"`
	Reason string `json:"reason"` // why the panel did not take it, or ""

	list string
	at   time.Time
}

// Shown says which values a panel took from the Hub last. It is no proof of
// what is on the screen: a panel may drop them when alerts need the memory.
type Shown struct {
	Source string `json:"source"`
	// Reason is empty while the panel has the values and they are fresh.
	// Otherwise: why it did not take them, or shownOld, or shownUnknown.
	Reason string `json:"reason"`

	freshUntil, end time.Time // then they are old; then they are gone
}

// Reasons of Shown that are not failures.
const (
	shownOld     = "old"     // too old, the panel shows them in grey
	shownUnknown = "unknown" // the panel restarted or did not answer since
)

// Client talks to one panel. panel.Client is the real one.
type Client interface {
	Read(ctx context.Context, target config.Panel) (panel.Status, error)
	Show(ctx context.Context, target config.Panel, body []byte) error
	SendEvents(ctx context.Context, target config.Panel, list string) error
	Settings(ctx context.Context, target config.Panel) ([]byte, error)
	Change(ctx context.Context, target config.Panel, body []byte) error
	Turn(ctx context.Context, target config.Panel, screen string) error
	View(ctx context.Context, target config.Panel) (*panel.View, error)
	Notify(ctx context.Context, target config.Panel, text string) error
}

// Board says what a panel shows now. values.Board is the real one.
type Board interface {
	Next(panel string, now time.Time) values.Turn
}

// Calendars makes the list of events for a panel; it is empty when there is
// nothing to send. calendar.Board is the real one.
type Calendars interface {
	List(panel string, now time.Time) string
}

// History keeps every request and every event. history.Store is the real one.
type History interface {
	Poll(name string, status *panel.Status, now time.Time) // nil: no good answer
	Event(event Event)
	Events() []Event // from before the start, the oldest first
}

// Fleet is the list of panels with their states.
type Fleet struct {
	panels    []config.Panel
	client    Client
	board     Board
	calendars Calendars
	history   History
	copies    Copies   // nil: no copies of the settings are wanted
	groups    []*group // panels that work together

	mu      sync.RWMutex // guards the two lists below
	entries []Entry
	events  []Event // the oldest first
}

// New makes the list. Nothing is asked before Run.
func New(panels []config.Panel, client Client, board Board, calendars Calendars, history History, copies Copies) *Fleet {
	fleet := &Fleet{panels: panels, client: client, board: board, calendars: calendars,
		history: history, copies: copies, events: limited(history.Events())}
	for _, target := range panels {
		fleet.entries = append(fleet.entries,
			Entry{Name: target.Name, Host: target.Host, State: Waiting})
	}
	return fleet
}

// Run asks every panel once per Interval until ctx ends. Every group, and
// every panel without one, has its own loop, so a panel that does not answer
// delays only those it works together with.
func (f *Fleet) Run(ctx context.Context) {
	var loops sync.WaitGroup
	for _, one := range f.allLoops() {
		loops.Go(func() { f.watch(ctx, one) })
	}
	loops.Wait()
}

// watch is the loop of a group. A panel never gets two requests at a time.
func (f *Fleet) watch(ctx context.Context, g *group) {
	ticker := time.NewTicker(Interval)
	defer ticker.Stop()
	for {
		answers := make([]bool, len(f.panels))
		each(g.members, func(index int) { answers[index] = f.poll(ctx, index) })
		if ctx.Err() == nil {
			f.turnTogether(ctx, g)
			each(g.members, func(index int) {
				if answers[index] {
					f.feed(ctx, index)
				}
			})
			f.shareSettings(ctx, g)
			if g.turnNow {
				// New settings: do not wait for the next minute. Then once more:
				// a turn that begins with a request shows the next request
				// already a small difference between the clocks.
				f.turnTogether(ctx, g)
				g.turnNow = true
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// poll asks a panel for its state and says whether it has answered.
func (f *Fleet) poll(ctx context.Context, index int) bool {
	name := f.panels[index].Name
	status, err := f.client.Read(ctx, f.panels[index])
	if ctx.Err() != nil {
		return false // the Hub stops: this is not a failure of the panel
	}
	if err != nil {
		f.history.Poll(name, nil, time.Now())
		f.failed(index, err, time.Now())
		return false
	}
	f.history.Poll(name, &status, time.Now())
	f.answered(index, status, time.Now())
	return true
}

// feed gives a panel that has just answered everything the Hub has for it.
func (f *Fleet) feed(ctx context.Context, index int) {
	f.sendNotice(ctx, index)
	f.show(ctx, index)
	f.sendEvents(ctx, index)
	f.copySettings(ctx, index)
	f.readView(ctx, index)
}

// show sends the next values to a panel.
func (f *Fleet) show(ctx context.Context, index int) {
	target := f.panels[index]
	now := time.Now()
	turn := f.board.Next(target.Name, now)
	if turn.Source == "" {
		return
	}
	freshUntil := now.Add(turn.Fresh)
	shown := &Shown{Source: turn.Source, freshUntil: freshUntil, end: freshUntil.Add(turn.Keep)}
	if err := f.client.Show(ctx, target, turn.Body); err != nil {
		shown.Reason = reasonOf(err)
		slog.Debug("values not taken", "panel", target.Name, "source", turn.Source, "error", err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.entries[index].Shown = shown
}

// sendEvents gives a panel its list of events when the list has changed or
// is due again.
func (f *Fleet) sendEvents(ctx context.Context, index int) {
	target, now := f.panels[index], time.Now()
	list := f.calendars.List(target.Name, now)
	f.mu.RLock()
	last := f.entries[index].Events
	f.mu.RUnlock()
	if list == "" || last != nil && last.list == list && now.Sub(last.at) < last.wait() {
		return
	}
	sent := &Events{list: list, at: now}
	if text := strings.TrimSpace(list); text != "" {
		sent.Count = strings.Count(text, "\n") + 1
	}
	if err := f.client.SendEvents(ctx, target, list); err != nil {
		sent.Reason = reasonOf(err)
		slog.Debug("events not taken", "panel", target.Name, "error", err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.entries[index].Events = sent
}

// wait is the time before the same list is sent again. A panel that was busy
// or did not answer gets it a minute later, one that refuses it does not.
func (e *Events) wait() time.Duration {
	if e.Reason == "busy" || e.Reason == "no-answer" {
		return 0
	}
	return renewEvents
}

// answered stores a good answer and notes what has changed since the last one.
func (f *Fleet) answered(index int, status panel.Status, now time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	entry := &f.entries[index]
	if entry.State == Offline {
		f.note(now, entry.Name, CameBack, "")
	}
	if old := entry.Status; old != nil {
		if HasRestarted(*old, status, now.Sub(*entry.Seen)) {
			f.note(now, entry.Name, Restarted, status.Restart)
			entry.Shown, entry.Events = nil, nil // a panel keeps neither over a restart
			entry.nextView = time.Time{}         // maybe it has another firmware now
		}
		if old.Version != status.Version || old.Build != status.Build {
			f.note(now, entry.Name, NewFirmware, status.Version)
		}
	}
	entry.State, entry.Reason, entry.misses = Online, "", 0
	entry.Seen, entry.Status = &now, &status
}

// failed stores a request without a good answer. The last good values stay,
// except the alert: an old alert state must not look like the state of now.
func (f *Fleet) failed(index int, err error, now time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	entry := &f.entries[index]
	entry.Reason = reasonOf(err)
	entry.misses++
	if entry.Shown != nil && entry.Shown.Reason == "" {
		old := *entry.Shown // a copy, as with the status below
		old.Reason = shownUnknown
		entry.Shown = &old
	}
	if entry.Status != nil {
		old := *entry.Status // a copy: the page may be reading the first one
		old.Alert = "unknown"
		entry.Status = &old
	}
	slog.Debug("panel not read", "panel", entry.Name, "error", err)
	if entry.misses >= missesToOffline && entry.State != Offline {
		entry.State = Offline
		f.note(now, entry.Name, WentOffline, entry.Reason)
	}
}

// note adds an event. The caller holds the lock.
func (f *Fleet) note(now time.Time, name string, kind EventKind, detail string) {
	slog.Info("panel event", "panel", name, "event", kind, "detail", detail)
	event := Event{now, name, kind, detail}
	f.history.Event(event)
	f.events = limited(append(f.events, event))
}

// limited keeps the newest events.
func limited(events []Event) []Event {
	if len(events) <= MaxEvents {
		return events
	}
	return append([]Event(nil), events[len(events)-MaxEvents:]...)
}

// Snapshot returns copies of the panels and of the events, the oldest first.
func (f *Fleet) Snapshot(now time.Time) ([]Entry, []Event) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	entries := append([]Entry{}, f.entries...)
	for i := range entries {
		entries[i].Shown = entries[i].Shown.at(now)
	}
	return entries, append([]Event{}, f.events...)
}

// at tells what has become of the values by now: nothing after their end.
func (s *Shown) at(now time.Time) *Shown {
	if s == nil || !now.Before(s.end) {
		return nil
	}
	aged := *s
	if aged.Reason == "" && !now.Before(s.freshUntil) {
		aged.Reason = shownOld
	}
	return &aged
}

// HasRestarted compares two answers of a panel that are `between` apart.
// Without a restart its uptime grows by the same time. After one it cannot be
// longer than `between`, but it may well be larger than before: a panel that
// had run for 30 s and started again 50 s ago.
func HasRestarted(old, status panel.Status, between time.Duration) bool {
	passed := int64(between.Seconds())
	slack := min(minSlack+int64(between.Minutes()), maxSlack)
	return status.Uptime < old.Uptime ||
		status.Uptime <= passed && status.Uptime+slack < old.Uptime+passed
}

// reasonOf gives the short name of a failure; the page has the full text.
func reasonOf(err error) string {
	switch {
	case errors.Is(err, panel.ErrLogin):
		return "login"
	case errors.Is(err, panel.ErrRefused):
		return "refused"
	case errors.Is(err, panel.ErrOff):
		return "off"
	case errors.Is(err, panel.ErrBusy):
		return "busy"
	case errors.Is(err, panel.ErrBadAnswer):
		return "bad-answer"
	default:
		return "no-answer"
	}
}
