package calendar

import (
	"cmp"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/config"
)

// noEvents removes the list of a panel.
const noEvents = "\n"

// Calendar is what the page shows about one calendar. It has no texts of
// events: the page may have no password.
type Calendar struct {
	Name   string     `json:"name"`
	Count  int        `json:"count"` // events in the next 30 days
	Seen   *time.Time `json:"seen"`  // when it was read last, or nothing
	Error  string     `json:"error"` // why the last request failed, or ""
	events []Event
}

// Board keeps the events of all calendars and makes the lists for the panels.
type Board struct {
	zone     *time.Location
	settings map[string]config.Calendar

	mu        sync.Mutex // guards the list below
	calendars []Calendar // sorted by name
}

// NewBoard makes a board of calendars that are not read yet.
func NewBoard(settings map[string]config.Calendar, zone *time.Location) *Board {
	board := &Board{zone: zone, settings: settings}
	for name := range settings {
		board.calendars = append(board.calendars, Calendar{Name: name})
	}
	slices.SortFunc(board.calendars, func(a, b Calendar) int { return strings.Compare(a.Name, b.Name) })
	return board
}

// put stores the events of a calendar, or why it was not read. After a
// failure the last events stay: most of them are still to come.
func (b *Board) put(name string, events []Event, err error, now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i := range b.calendars {
		calendar := &b.calendars[i]
		switch {
		case calendar.Name != name:
		case err != nil:
			if calendar.Error == "" { // the log gets the first failure only
				slog.Warn("a calendar was not read", "calendar", name, "error", err)
			}
			calendar.Error = err.Error()
		default:
			calendar.events, calendar.Seen, calendar.Error = events, &now, ""
		}
	}
}

// List makes the text for a panel: the next events of its calendars, one in
// a line. It is empty when none of them has been read yet.
func (b *Board) List(panel string, now time.Time) string {
	type entry struct {
		start time.Time
		line  string
	}
	now = now.In(b.zone)
	var entries []entry
	isRead := false
	b.mu.Lock()
	for _, calendar := range b.calendars {
		settings := b.settings[calendar.Name]
		if calendar.Seen == nil || !slices.Contains(settings.Panels, panel) {
			continue
		}
		isRead = true
		for _, event := range calendar.events {
			if !event.isOver(now) {
				start, line := event.line(now, *settings.Remind)
				entries = append(entries, entry{start, line})
			}
		}
	}
	b.mu.Unlock()
	if !isRead {
		return ""
	}
	slices.SortFunc(entries, func(a, b entry) int {
		return cmp.Or(a.start.Compare(b.start), strings.Compare(a.line, b.line))
	})
	var lines []string
	for _, next := range slices.CompactFunc(entries, func(a, b entry) bool { return a.line == b.line }) { // the same event in two calendars
		lines = append(lines, next.line)
	}
	return fit(lines)
}

// fit joins as many lines as a panel takes.
func fit(lines []string) string {
	size := -1 // the last line has no line end
	for i, line := range lines {
		size += len(line) + 1
		if i == maxEvents || size > maxBytes {
			lines = lines[:i]
			break
		}
	}
	if len(lines) == 0 {
		return noEvents
	}
	return strings.Join(lines, "\n")
}

// Snapshot returns a copy of all calendars for the page.
func (b *Board) Snapshot(now time.Time) []Calendar {
	b.mu.Lock()
	defer b.mu.Unlock()
	copies := append([]Calendar{}, b.calendars...)
	for i := range copies {
		for _, event := range copies[i].events {
			if !event.isOver(now.In(b.zone)) {
				copies[i].Count++
			}
		}
	}
	return copies
}
