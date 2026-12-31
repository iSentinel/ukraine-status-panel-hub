package calendar

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
	_ "time/tzdata"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/config"
)

var kyiv, _ = time.LoadLocation("Europe/Kyiv")

// at is a moment in Kyiv.
func at(text string) time.Time {
	moment, err := time.ParseInLocation("2006-01-02 15:04", text, kyiv)
	if err != nil {
		panic(err)
	}
	return moment
}

var tuesday = at("2027-01-05 12:00")

// file makes a calendar of events, each a text of its lines.
func file(events ...string) string {
	text := "BEGIN:VCALENDAR\nVERSION:2.0\n"
	for i, event := range events {
		if !strings.Contains(event, "UID:") {
			event = fmt.Sprintf("UID:%d\n%s", i, event)
		}
		text += "BEGIN:VEVENT\n" + event + "\nEND:VEVENT\n"
	}
	return strings.ReplaceAll(text+"END:VCALENDAR\n", "\n", "\r\n")
}

// listed gives the lines that the panel "Kitchen" gets from a calendar.
func listed(t *testing.T, ics string, now time.Time) string {
	t.Helper()
	board := NewBoard(map[string]config.Calendar{"home": {Panels: []string{"Kitchen"}, Remind: new(30)}}, kyiv)
	events, err := read(strings.NewReader(ics), kyiv, now)
	board.put("home", events, err, now)
	if err != nil {
		t.Error(err)
	}
	return board.List("Kitchen", now)
}

