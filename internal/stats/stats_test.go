package stats

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/panel"
)

var kyiv = time.FixedZone("Kyiv", 2*3600)

// start is the last evening of December in Kyiv.
var start = time.Date(2026, 12, 31, 23, 50, 0, 0, kyiv)

// open gives a store in a folder.
func open(t *testing.T, folder string, now time.Time) *Store {
	t.Helper()
	store, err := Open(folder, kyiv, now)
	if err != nil {
		t.Fatal(err)
	}
	return store
}

// say sends one answer a minute; "" is a request without an answer.
func say(s *Store, now time.Time, alerts ...string) time.Time {
	for _, alert := range alerts {
		if alert == "" {
			s.Poll("Kitchen", nil, now)
		} else {
			s.Poll("Kitchen", &panel.Status{Alert: alert}, now)
		}
		now = now.Add(time.Minute)
	}
	return now
}

func TestCount(t *testing.T) {
	for name, test := range map[string]struct {
		alerts []string
		want   Total
	}{
		"two alerts":                  {[]string{"clear", "active", "active", "clear", "active", "clear"}, Total{2, 180, 300}},
		"one answer is missing":       {[]string{"clear", "active", "", "active", "clear"}, Total{1, 180, 240}},
		"a long silence is not known": {[]string{"active", "", "", "", "active", "clear"}, Total{1, 60, 60}},
		"new alert after unknown":     {[]string{"active", "clear", "unknown", "active", "clear"}, Total{2, 120, 180}},
		"same alert after unknown":    {[]string{"clear", "active", "stale-active", "active", "clear"}, Total{1, 120, 180}},
	} {
		store := open(t, "", start)
		say(store, start.Add(-time.Hour), test.alerts...)
		days, today := store.Read("Kitchen", start)
		if len(days) != 1 || days[0].Alert != test.want || days[0].Power != (Total{}) || days[0].Date != today {
			t.Errorf("%s: %+v, today %s", name, days, today)
		}
	}
}

func TestOutage(t *testing.T) {
	store := open(t, "", start)
	for i, mains := range []string{"waiting", panel.MainsOn, panel.MainsOff, panel.MainsOn, "off"} {
		store.Poll("Kitchen", &panel.Status{Mains: mains}, start.Add(time.Duration(i)*time.Minute))
	}
	if days, _ := store.Read("Kitchen", start); days[0].Power != (Total{1, 60, 180}) {
		t.Errorf("%+v", days)
	}
}

// An alert over midnight is counted once, and its time goes to both days.
func TestMidnightAndRestart(t *testing.T) {
	folder := t.TempDir()
	store := open(t, folder, start)
	alerts := append([]string{"clear"}, slices.Repeat([]string{"active"}, 25)...)
	next := say(store, start, alerts...)
	store.Close()
	want := []Day{{Date: "2026-12-31", Alert: Total{1, 480, 540}}, {Date: "2027-01-01", Alert: Total{0, 960, 960}}}
	store = open(t, folder, next)
	if days, _ := store.Read("Kitchen", next); !slices.Equal(days, want) {
		t.Errorf("after a restart\n got %+v\nwant %+v", days, want)
	}
	say(store, next, "clear", "active", "active")
	if days, _ := store.Read("Kitchen", next); len(days) != 2 || days[1].Alert != (Total{1, 1020, 1080}) {
		t.Errorf("the day does not go on: %+v", days)
	}
}

func TestFiles(t *testing.T) {
	folder := t.TempDir()
	for name, text := range map[string]string{
		"2020-01.json": `{"Kitchen":[{"d":"2020-01-01"}]}`, // too old
		"2026-11.json": `{"Kitchen":[{"d":"2026-11-30"},{"d":"oops"}]}`,
		"2026-12.json": `{"Kitchen":`,
		"notes.txt":    "mine",
	} {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	store := open(t, folder, start)
	if days, _ := store.Read("Kitchen", start); len(days) != 1 || days[0].Date != "2026-11-30" {
		t.Errorf("%+v", days)
	}
	entries, _ := os.ReadDir(folder)
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	if !slices.Equal(names, []string{"2026-11.json", "2026-12.json.damaged", "notes.txt"}) {
		t.Errorf("files: %v", names)
	}
}

// Two years of many panels must stay small in memory and quick to write.
func TestOldDaysGo(t *testing.T) {
	store := open(t, "", start)
	for day := range 1000 {
		say(store, start.AddDate(0, 0, day), "clear")
	}
	if days, _ := store.Read("Kitchen", start); len(days) > 732 || len(days) < 730 {
		t.Errorf("%d days are kept", len(days))
	}
}
