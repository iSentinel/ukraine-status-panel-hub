package calendar

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/teambition/rrule-go"
)

// Limits of a panel (src/MiniEvents.h of USP Mini).
const (
	maxEvents = 8
	maxBytes  = 512
	maxText   = 48 // bytes of one event

	shownAfterStart = time.Hour // a panel shows an event so long
)

const (
	ahead     = 30 * 24 * time.Hour  // how far the Hub looks into the future
	maxLength = 366 * 24 * time.Hour // of one event
)

// Event is one event that a panel may show.
type Event struct {
	Start time.Time
	Whole bool // a whole day, without a time
	Text  string

	end time.Time // of a whole day; it may last several days
}

// read takes the events of the next days from a calendar. A repeated event
// gives one Event for every time.
func read(input io.Reader, zone *time.Location, now time.Time) ([]Event, error) {
	from, to := now.Add(-maxLength), now.Add(ahead)
	entries, err := parse(input, zone, func(e entry) bool {
		isSeries := e.rule != nil || len(e.added) > 0 || !e.replaces.IsZero()
		return isSeries || e.start.After(from) && e.start.Before(to)
	})
	if err != nil {
		return nil, err
	}
	type key struct {
		uid   string
		start int64
	}
	replaced := map[key]bool{}
	for _, e := range entries {
		if !e.replaces.IsZero() {
			replaced[key{e.uid, e.replaces.Unix()}] = true
		}
	}
	var events []Event
	for _, e := range entries {
		for _, start := range e.starts(from, to) {
			if e.replaces.IsZero() && replaced[key{e.uid, start.Unix()}] {
				continue // moved or cancelled
			}
			event := Event{Start: start, Whole: e.whole, Text: e.text, end: start.Add(max(e.length, 0))}
			if !e.cancelled && e.text != "" && !event.isOver(now.In(zone)) {
				events = append(events, event)
			}
		}
	}
	return events, nil
}

// starts gives every start of an event between two moments.
func (e entry) starts(from, to time.Time) []time.Time {
	all := append([]time.Time{e.start}, e.added...)
	// A rule by hours or less is no event of a home calendar; working it out
	// from an old start would take long.
	if e.rule != nil && e.rule.Freq <= rrule.DAILY {
		option := *e.rule
		option.Dtstart = e.start
		if rule, err := rrule.NewRRule(option); err == nil {
			all = append(all, rule.Between(from, to, true)...)
		}
	}
	slices.SortFunc(all, time.Time.Compare)
	all = slices.CompactFunc(all, time.Time.Equal)
	return slices.DeleteFunc(all, func(start time.Time) bool {
		return start.Before(from) || !start.Before(to) || slices.ContainsFunc(e.left, start.Equal)
	})
}

// isOver says that a panel would not show the event any more. now must be in
// the zone of the panels.
func (e Event) isOver(now time.Time) bool {
	if e.Whole {
		return !e.Start.AddDate(0, 0, 1).After(now) && !e.end.After(now)
	}
	return !e.Start.Add(shownAfterStart).After(now)
}

// line writes the event as a panel reads it, with the time by which the lines
// are sorted. remind is in minutes; below zero there is no reminder.
func (e Event) line(now time.Time, remind int) (time.Time, string) {
	before := "-"
	if remind >= 0 {
		before = fmt.Sprint(remind)
	}
	start := e.Start.In(now.Location())
	if !e.Whole {
		return start, fmt.Sprintf("%s n %s %s", start.Format("2006-01-02 15:04"), before, e.Text)
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	if start.Before(today) { // a longer holiday is shown under today
		start, before = today, "-"
	}
	return start, fmt.Sprintf("%s --:-- n %s %s", start.Format("2006-01-02"), before, e.Text)
}

// shortText makes one line of a text and cuts it at a whole letter to what a
// panel takes.
func shortText(value string) string {
	value = strings.NewReplacer(`\n`, " ", `\N`, " ", `\\`, `\`, `\,`, ",", `\;`, ";").Replace(value)
	text := strings.Join(strings.Fields(strings.ToValidUTF8(value, "")), " ")
	text = strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return -1
	}, text)
	for len(text) > maxText {
		_, size := utf8.DecodeLastRuneInString(text)
		text = text[:len(text)-size]
	}
	return strings.TrimSpace(text)
}
