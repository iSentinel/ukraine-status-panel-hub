package panel

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/config"
)

func TestView(t *testing.T) {
	answer := ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method+r.URL.Path != "GET/api/view" {
			t.Errorf("wrong request: %s %s", r.Method, r.URL)
		}
		_, _ = io.WriteString(w, answer)
	}))
	defer server.Close()
	target := config.Panel{Host: strings.TrimPrefix(server.URL, "http://")}
	for text, isGood := range map[string]bool{
		`{"minute":600,"group":"3.1","today":[[0,600,1],[600,1440,2]],"weather":{"place":"Київ","temp":-3,"code":71,"days":[["2027-01-01",1,-4]]}}`: true,
		`{"minute":-1}`:                          true,
		`{}`:                                     true, // no time, so no schedule
		`{"minute":1440}`:                        false,
		`{"minute":600,"today":[[600,1441,2]]}`:  false,
		`{"minute":600,"tomorrow":[[60,60,2]]}`:  false,
		`{"minute":600,"today":[["a","b","c"]]}`: false,
		`<html>`:                                 false,
	} {
		answer = text
		view, err := NewClient("").View(t.Context(), target)
		if (err == nil) != isGood || !isGood && !errors.Is(err, ErrBadAnswer) {
			t.Errorf("%s: %+v, %v", text, view, err)
		}
	}
}

func TestNextOutage(t *testing.T) {
	kyiv := time.FixedZone("Kyiv", 2*3600)
	day := func(hour, minute, second int) time.Time { return time.Date(2027, 1, 1, hour, minute, second, 0, kyiv) }
	view := &View{
		Today:    []Slot{{540, 660, 2}, {660, 690, 3}, {1080, 1110, 2}, {1110, 1440, 2}},
		Tomorrow: []Slot{{0, 60, 2}, {60, 600, 1}, {600, 720, 2}}}
	for _, test := range []struct{ now, start, end time.Time }{
		{day(8, 0, 0), day(9, 0, 0), day(11, 0, 0)},
		{day(10, 5, 0), day(18, 0, 0), day(25, 0, 0)},  // in parts and over midnight
		{day(18, 40, 0), day(34, 0, 0), day(36, 0, 0)}, // its second part is no new one
	} {
		view.Read, view.Minute = test.now.Add(42*time.Second), test.now.Hour()*60+test.now.Minute()
		start, end, isKnown := view.NextOutage(test.now)
		if !isKnown || !start.Equal(test.start) || !end.Equal(test.end) {
			t.Errorf("at %v: %v to %v, %v", test.now, start, end, isKnown)
		}
	}
	if _, _, isKnown := (&View{Read: day(12, 0, 0), Minute: 720, Today: view.Today[:1]}).NextOutage(day(12, 0, 0)); isKnown {
		t.Error("an outage after the last one")
	}
	if _, _, isKnown := (&View{Read: day(10, 0, 0), Minute: -1, Today: view.Today}).NextOutage(day(8, 0, 0)); isKnown {
		t.Error("an outage without a time")
	}
}

// TestPlanAge: a schedule counts for an hour and only for the days it is about.
func TestPlanAge(t *testing.T) {
	read := time.Date(2027, 1, 1, 21, 30, 0, 0, time.UTC)
	day := []Slot{{1425, 1440, 2}}
	both := View{Minute: 1410, Today: day, Tomorrow: []Slot{{60, 120, 2}}}
	for name, test := range map[string]struct {
		view View
		age  time.Duration
		want bool
	}{
		"new":                           {both, 0, true},
		"after midnight":                {both, 45 * time.Minute, true},
		"at the limit":                  {both, planFor, true},
		"over the limit":                {both, planFor + time.Second, false},
		"after a second midnight":       {both, 26 * time.Hour, false},
		"only today":                    {View{Minute: 1410, Today: day}, 29 * time.Minute, true},
		"only today, after midnight":    {View{Minute: 1410, Today: day}, 30 * time.Minute, false},
		"only tomorrow":                 {View{Minute: 1410, Tomorrow: day}, 0, false},
		"only tomorrow, after midnight": {View{Minute: 1410, Tomorrow: day}, 30 * time.Minute, true},
		"no time":                       {View{Minute: -1, Today: day}, 0, false},
	} {
		test.view.Read = read
		if got := test.view.HasPlan(read.Add(test.age)); got != test.want {
			t.Errorf("%s: %v", name, got)
		}
		if _, _, isKnown := test.view.NextOutage(read.Add(test.age)); isKnown && !test.want {
			t.Errorf("%s: an outage", name)
		}
	}
}