// TestSameListAsTheScript uses the calendar and the list of the script
// calendar_push.py of USP Mini (tests/samples/events.txt there), which the
// firmware reads in its own tests.
func TestSameListAsTheScript(t *testing.T) {
	home := file(
		"DTSTART:20270105T163000Z\nSUMMARY:Стоматолог\\, кабінет 12",
		"DTSTART;VALUE=DATE:20270108\nSUMMARY:Свято",
		"DTSTART:20261202T070000Z\nRRULE:FREQ=WEEKLY\nEXDATE:20270106T070000Z\nSUMMARY:Басейн",
		"DTSTART:20270105T080000Z\nSUMMARY:Over long ago",
		"DTSTART:20270107T100000Z\nSTATUS:CANCELLED\nSUMMARY:Cancelled",
		"DTSTART:20270107T100000Z\nDESCRIPTION:no title")
	want, err := os.ReadFile("testdata/events.txt")
	if err != nil {
		t.Fatal(err)
	}
	if got := listed(t, home, tuesday); !strings.HasPrefix(got, string(want)+"\n") {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestCalendars(t *testing.T) {
	const weekly = "UID:a\nDTSTART;TZID=Europe/Kyiv:20261207T090000\nRRULE:FREQ=WEEKLY;UNTIL=20270119T000000Z\nSUMMARY:Lesson"
	for name, test := range map[string]struct {
		now, want string
		events    []string
	}{
		"clocks change": {"2027-03-25 12:00", "2027-03-29 09:00 n 30 A|2027-03-30 09:00 n 30 B|2027-03-31 10:00 n 30 C",
			[]string{"DTSTART;TZID=Europe/Kyiv:20270322T090000\nRRULE:FREQ=WEEKLY;COUNT=2\nSUMMARY:A",
				"DTSTART:20270330T060000Z\nSUMMARY:B", "DTSTART:20270331T100000\nSUMMARY:C"}},
		"one moved, one cancelled": {"2027-01-05 12:00", "2027-01-12 15:00 n 30 Later",
			[]string{weekly, "UID:a\nRECURRENCE-ID;TZID=Europe/Kyiv:20270111T090000\nDTSTART;TZID=Europe/Kyiv:20270112T150000\nSUMMARY:Later",
				"UID:a\nRECURRENCE-ID:20270118T070000Z\nDTSTART:20270118T070000Z\nSTATUS:CANCELLED\nSUMMARY:Lesson"}},
		"still going on": {"2027-01-05 12:00", "2027-01-05 --:-- n - Holiday|2027-01-05 11:30 n 30 Now",
			[]string{"DTSTART:20270105T093000Z\nSUMMARY:Now", "DTSTART:20270105T083000Z\nDTEND:20270105T150000Z\nSUMMARY:Before",
				"DTEND;VALUE=DATE:20270110\nDTSTART;VALUE=DATE:20270101\nSUMMARY:Holiday",
				"DTSTART;VALUE=DATE:20270101\nDURATION:P4D\nSUMMARY:Ended yesterday"}},
		"zones of other programs": {"2027-01-05 12:00", "2027-01-05 18:00 n 30 A|2027-01-05 18:30 n 30 B|2027-01-05 19:00 n 30 C",
			[]string{"DTSTART;TZID=\"W. Europe Standard Time\":20270105T170000\nSUMMARY:A",
				"DTSTART;TZID=/example.org/x/Europe/London:20270105T163000\nSUMMARY:B", "DTSTART;TZID=My zone:20270105T190000\nSUMMARY:C"}},
		"birthday and extra day": {"2027-01-05 12:00", "2027-01-06 --:-- n 30 Birthday|2027-01-09 --:-- n 30 Extra",
			[]string{"DTSTART;VALUE=DATE:19700106\nRRULE:FREQ=YEARLY\nSUMMARY:Birthday",
				"DTSTART;VALUE=DATE:20200101\nRDATE;VALUE=DATE:20270109\nSUMMARY:Extra"}},
		"long line, alarm, wrong event": {"2027-01-05 12:00", "2027-01-06 12:00 n 30 A long title",
			[]string{"DTSTART:20270106T100000Z\nSUMMARY:A lo\n ng title\nBEGIN:VALARM\nSUMMARY:Alarm\nEND:VALARM",
				"DTSTART:tomorrow\nSUMMARY:Wrong", "DTSTART:20270106T100000Z\nRRULE:FREQ=NEVER\nSUMMARY:Wrong"}},
		"rules that would take long": {"2027-01-05 12:00", "2027-01-06 02:00 n 30 First",
			[]string{"DTSTART:20270106T000000Z\nRRULE:FREQ=SECONDLY\nSUMMARY:First",
				"DTSTART:19700101T000000Z\nRRULE:FREQ=DAILY;BYMONTH=2;BYMONTHDAY=30\nSUMMARY:Never"}},
		"nothing": {"2027-01-05 12:00", "\n", nil},
	} {
		got := strings.ReplaceAll(listed(t, file(test.events...), at(test.now)), "\n", "|")
		if got != strings.ReplaceAll(test.want, "\n", "|") {
			t.Errorf("%s: got %s", name, got)
		}
	}
}

func TestLimits(t *testing.T) {
	var long, short []string
	for day := 6; day < 18; day++ {
		long = append(long, fmt.Sprintf("DTSTART:202701%02dT100000Z\nSUMMARY:%d %s", day, day, strings.Repeat("я", 60)))
		short = append(short, fmt.Sprintf("DTSTART:202701%02dT100000Z\nSUMMARY:%d", day, day))
	}
	text := listed(t, file(long...), tuesday)
	first := strings.SplitN(strings.Split(text, "\n")[0], " ", 5)[4]
	if len(text) > maxBytes || first != "6 "+strings.Repeat("я", 23) {
		t.Errorf("%d bytes, the first text is %q", len(text), first)
	}
	if text = listed(t, file(short...), tuesday); strings.Count(text, "\n") != maxEvents-1 {
		t.Errorf("wrong number of events:\n%s", text)
	}
}

func TestNotACalendar(t *testing.T) {
	for name, text := range map[string]string{
		"empty": "", "a web page": "<!DOCTYPE html>", "cut off": "BEGIN:VCALENDAR\nBEGIN:VEVENT\nSUMMARY:A",
		"endless line": "BEGIN:VCALENDAR\nSUMMARY:" + strings.Repeat("a", maxLine+1),
	} {
		if _, err := read(strings.NewReader(text), kyiv, tuesday); err == nil {
			t.Errorf("%s: taken as a calendar", name)
		}
	}
}

// TestWrongEnds: a broken file is an error and does not stop the Hub.
func TestWrongEnds(t *testing.T) {
	const event = "BEGIN:VEVENT\nDTSTART:20270106T100000Z\nSUMMARY:A\n"
	for name, text := range map[string]string{
		"another end":            "END:VEVENT\n",
		"wrong ends in an event": event + "END:A\nEND:B\nEND:C\nEND:VEVENT\n:\n;\n",
		"event not closed":       event + "END:VCALENDAR\n",
		"event in an event":      event + event + "END:VEVENT\nEND:VEVENT\nEND:VCALENDAR\n",
		"one end too many":       "END:VCALENDAR\nEND:VCALENDAR\n",
		"event outside":          "END:VCALENDAR\n" + event + "END:VEVENT\n",
	} {
		if events, err := read(strings.NewReader("BEGIN:VCALENDAR\n"+text), kyiv, tuesday); err == nil {
			t.Errorf("%s: taken as a calendar with %d events", name, len(events))
		}
	}
}

// TestBrokenRefresh: only a whole calendar without events removes the events
// of a panel, a broken one does not.
func TestBrokenRefresh(t *testing.T) {
	board := NewBoard(map[string]config.Calendar{"home": {Panels: []string{"Kitchen"}, Remind: new(30)}}, kyiv)
	for _, step := range []struct {
		name, ics, want string
		isError         bool
	}{
		{"an event", file("DTSTART:20270106T100000Z\nSUMMARY:A"), "2027-01-06 12:00 n 30 A", false},
		{"broken", "BEGIN:VCALENDAR\nEND:VEVENT\n", "2027-01-06 12:00 n 30 A", true},
		{"no events", file(), noEvents, false},
	} {
		events, err := read(strings.NewReader(step.ics), kyiv, tuesday)
		board.put("home", events, err, tuesday)
		if got := board.List("Kitchen", tuesday); got != step.want {
			t.Errorf("%s: the panel gets %q", step.name, got)
		}
		if shown := board.Snapshot(tuesday)[0].Error; (shown != "") != step.isError {
			t.Errorf("%s: the page shows the error %q", step.name, shown)
		}
	}
}

func TestBoard(t *testing.T) {
	board := NewBoard(map[string]config.Calendar{
		"home": {Panels: []string{"Kitchen", "Office"}, Remind: new(-1)},
		"work": {Panels: []string{"Office"}, Remind: new(-1)},
	}, kyiv)
	event := func(text string) []Event { return []Event{{Start: at("2027-01-06 09:00"), Text: text}} }
	if board.List("Kitchen", tuesday) != "" {
		t.Error("a list before the first answer would remove the events of the panel")
	}
	board.put("home", event("A"), nil, tuesday)
	board.put("work", append(event("A"), event("B")...), nil, tuesday)
	board.put("home", nil, fmt.Errorf("no answer"), tuesday) // the last events stay
	for panel, want := range map[string]string{
		"Kitchen": "2027-01-06 09:00 n - A", "Hall": "",
		"Office": "2027-01-06 09:00 n - A\n2027-01-06 09:00 n - B", // A only once
	} {
		if got := board.List(panel, tuesday); got != want {
			t.Errorf("%s: %q", panel, got)
		}
	}
	if got := board.List("Kitchen", at("2027-01-06 10:00")); got != noEvents {
		t.Errorf("an hour after the start: %q", got)
	}
	home := board.Snapshot(tuesday)[0]
	if home.Name != "home" || home.Count != 1 || home.Error != "no answer" {
		t.Errorf("wrong state: %+v", home)
	}
}

// TestLinkIsNotShown: whoever has the link can read the calendar.
func TestLinkIsNotShown(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/secret-good":
			fmt.Fprint(w, file())
		case "/secret-moved":
			http.Redirect(w, r, "http://127.0.0.1/secret-moved", http.StatusFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	client := server.Client()
	client.CheckRedirect = onlyHTTPS
	if _, err := fetch(context.Background(), client, server.URL+"/secret-good", kyiv); err != nil {
		t.Error(err)
	}
	for name, link := range map[string]string{
		"missing": server.URL + "/secret-x", "moved": server.URL + "/secret-moved", "no server": "https://127.0.0.1:1/secret",
	} {
		if _, err := fetch(context.Background(), client, link, kyiv); err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("%s: %v", name, err)
		}
	}
	for link, want := range map[string]string{"webcal://a/b": "https://a/b", "https://a/b": "https://a/b", "http://secret": "", "": ""} {
		got, err := CheckLink(link)
		if got != want || (err == nil) != (want != "") || err != nil && strings.Contains(err.Error(), "secret") {
			t.Errorf("%q: %q, %v", link, got, err)
		}
	}
}
