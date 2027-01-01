// Package history keeps how the panels were doing in the last 30 days: free
// memory, Wi-Fi signal, lost requests and what happened. With a folder it
// outlives a restart of the Hub: one small text file for every day.
package history

import (
	"slices"
	"sync"
	"time"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/fleet"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/health"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/panel"
)

const (
	step         = 5 * time.Minute     // of one stored point
	keep         = 30 * 24 * time.Hour // how long everything stays
	maxRead      = 400                 // points in one answer for the page
	maxIncidents = 2000                // of all panels, in memory
)

// Point sums up the requests of a few minutes.
type Point struct {
	Time   int64  `json:"t"`           // when it begins, seconds since 1970
	Heap   *int64 `json:"h,omitempty"` // the lowest free memory, bytes
	Signal *int   `json:"s,omitempty"` // the weakest Wi-Fi signal, dBm
	Asked  int    `json:"n"`           // requests to the panel
	Failed int    `json:"f,omitempty"` // those without a good answer
}

// add joins a later point to this one.
func (p *Point) add(next Point) {
	p.Heap, p.Signal = lowest(p.Heap, next.Heap), lowest(p.Signal, next.Signal)
	p.Asked += next.Asked
	p.Failed += next.Failed
}

// lowest gives the smaller number; nil is a number that is not known.
func lowest[T int | int64](a, b *T) *T {
	if a == nil || b != nil && *b < *a {
		return b
	}
	return a
}

// Store holds the history of all panels.
type Store struct {
	folder string // "" keeps everything in memory only

	mu        sync.Mutex
	points    map[string][]Point // of each panel, the oldest first
	open      map[string]Point   // the point that is still being filled
	events    []fleet.Event
	incidents []health.Incident
	failed    bool   // the last write failed; the log gets the first failure only
	day       string // the file that was written last
}

// Open reads what the folder holds. Without a folder the store is empty.
func Open(folder string, now time.Time) (*Store, error) {
	store := &Store{folder: folder, points: map[string][]Point{}, open: map[string]Point{}}
	if folder == "" {
		return store, nil
	}
	return store, store.load(now)
}

// Poll notes one request to a panel. status is nil when it failed.
func (s *Store) Poll(name string, status *panel.Status, now time.Time) {
	next := Point{Time: now.Truncate(step).Unix(), Asked: 1}
	if status == nil {
		next.Failed = 1
	} else {
		next.Heap, next.Signal = status.Heap, status.Signal
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	point, isOpen := s.open[name]
	if isOpen && point.Time != next.Time {
		s.finish(name, point, now)
		isOpen = false
	}
	if isOpen {
		point.add(next)
	} else {
		point = next
	}
	s.open[name] = point
}

// finish stores a point that is complete. The caller holds the lock.
func (s *Store) finish(name string, point Point, now time.Time) {
	oldest := now.Add(-keep).Unix()
	points := slices.DeleteFunc(s.points[name], func(p Point) bool { return p.Time < oldest })
	s.points[name] = append(points, point)
	s.write(line{Panel: name, Point: &point}, now)
}

// Event notes what happened to a panel.
func (s *Store) Event(event fleet.Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.write(line{Event: &event}, event.Time)
}

// Incident keeps what went wrong with a panel.
func (s *Store) Incident(next health.Incident) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.addIncident(next)
	s.write(line{Incident: &next}, time.Now())
}

// addIncident drops the oldest one when there are too many. The caller holds
// the lock.
func (s *Store) addIncident(next health.Incident) {
	if len(s.incidents) == maxIncidents {
		s.incidents = slices.Delete(s.incidents, 0, 1)
	}
	s.incidents = append(s.incidents, next)
}

// HasIncident says whether one of this kind is known within some time.
func (s *Store) HasIncident(name string, kind health.Kind, at time.Time, within time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.ContainsFunc(s.incidents, func(one health.Incident) bool {
		return one.Panel == name && one.Kind == kind && one.Count == 0 && one.Time.Sub(at).Abs() <= within
	})
}

// Incidents gives those since a time.
func (s *Store) Incidents(since time.Time) []health.Incident {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(s.incidents), func(one health.Incident) bool { return one.Time.Before(since) })
}

// Events returns the events from the folder, the oldest first.
func (s *Store) Events() []fleet.Event { return s.events }

// Close stores the points that are still open. Call it before the Hub stops.
func (s *Store) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for name, point := range s.open {
		s.finish(name, point, time.Now())
	}
	clear(s.open)
}

// Read gives the points of a panel for the last days and the seconds that one
// point stands for. Longer times have longer points.
func (s *Store) Read(name string, days int, now time.Time) ([]Point, int64) {
	from := now.AddDate(0, 0, -days).Unix()
	size := int64(step / time.Second)
	for int64(days)*24*3600/size > maxRead {
		size *= 2
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	all := s.points[name]
	if point, isOpen := s.open[name]; isOpen {
		all = append(all[:len(all):len(all)], point)
	}
	joined := []Point{}
	for _, point := range all {
		if point.Time < from {
			continue
		}
		point.Time -= point.Time % size
		if last := len(joined) - 1; last >= 0 && joined[last].Time == point.Time {
			joined[last].add(point)
		} else {
			joined = append(joined, point)
		}
	}
	return joined, size
}
