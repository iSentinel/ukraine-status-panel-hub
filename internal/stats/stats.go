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
	months map[string]bool // that changed after they were written
	failed bool            // the last write failed; the log gets the first failure only
}

// Open reads what the folder holds. Without a folder the store is empty.
func Open(folder string, zone *time.Location, now time.Time) (*Store, error) {
	store := &Store{folder: folder, zone: zone, days: map[string][]Day{}, last: map[string]seen{}, saved: now, months: map[string]bool{}}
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
	last := s.last[name]
	s.addTime(name, last, now)
	day := s.dayOf(name, now)
	s.last[name] = seen{now, day.Alert.begin(last.alert, alertOf(status)), day.Power.begin(last.power, outageOf(status))}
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

// addTime counts the time since the answer before. Time before midnight
// belongs to the day before. The caller holds the lock.
func (s *Store) addTime(name string, last seen, now time.Time) {
	// Whole seconds of the clock: parts of a second must not get lost.
	from, to := last.time.Unix(), now.Unix()
	if to <= from || to-from > int64(maxGap/time.Second) {
		return
	}
	year, month, date := now.In(s.zone).Date()
	midnight := time.Date(year, month, date, 0, 0, 0, 0, s.zone).Unix()
	if from < midnight {
		s.dayOf(name, last.time).add(last, midnight-from)
		from = midnight
	}
	s.dayOf(name, now).add(last, to-from)
}

// add counts seconds in which everything was as in the last answer.
func (d *Day) add(last seen, seconds int64) {
	d.Alert.add(last.alert.state, seconds)
	d.Power.add(last.power.state, seconds)
}

func (t *Total) add(now state, seconds int64) {
	if now != unknown {
		t.Known += seconds
	}
	if now == isOn {
		t.Seconds += seconds
	}
}

// begin counts an alert or an outage that has just begun, and gives what is
// known now.
func (t *Total) begin(before thing, next state) thing {
	// The Hub may start in the middle of an alert. It counts that one only
	// when the day has none yet: after a restart it would count it twice.
	isFirst := t.Count == 0 && t.Seconds == 0
	if next == isOn && (before.known == isOff || before.known == unknown && isFirst) {
		t.Count++
	}
	if next == unknown {
		return thing{next, before.known}
	}
	return thing{next, next}
}

// dayOf gives the day to count into, a new one after midnight. The caller holds
// the lock.
func (s *Store) dayOf(name string, now time.Time) *Day {
	date := s.date(now)
	days := s.days[name]
	if len(days) == 0 || days[len(days)-1].Date < date {
		oldest := s.date(now.AddDate(0, -keepMonths, 0))
		days = slices.DeleteFunc(days, func(day Day) bool { return day.Date < oldest })
		days = append(days, Day{Date: date})
		s.days[name] = days
	}
	day := &days[len(days)-1]
	s.months[monthOf(day.Date)] = true
	return day
}

// date is the day of a time at home.
func (s *Store) date(at time.Time) string { return at.In(s.zone).Format(time.DateOnly) }

// Read gives the days of a panel, the oldest first, and the day of today.
func (s *Store) Read(name string, now time.Time) ([]Day, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Day{}, s.days[name]...), s.date(now)
}
