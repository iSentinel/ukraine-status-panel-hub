// Package calendar reads calendars in the ICS format from their links and
// makes the list of the next events for a panel (docs/EVENTS.md of USP Mini).
package calendar

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/teambition/rrule-go"
)

const maxLine = 256 * 1024 // bytes; a longer line is not a home calendar

// entry is one VEVENT of the file.
type entry struct {
	uid, text string
	start     time.Time // midnight for a whole day
	end       time.Time // zero when the calendar does not say it
	whole     bool      // the event has no time
	length    time.Duration
	cancelled bool

	rule     *rrule.ROption // how it repeats, or nil
	added    []time.Time    // RDATE
	left     []time.Time    // EXDATE: starts that are left out
	replaces time.Time      // RECURRENCE-ID: the start that this entry replaces
}

// property is one line of the file: NAME;KEY=VALUE:value.
type property struct {
	name, value string
	zone        string // TZID, or ""
}

// reader collects the events of a calendar line by line.
type reader struct {
	zone    *time.Location   // for a time without a zone
	keep    func(entry) bool // which events are needed; the others take no memory
	found   []entry
	inside  []string // the parts of the file that are open now
	current *entry   // the event that is being read
	problem error    // why it is of no use
	broken  bool     // the parts do not fit into each other
}

// parse reads the events of a calendar.
func parse(input io.Reader, zone *time.Location, keep func(entry) bool) ([]entry, error) {
	r := reader{zone: zone, keep: keep}
	if err := eachLine(input, r.line); err != nil {
		return nil, err
	}
	// An empty list would remove the events of the panels, so a file that is
	// not whole must not pass for a calendar without events.
	if r.broken || len(r.inside) > 0 {
		return nil, errors.New("the calendar is broken or cut off")
	}
	return r.found, nil
}

// line takes one line of the file.
func (r *reader) line(text string) {
	field := split(text)
	switch {
	case r.broken:
	case field.name == "BEGIN":
		r.begin(partName(field))
	case field.name == "END":
		r.end(partName(field))
	case r.current != nil && r.inside[len(r.inside)-1] == "VEVENT":
		// Alarms and other parts inside an event have their own fields.
		if err := r.current.set(field, r.zone); err != nil {
			r.problem = err
		}
	}
}

// partName is the name of the part that a BEGIN or END line speaks of.
func partName(field property) string { return strings.ToUpper(strings.TrimSpace(field.value)) }

// begin opens a part of the file. Everything stands inside a VCALENDAR, and
// an event directly in it.
func (r *reader) begin(name string) {
	depth := len(r.inside)
	if (depth == 0) != (name == "VCALENDAR") || name == "VEVENT" && depth != 1 {
		r.broken = true
		return
	}
	r.inside = append(r.inside, name)
	if name == "VEVENT" {
		r.current, r.problem = &entry{}, nil
	}
}

// end closes the part that was opened last. Another name means that lines
// are missing.
func (r *reader) end(name string) {
	last := len(r.inside) - 1
	if last < 0 || r.inside[last] != name {
		r.broken = true
		return
	}
	r.inside = r.inside[:last]
	if name == "VEVENT" {
		r.finish(*r.current)
		r.current = nil
	}
}

// finish stores an event that has been read to its end.
func (r *reader) finish(e entry) {
	if r.problem != nil || e.start.IsZero() {
		slog.Debug("an event of a calendar was left out", "reason", r.problem)
		return
	}
	if !e.end.IsZero() {
		e.length = e.end.Sub(e.start)
	}
	if r.keep(e) {
		r.found = append(r.found, e)
	}
}

// eachLine passes on the lines of the file. A line that begins with a space
// or a tab goes on with the line before. The file must be a calendar.
func eachLine(input io.Reader, use func(string)) error {
	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 0, 4096), maxLine)
	line, isCalendar := "", false
	for scanner.Scan() {
		next := strings.TrimSuffix(scanner.Text(), "\r")
		if !isCalendar {
			if strings.TrimPrefix(next, "\ufeff") != "BEGIN:VCALENDAR" {
				return errors.New("the link gives no calendar")
			}
			isCalendar, next = true, "BEGIN:VCALENDAR"
		}
		if next != "" && (next[0] == ' ' || next[0] == '\t') && len(line) < maxLine {
			line += next[1:]
			continue
		}
		if line != "" {
			use(line)
		}
		line = next
	}
	if line != "" {
		use(line)
	}
	if !isCalendar && scanner.Err() == nil {
		return errors.New("the link gives no calendar")
	}
	return scanner.Err()
}

