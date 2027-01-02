package health

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/fleet"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/panel"
)

var noon = time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)

// shelf keeps the incidents of a test.
type shelf struct{ all []Incident }

func (s *shelf) Incident(one Incident) { s.all = append(s.all, one) }

func (s *shelf) HasIncident(name string, kind Kind, at time.Time, within time.Duration) bool {
	return slices.ContainsFunc(s.all, func(one Incident) bool {
		return one.Panel == name && one.Kind == kind && one.Count == 0 && one.Time.Sub(at).Abs() <= within
	})
}

// take gives the incidents in short, and forgets nothing.
func (s *shelf) short() (text []string) {
	for _, one := range s.all {
		text = append(text, fmt.Sprintf("%s %s %s %gs %s%d x%d", one.Time.Format(time.TimeOnly), one.Panel, one.Kind, one.Seconds, one.Detail, one.Reason, one.Count))
	}
	return text
}

// says makes an answer of a panel. network is the JSON of its fields.
func says(t *testing.T, uptime int64, network string) *panel.Status {
	t.Helper()
	status := &panel.Status{Alert: "clear", Uptime: uptime, Signal: new(-60)}
	if err := json.Unmarshal([]byte("{"+network+"}"), &status.Network); err != nil {
		t.Fatal(err)
	}
	return status
}

// drops makes the field of an ESP32 board with losses of 5 s at these times.
func drops(count int, at ...int) string {
	last := ""
	for i, one := range at {
		if i > 0 {
			last += ","
		}
		last += fmt.Sprintf(`{"at":%d,"ms":5000,"reason":201}`, one)
	}
	return fmt.Sprintf(`"miniWifiDrops":{"count":%d,"last":[%s]}`, count, last)
}

func compare(t *testing.T, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("got\n%q\nwant\n%q", got, want)
	}
}

// Every loss is taken once, also those between two requests, and those that the
// panel has forgotten are at least counted.
func TestLossesAreTakenOnce(t *testing.T) {
	kept := &shelf{}
	w := New(kept)
	w.Poll("a", says(t, 1000, drops(2, 900, 950)), noon)
	w.Poll("a", says(t, 1059, drops(2, 899, 949)), noon.Add(time.Minute)) // other seconds of the same losses
	w.Poll("a", says(t, 1120, drops(8, 1070, 1080, 1095, 1115)), noon.Add(2*time.Minute))
	w.Poll("a", says(t, 1180, drops(8, 1070, 1080, 1095, 1115)), noon.Add(3*time.Minute))
	compare(t, kept.short(),
		"11:58:20 a wifi 5s 201 x0", "11:59:10 a wifi 5s 201 x0",
		"12:01:10 a wifi 5s 201 x0", "12:01:20 a wifi 5s 201 x0", "12:01:35 a wifi 5s 201 x0", "12:01:55 a wifi 5s 201 x0",
		"12:02:00 a wifi 0s 0 x2")
	// A Hub that starts again knows the old ones from the disk.
	New(kept).Poll("a", says(t, 1240, drops(8, 1070, 1080, 1095, 1115)), noon.Add(4*time.Minute))
	if len(kept.all) != 7 {
		t.Errorf("taken again: %q", kept.short()[7:])
	}
}

// After a start the panel counts from zero. Before its first loss it sends nothing.
func TestCountsStartAgainWithThePanel(t *testing.T) {
	kept := &shelf{}
	w := New(kept)
	w.Poll("a", says(t, 30, drops(3)), noon)
	w.Poll("a", says(t, 40, ""), noon.Add(time.Minute))
	w.Event(fleet.Event{Time: noon.Add(time.Minute), Panel: "a", Kind: fleet.Restarted, Detail: "crash"})
	w.Poll("a", says(t, 100, drops(1, 70)), noon.Add(2*time.Minute))
	compare(t, kept.short(), "12:00:20 a restart 0s crash0 x0", "12:01:30 a wifi 5s 201 x0")
}

