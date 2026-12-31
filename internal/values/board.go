package values

import (
	"errors"
	"log/slog"
	"sync"
	"time"
)

// ErrUnknown: there is no source with this name.
var ErrUnknown = errors.New("no source with this name")

// Source is what the page shows about one source.
type Source struct {
	Name   string     `json:"name"`
	Screen *Screen    `json:"screen"` // the last values, or nothing
	Seen   *time.Time `json:"seen"`   // when they came
	Fresh  bool       `json:"fresh"`  // they are not too old yet
	Error  string     `json:"error"`  // why the last request failed, or ""
}

// Board keeps the last values of every source and shares them out.
type Board struct {
	show map[string][]string // panel name: names of its sources

	mu      sync.Mutex // guards everything below
	sources []Source
	last    map[string]string // panel name: the source sent last
}

// NewBoard makes an empty board. names are all sources in the order of the
// page, show says which of them each panel gets.
func NewBoard(names []string, show map[string][]string) *Board {
	board := &Board{show: show, last: map[string]string{}}
	for _, name := range names {
		board.sources = append(board.sources, Source{Name: name})
	}
	return board
}

// Put stores new values of a source.
func (b *Board) Put(name string, screen Screen, now time.Time) error {
	if err := screen.check(); err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	source := b.find(name)
	if source == nil {
		return ErrUnknown
	}
	source.Screen, source.Seen, source.Error = &screen, &now, ""
	return nil
}

// Fail notes that a source gave nothing. Its last values stay until they
// are too old.
func (b *Board) Fail(name string, err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	source := b.find(name)
	if source == nil {
		return
	}
	if source.Error == "" { // the log gets the first failure only
		slog.Warn("no values", "source", name, "error", err)
	}
	source.Error = err.Error()
}

// Turn is what a panel shows next.
type Turn struct {
	Source string        // the name of the source, or "" for nothing
	Body   []byte        // the text for the panel
	Fresh  time.Duration // how long the values are fresh from now on
	Keep   time.Duration // how long the panel then shows them as old ones
}

// Next chooses what a panel shows now. The sources take turns, but an
// urgent one is shown alone.
func (b *Board) Next(panel string, now time.Time) Turn {
	b.mu.Lock()
	defer b.mu.Unlock()
	var fresh []*Source
	for _, name := range b.show[panel] {
		source := b.find(name)
		if source == nil || secondsLeft(*source, now) < minTTL {
			continue
		}
		if source.Screen.Urgent {
			fresh = []*Source{source}
			break
		}
		fresh = append(fresh, source)
	}
	if len(fresh) == 0 {
		return Turn{}
	}
	chosen := after(fresh, b.last[panel])
	b.last[panel] = chosen.Name
	screen := *chosen.Screen
	screen.TTL = secondsLeft(*chosen, now) // the panel counts from now on
	body, err := screen.encode()
	if err != nil { // cannot happen: Put has checked a longer text
		slog.Error("the values were not sent", "source", chosen.Name, "error", err)
		return Turn{}
	}
	return Turn{chosen.Name, body, time.Duration(screen.TTL) * time.Second, time.Duration(screen.Keep) * time.Second}
}

// Snapshot returns a copy of all sources for the page.
func (b *Board) Snapshot(now time.Time) []Source {
	b.mu.Lock()
	defer b.mu.Unlock()
	copies := append([]Source{}, b.sources...)
	for i := range copies {
		copies[i].Fresh = secondsLeft(copies[i], now) > 0
	}
	return copies
}

// find returns the source with this name or nil. The caller holds the lock.
func (b *Board) find(name string) *Source {
	for i := range b.sources {
		if b.sources[i].Name == name {
			return &b.sources[i]
		}
	}
	return nil
}

// secondsLeft is how long the values of a source are still fresh.
func secondsLeft(source Source, now time.Time) int {
	if source.Screen == nil {
		return 0
	}
	return source.Screen.TTL - int(now.Sub(*source.Seen).Seconds())
}

// after returns the source that follows the one sent last, or the first one.
func after(sources []*Source, last string) *Source {
	for i, source := range sources {
		if source.Name == last {
			return sources[(i+1)%len(sources)]
		}
	}
	return sources[0]
}