// split takes a line apart. A colon inside quotes belongs to a parameter.
func split(line string) property {
	quoted := false
	end := strings.IndexFunc(line, func(r rune) bool {
		if r == '"' {
			quoted = !quoted
		}
		return r == ':' && !quoted
	})
	if end < 0 {
		return property{}
	}
	parts := strings.Split(line[:end], ";")
	field := property{name: strings.ToUpper(parts[0]), value: line[end+1:]}
	for _, part := range parts[1:] {
		if key, value, _ := strings.Cut(part, "="); strings.EqualFold(key, "TZID") {
			field.zone = strings.Trim(value, `"`)
		}
	}
	return field
}

// set takes over one field of an event.
func (e *entry) set(field property, zone *time.Location) error {
	var err error
	switch field.name {
	case "UID":
		e.uid = field.value
	case "SUMMARY":
		e.text = shortText(field.value)
	case "STATUS":
		e.cancelled = strings.EqualFold(field.value, "CANCELLED")
	case "DTSTART":
		e.start, err = moment(field, zone)
		e.whole = isDate(field.value)
	case "DTEND":
		e.end, err = moment(field, zone)
	case "DURATION":
		e.length = wholeDays(field.value)
	case "RECURRENCE-ID":
		e.replaces, err = moment(field, zone)
	case "RRULE":
		e.rule, err = rrule.StrToROptionInLocation(field.value, zone)
	case "RDATE", "EXDATE":
		var days []time.Time
		days, err = moments(field, zone)
		if field.name == "RDATE" {
			e.added = append(e.added, days...)
		} else {
			e.left = append(e.left, days...)
		}
	}
	return err
}

// isDate says that a value is a day without a time.
func isDate(value string) bool { return len(value) == len("20270105") }

// moment reads one date or time.
func moment(field property, zone *time.Location) (time.Time, error) {
	if isDate(field.value) {
		return time.ParseInLocation("20060102", field.value, zone)
	}
	if strings.HasSuffix(field.value, "Z") {
		return time.Parse("20060102T150405Z", field.value)
	}
	return time.ParseInLocation("20060102T150405", field.value, location(field.zone, zone))
}

// moments reads a list of dates or times.
func moments(field property, zone *time.Location) ([]time.Time, error) {
	var all []time.Time
	for value := range strings.SplitSeq(field.value, ",") {
		start, _, _ := strings.Cut(value, "/") // a period: only its start counts
		one, err := moment(property{value: start, zone: field.zone}, zone)
		if err != nil {
			return nil, err
		}
		all = append(all, one)
	}
	return all, nil
}

// wholeDays reads the days and weeks of a duration such as P2D. The hours
// do not matter: a panel shows the start of an event, not its end.
func wholeDays(value string) time.Duration {
	for unit, days := range map[string]int{"D": 1, "W": 7} {
		text := strings.TrimSuffix(strings.TrimPrefix(value, "P"), unit)
		if number, err := strconv.Atoi(text); err == nil && strings.HasSuffix(value, unit) {
			return time.Duration(number*days) * 24 * time.Hour
		}
	}
	return 0
}

// outlookZones are the names that Outlook gives to the zones of Europe.
var outlookZones = map[string]string{
	"FLE Standard Time": "Europe/Kyiv", "GTB Standard Time": "Europe/Bucharest",
	"E. Europe Standard Time": "Europe/Chisinau", "GMT Standard Time": "Europe/London",
	"Central European Standard Time": "Europe/Warsaw", "Central Europe Standard Time": "Europe/Budapest",
	"W. Europe Standard Time": "Europe/Berlin", "Romance Standard Time": "Europe/Paris",
	"Greenwich Standard Time": "Atlantic/Reykjavik", "Turkey Standard Time": "Europe/Istanbul",
	"Eastern Standard Time": "America/New_York", "Pacific Standard Time": "America/Los_Angeles",
}

// location finds a time zone by its name in the calendar. For a name that
// nobody knows it is the zone of the panels.
func location(name string, usual *time.Location) *time.Location {
	if name == "" {
		return usual
	}
	if known, ok := outlookZones[name]; ok {
		name = known
	}
	// Some programs write /their.name/Europe/Kyiv.
	parts := strings.Split(name, "/")
	for from := range parts {
		if zone, err := time.LoadLocation(strings.Join(parts[from:], "/")); err == nil && parts[from] != "" {
			return zone
		}
	}
	slog.Warn("a calendar has an unknown time zone, its times are taken as local", "zone", fmt.Sprintf("%.60q", name))
	return usual
}