// A counter that cannot be read is not zero: the last known one stays.
func TestCounterThatCannotBeRead(t *testing.T) {
	const eight = `"miniWifiDrops":{"count":8,"last":[{"at":900,"ms":5000},{"at":920,"ms":5000},{"at":940,"ms":5000},{"at":960,"ms":5000}]}`
	for name, test := range map[string]struct {
		answers []string // one a minute
		want    []string // what is counted without a time
	}{
		"another field":      {[]string{eight, eight + `,"wifiLog":5`, eight}, nil},
		"the counter itself": {[]string{eight, `"miniWifiDrops":"x"`, `"miniWifiDrops":{"count":"8"}`, eight}, nil},
		"at first":           {[]string{`"miniWifiDrops":"x"`, eight, eight}, nil},
		"two more meanwhile": {[]string{eight, `"miniWifiDrops":"x"`, `"miniWifiDrops":{"count":10}`}, []string{"12:02:00 x2"}},
		"journal":            {[]string{`"wifiLog":["b1 +65535s disc 4","b1 +65535s ip 1"]`, `"wifiLog":5`, `"wifiLog":["b1 +65535s disc 4","b1 +65535s ip 1"]`}, nil},
	} {
		kept := &shelf{}
		w := New(kept)
		for i, answer := range test.answers {
			w.Poll("a", says(t, int64(1000+60*i), answer), noon.Add(time.Duration(i)*time.Minute))
		}
		var got []string
		for _, one := range kept.all {
			if one.Count > 0 {
				got = append(got, fmt.Sprintf("%s x%d", one.Time.Format(time.TimeOnly), one.Count))
			}
		}
		if !slices.Equal(got, test.want) {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// A counter may come before the times of its losses. They are not counted again.
func TestTimesAfterTheCounter(t *testing.T) {
	for name, test := range map[string]struct {
		last string // the third answer
		want []string
	}{
		"the same loss":    {drops(1, 1030), []string{"12:01:00 a wifi 0s 0 x1"}},
		"and another loss": {drops(2, 1030, 1090), []string{"12:01:00 a wifi 0s 0 x1", "12:01:30 a wifi 5s 201 x0"}},
	} {
		kept := &shelf{}
		w := New(kept)
		w.Poll("a", says(t, 1000, drops(0)), noon)
		w.Poll("a", says(t, 1060, drops(1)), noon.Add(time.Minute))
		w.Poll("a", says(t, 1120, test.last), noon.Add(2*time.Minute))
		t.Log(name)
		compare(t, kept.short(), test.want...)
	}
}

// The panel starts again and its first answer cannot be read: it counts from zero.
func TestRestartWithStrangeCounter(t *testing.T) {
	kept := &shelf{}
	w := New(kept)
	w.Poll("a", says(t, 1000, drops(8)), noon)
	w.Poll("a", says(t, 30, `"miniWifiDrops":"x"`), noon.Add(time.Minute))
	w.Poll("a", says(t, 90, drops(3, 70)), noon.Add(2*time.Minute))
	compare(t, kept.short(), "12:01:40 a wifi 5s 201 x0", "12:02:00 a wifi 0s 0 x2")
}

// Losses with and without a time in one answer of an Ultra are all counted.
func TestTimedAndUntimedTogether(t *testing.T) {
	kept := &shelf{}
	w := New(kept)
	w.Poll("a", says(t, 65520, `"wifiLog":["b1 +9s ip 1"]`), noon)
	w.Poll("a", says(t, 65580, `"wifiLog":["b1 +9s ip 1","b1 +65525s disc 4","b1 +65530s ip 1","b1 +65535s disc 4","b1 +65535s ip 1"]`), noon.Add(time.Minute))
	compare(t, kept.short(), "12:00:05 a wifi 5s 4 x0", "12:01:00 a wifi 0s 0 x1")
}

func TestLossesOfAnUltraAfterEighteenHours(t *testing.T) {
	kept := &shelf{}
	w := New(kept)
	w.Poll("a", says(t, 70000, `"wifiLog":["b1 +9s ip 1"]`), noon)
	w.Poll("a", says(t, 70060, `"wifiLog":["b1 +9s ip 1","b1 +65535s disc 4","b1 +65535s ip 1"]`), noon.Add(time.Minute))
	compare(t, kept.short(), "12:01:00 a wifi 0s 0 x1")
}

// The panel is silent for the Hub: one failed request is nothing, two are, and
// the length counts from the first one.
func TestSilence(t *testing.T) {
	kept := &shelf{}
	w := New(kept)
	w.Poll("a", says(t, 100, ""), noon)
	w.Poll("a", nil, noon.Add(time.Minute))
	w.Poll("a", says(t, 220, ""), noon.Add(2*time.Minute))
	for i := 3; i <= 5; i++ {
		w.Poll("a", nil, noon.Add(time.Duration(i)*time.Minute))
		if i == 4 {
			w.Event(fleet.Event{Panel: "a", Kind: fleet.WentOffline, Detail: "busy"})
		}
	}
	w.Poll("a", says(t, 460, ""), noon.Add(6*time.Minute))
	w.Poll("a", says(t, 520, ""), noon.Add(7*time.Minute))
	compare(t, kept.short(), "12:03:00 a silent 180s busy0 x0")
}

func TestChecks(t *testing.T) {
	kept := &shelf{}
	w := New(kept)
	link := `"miniLink":{"state":"%s","times":1,"last":{"at":500,"ms":%d,"checks":2,"internet":1,"home":0}}`
	w.Poll("a", says(t, 600, fmt.Sprintf(link, "suspect", 30000)), noon) // it may still go on
	w.Poll("a", says(t, 1000, fmt.Sprintf(link, "healthy", 90000)), noon.Add(400*time.Second))
	w.Poll("a", says(t, 1060, fmt.Sprintf(link, "healthy", 90000)), noon.Add(460*time.Second))
	w.Poll("a", says(t, 1120, `"miniAlertSkip":{"at":1090,"goodAfterMs":8000}`), noon.Add(520*time.Second))
	w.Poll("a", says(t, 1180, `"miniAlertSkip":{"at":1150,"goodAfterMs":8000}`), noon.Add(580*time.Second)) // the same trouble
	compare(t, kept.short(), "11:58:20 a checks 90s internet0 x0", "12:08:10 a memory 8s 0 x0")
}

// Values that cannot be true are left out.
func TestNonsense(t *testing.T) {
	kept := &shelf{}
	w := New(kept)
	w.Poll("a", says(t, 100, `"miniWifiDrops":{"count":-3,"last":[{"at":500,"ms":1},{"at":-7,"ms":1},{"at":50,"ms":-1},{"at":50,"ms":9000000}]}`), noon)
	compare(t, kept.short())
}

func TestCauses(t *testing.T) {
	at := func(seconds int, name string, kind Kind, change func(*Incident)) Incident {
		one := Incident{Time: noon.Add(time.Duration(seconds) * time.Second), Panel: name, Kind: kind, Seconds: 30}
		if change != nil {
			change(&one)
		}
		return one
	}
	code := func(reason int64) func(*Incident) { return func(i *Incident) { i.Reason = reason } }
	detail := func(text string) func(*Incident) { return func(i *Incident) { i.Detail = text } }
	all := []Incident{
		at(0, "a", Wifi, code(201)), at(20, "b", Silent, detail("no-answer")), // together
		at(1000, "a", Wifi, code(201)), at(1010, "b", Silent, detail("login")), // b was there
		at(2000, "a", Wifi, func(i *Incident) { i.Signal = -85 }),
		at(3000, "a", Silent, detail("no-answer")), at(3010, "a", Wifi, nil), at(3020, "a", Restart, nil),
		at(4000, "a", Silent, detail("no-answer")), at(4010, "a", Wifi, code(15)),
		at(5000, "a", Silent, detail("no-answer")),
		at(6000, "a", Checks, detail("home")), at(7000, "a", Wifi, func(i *Incident) { i.Count, i.Seconds = 2, 0 }),
	}
	want := []string{"many", "many", "not-found", "", "weak", "restart", "", "", "wifi", "login", "", "home", ""}
	var got []string
	for _, one := range Explain(all) {
		got = append([]string{one.Cause}, got...)
	}
	compare(t, got, want...)
}
