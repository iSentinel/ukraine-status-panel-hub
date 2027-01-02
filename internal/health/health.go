// Package health finds out when a panel was without its network, and why. It
// asks the panels nothing in addition: it reads the answers that the Hub gets
// once a minute. Most losses are shorter than that, but the panels remember
// them.
package health

import (
	"sync"
	"time"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/fleet"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/panel"
)

// Kind says what went wrong.
type Kind string

// The kinds. The panel itself reports all but Silent.
const (
	Wifi    Kind = "wifi"    // the panel was not in the home network
	Checks  Kind = "checks"  // it was, but alert checks got no answer
	Memory  Kind = "memory"  // no memory for an alert check
	Silent  Kind = "silent"  // the Hub got no good answer; Detail: why
	Restart Kind = "restart" // the panel started again; Detail: why
)

// Incident is one thing that went wrong. It holds facts only.
type Incident struct {
	Time    time.Time `json:"time"` // when it began; with Count: when the Hub learned of it
	Panel   string    `json:"panel"`
	Kind    Kind      `json:"kind"`
	Seconds float64   `json:"seconds,omitempty"` // how long it was; 0: not known
	Detail  string    `json:"detail,omitempty"`
	Reason  int64     `json:"reason,omitempty"` // the code of Wi-Fi, 0: not known
	Signal  int       `json:"signal,omitempty"` // dBm, seen soon after it; 0: not known
	Count   int       `json:"count,omitempty"`  // so many with an unknown time
}

// end is when it was over.
func (i *Incident) end() time.Time {
	return i.Time.Add(time.Duration(i.Seconds * float64(time.Second)))
}

// Keeper stores the incidents. history.Store is the real one.
type Keeper interface {
	Incident(Incident)
	// HasIncident says whether there is one of this kind within some time.
	HasIncident(name string, kind Kind, at time.Time, within time.Duration) bool
}

const (
	// A panel tells the uptime in whole seconds and may answer some seconds
	// late, so the same loss seems to begin at a slightly different time.
	sameTime = 15 * time.Second
	// clockError is how much the clock of a panel may run away in all the time
	// since a loss: one part of so many.
	clockError = 10000
	// calmMemory joins checks without memory that come one after another.
	calmMemory = 5 * time.Minute
)

// watched is what is known about one panel.
type watched struct {
	status *panel.Status // the last good answer
	at     time.Time     // and its time
	failed time.Time     // the first failed request in a row
	silent string        // why there is no answer; "": it counts as online
}

// Watcher turns the answers of the panels into incidents.
type Watcher struct {
	keep Keeper

	mu     sync.Mutex
	panels map[string]*watched
}

// New makes a watcher.
func New(keep Keeper) *Watcher { return &Watcher{keep: keep, panels: map[string]*watched{}} }

// of gives what is known about a panel. The caller holds the lock.
func (w *Watcher) of(name string) *watched {
	if w.panels[name] == nil {
		w.panels[name] = &watched{}
	}
	return w.panels[name]
}

// Poll takes one request to a panel. status is nil when it failed.
func (w *Watcher) Poll(name string, status *panel.Status, now time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	known := w.of(name)
	if status == nil {
		if known.failed.IsZero() {
			known.failed = now
		}
		return
	}
	if known.silent != "" {
		w.keep.Incident(Incident{Time: known.failed, Panel: name, Kind: Silent, Seconds: now.Sub(known.failed).Seconds(), Detail: known.silent, Signal: signalOf(status)})
	}
	before := known.before(status, now)
	w.losses(name, &before, status, now)
	w.checks(name, status, now)
	last := *status
	last.Network.KeepKnown(&before)
	*known = watched{status: &last, at: now}
}

// Event takes what the Hub noticed. It comes after the Poll that it is about.
func (w *Watcher) Event(event fleet.Event) {
	w.mu.Lock()
	defer w.mu.Unlock()
	known := w.of(event.Panel)
	switch event.Kind {
	case fleet.WentOffline:
		known.silent = event.Detail
	case fleet.Restarted:
		if known.status != nil {
			w.keep.Incident(Incident{Time: began(event.Time, known.status, 0), Panel: event.Panel, Kind: Restart, Detail: event.Detail})
		}
	}
}

// before gives what the panel had counted before this answer: zero after a
// restart, and nothing known when the Hub has no answer yet.
func (k *watched) before(status *panel.Status, now time.Time) panel.Network {
	if k.status == nil {
		return panel.Network{}
	}
	if fleet.HasRestarted(*k.status, *status, now.Sub(k.at)) {
		return panel.NoLosses()
	}
	return k.status.Network
}

// losses takes over the times without Wi-Fi that are new. A panel remembers
// the last ones only; of the others just the number is known.
func (w *Watcher) losses(name string, before *panel.Network, status *panel.Status, now time.Time) {
	var added []Incident
	for _, loss := range status.Network.Losses() {
		next := Incident{Panel: name, Kind: Wifi, Seconds: loss.Length.Seconds(), Reason: loss.Reason, Signal: signalOf(status)}
		if w.isNew(&next, loss.At, status, now, sameTime) {
			added = append(added, next) // kept later: two of one answer are never the same
		}
	}
	count := status.Network.NewDrops(before)
	if before.Drops.Count != nil && len(status.Network.Drops.Last) > 0 && count >= 0 && count < len(added) {
		added = added[len(added)-count:] // the older ones were counted before their times came
	}
	for _, next := range added {
		w.keep.Incident(next)
	}
	missing := max(0, count-len(added)) + status.Network.NewUntimed(before)
	if missing > 0 {
		w.keep.Incident(Incident{Time: now, Panel: name, Kind: Wifi, Count: missing, Signal: signalOf(status)})
	}
}

// checks takes over the last time without answers to alert checks, once it is
// over, and the last check that had no memory.
func (w *Watcher) checks(name string, status *panel.Status, now time.Time) {
	if link := status.Network.Link; link.State == "healthy" && link.Last.Ms > 0 {
		next := Incident{Panel: name, Kind: Checks, Seconds: float64(link.Last.Ms) / 1000, Detail: "server", Signal: signalOf(status)}
		switch {
		case link.Last.Home > 0:
			next.Detail = "home"
		case link.Last.Internet > 0:
			next.Detail = "internet"
		}
		if w.isNew(&next, link.Last.At, status, now, sameTime) {
			w.keep.Incident(next)
		}
	}
	if skip := status.Network.Skip; skip != nil && skip.GoodAfterMs > 0 {
		next := Incident{Panel: name, Kind: Memory, Seconds: float64(skip.GoodAfterMs) / 1000}
		if w.isNew(&next, skip.At, status, now, calmMemory) {
			w.keep.Incident(next)
		}
	}
}

// isNew sets the time of an incident that began at this uptime. It says false
// when that one is known or makes no sense.
func (w *Watcher) isNew(next *Incident, at int64, status *panel.Status, now time.Time, within time.Duration) bool {
	if at < 0 || at > status.Uptime || next.Seconds < 0 || next.Seconds > float64(status.Uptime-at)+1 {
		return false
	}
	next.Time = began(now, status, at)
	return !w.keep.HasIncident(next.Panel, next.Kind, next.Time, within+now.Sub(next.Time)/clockError)
}

// began turns an uptime of the panel into a time of the Hub.
func began(now time.Time, status *panel.Status, at int64) time.Time {
	return now.Add(-time.Duration(status.Uptime-at) * time.Second).Truncate(time.Second)
}

// signalOf gives the strength of the signal, 0 when it is not known.
func signalOf(status *panel.Status) int {
	if status.Signal == nil {
		return 0
	}
	return *status.Signal
}
