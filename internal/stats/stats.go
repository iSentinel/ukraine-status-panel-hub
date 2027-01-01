// Package stats counts air alerts and power outages for every day, over two
// years. It learns of them from the answers of the panels, once a minute, so
// a time may be wrong by about a minute.
package stats

import (
	"slices"
	"sync"
	"time"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/panel"
)

const (
	keepMonths = 24
	maxGap     = 3 * time.Minute  // a longer time without an answer is not known
	saveEvery  = 10 * time.Minute // the most that a power failure of the Hub takes away
)

// Total is what one day had of one thing.
type Total struct {
	Count   int   `json:"n"` // how many began
	Seconds int64 `json:"s"` // how long they were
	Known   int64 `json:"k"` // seconds for which the Hub knows the state
}

// Day is the day of one panel.
type Day struct {
	Date  string `json:"d"` // such as 2026-12-31, in the time zone of the home
	Alert Total  `json:"alert"`
	Power Total  `json:"power"` // outages
}

// state is what a panel says about one thing.
type state int

const (
	unknown state = iota
	isOff
	isOn
)

// thing is what the Hub knows about an alert or an outage now.
type thing struct {
	state state // in the last answer
	known state // the last one that was not unknown
}

// seen is the last answer of a panel.
type seen struct {
	time         time.Time
	alert, power thing
}

// Store holds the days of all panels.
type Store struct {
	folder string // "" keeps everything in memory only
	zone   *time.Location

	mu     sync.Mutex
	days   map[string][]Day // of each panel, the oldest first
	last   map[string]seen
	saved  time.Time
	failed bool // the last write failed; the log gets the first failure only
}

// Open reads what the folder holds. Without a folder the store is empty.
func Open(folder string, zone *time.Location, now time.Time) (*Store, error) {
	store := &Store{folder: folder, zone: zone, days: map[string][]Day{}, last: map[string]seen{}, saved: now}
	if folder == "" {
		return store, nil
	}
	return store, store.load(now)
}

// Poll takes one answer of a panel. status is nil when there was none.
func (s *Store) Poll(name string, status *panel.Status, now time.Time) {
	if status == nil {
		return // a short silence is bridged by the next answer
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	last, day := s.last[name], s.today(name, now)
	passed := now.Sub(last.time)
	s.last[name] = seen{now, day.Alert.add(last.alert, alertOf(status), passed), day.Power.add(last.power, outageOf(status), passed)}
	if now.Sub(s.saved) >= saveEvery {
		s.save(now)
	}
}

func alertOf(status *panel.Status) state {
	return map[string]state{"active": isOn, "clear": isOff}[status.Alert]
}

func outageOf(status *panel.Status) state {
	return map[string]state{panel.MainsOff: isOn, panel.MainsOn: isOff}[status.Mains]
}

// add counts the time since the answer before, which had the state from its
// beginning, and gives what is known now.
func (t *Total) add(before thing, next state, passed time.Duration) thing {
	if before.state != unknown && passed > 0 && passed <= maxGap {
		t.Known += int64(passed / time.Second)
		if before.state == isOn {
			t.Seconds += int64(passed / time.Second)
		}
	}
	// The Hub may start in the middle of an alert. It counts that one only
	// when the day has none yet: after a restart it would count it twice.
	if next == isOn && (before.known == isOff || before.known == unknown && t.Count == 0) {
		t.Count++
	}
	if next == unknown {
		return thing{next, before.known}
	}
	return thing{next, next}
}

// today gives the day to count into. The caller holds the lock.
func (s *Store) today(name string, now time.Time) *Day {
	date := s.date(now)
	days := s.days[name]
	if len(days) == 0 || days[len(days)-1].Date < date {
		oldest := s.date(now.AddDate(0, -keepMonths, 0))
		days = slices.DeleteFunc(days, func(day Day) bool { return day.Date < oldest })
		days = append(days, Day{Date: date})
		s.days[name] = days
	}
	return &days[len(days)-1]
}

// date is the day of a time at home.
func (s *Store) date(at time.Time) string { return at.In(s.zone).Format(time.DateOnly) }

// Read gives the days of a panel, the oldest first, and the day of today.
func (s *Store) Read(name string, now time.Time) ([]Day, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Day{}, s.days[name]...), s.date(now)
}
