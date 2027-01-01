package history

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/fleet"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/health"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/panel"
)

var noon = time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)

// open makes a store and fails the test when it cannot.
func open(t *testing.T, folder string, now time.Time) *Store {
	t.Helper()
	store, err := Open(folder, now)
	if err != nil {
		t.Fatal(err)
	}
	return store
}

// good is an answer of a panel.
func good(heap int64, signal int) *panel.Status { return &panel.Status{Heap: &heap, Signal: &signal} }

func TestPointsAreJoined(t *testing.T) {
	store := open(t, "", noon)
	store.Poll("a", good(30000, -60), noon)
	store.Poll("a", nil, noon.Add(time.Minute))
	store.Poll("a", good(20000, -50), noon.Add(2*time.Minute))
	store.Poll("a", &panel.Status{}, noon.Add(5*time.Minute)) // an old firmware sends neither
	points, size := store.Read("a", 1, noon.Add(6*time.Minute))
	if len(points) != 2 || size != 300 {
		t.Fatalf("%d points of %d s", len(points), size)
	}
	first := points[0]
	if *first.Heap != 20000 || *first.Signal != -60 || first.Asked != 3 || first.Failed != 1 || first.Time != noon.Unix() {
		t.Errorf("wrong point: %+v", first)
	}
	if points[1].Heap != nil || points[1].Signal != nil {
		t.Error("a value that is not known became a number")
	}
	if other, _ := store.Read("b", 1, noon); len(other) != 0 {
		t.Error("a panel without a history has points")
	}
}

func TestLongTimesHaveLongPoints(t *testing.T) {
	store := open(t, "", noon)
	end := noon.Add(31 * 24 * time.Hour)
	for now := noon; now.Before(end); now = now.Add(time.Minute) {
		store.Poll("a", good(1, 1), now)
	}
	for days, seconds := range map[int]int64{1: 300, 7: 2400, 30: 9600} {
		points, size := store.Read("a", days, end)
		if size != seconds || len(points) > maxRead+1 || len(points) < maxRead/2 {
			t.Errorf("%d days: %d points of %d s", days, len(points), size)
		}
	}
	if count := len(store.points["a"]); count > int(keep/step)+1 {
		t.Errorf("%d points are in memory", count)
	}
}

// cutOff writes the beginning of a line without its end, as a power failure
// or a full disk leaves it.
func cutOff(t *testing.T, folder, text string) {
	t.Helper()
	file, err := os.OpenFile(filepath.Join(folder, "2026-12-31.jsonl"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = file.WriteString(text)
	if err := errors.Join(err, file.Close()); err != nil {
		t.Fatal(err)
	}
}

// details joins the texts of the events.
func details(events []fleet.Event) string {
	text := ""
	for _, event := range events {
		text += event.Detail + " "
	}
	return text
}

func TestHistoryOutlivesARestart(t *testing.T) {
	const whole = `{"e":{"time":"2026-12-31T12:30:00Z","panel":"a","kind":"restarted","detail":"whole"}}`
	later := noon.Add(time.Hour)
	for left, want := range map[string]string{
		`{"p":"a","v":{"t":17`: "power new full ",
		whole:                  "power whole new full ", // only its line end is missing
	} {
		folder := filepath.Join(t.TempDir(), "new")
		store := open(t, folder, noon)
		store.Poll("a", good(1, -1), noon)
		store.Poll("a", nil, noon.Add(step))
		store.Event(fleet.Event{Time: noon, Panel: "a", Kind: fleet.Restarted, Detail: "power"})
		store.Close()

		cutOff(t, folder, left)
		store = open(t, folder, later)
		store.Event(fleet.Event{Time: later, Panel: "a", Detail: "new"})
		cutOff(t, folder, `{"e":`) // while the Hub runs
		store.Event(fleet.Event{Time: later, Panel: "a", Detail: "full"})
		store.Close()

		store = open(t, folder, later)
		points, _ := store.Read("a", 1, later)
		if len(points) != 2 || *points[0].Signal != -1 || points[1].Failed != 1 {
			t.Errorf("wrong points: %+v", points)
		}
		if got := details(store.Events()); got != want || !store.Events()[0].Time.Equal(noon) {
			t.Errorf("after %s: the events are %q", left, got)
		}
	}
}

// TestManyEvents: a panel that comes and goes for days must not fill the memory.
func TestManyEvents(t *testing.T) {
	folder := t.TempDir()
	store := open(t, folder, noon)
	store.Event(fleet.Event{Time: noon.Add(-keep - time.Minute), Detail: "too old"})
	store.Event(fleet.Event{Time: noon.Add(-keep), Detail: "old"})
	if got := details(open(t, folder, noon).Events()); got != "old " {
		t.Errorf("the events are %q", got)
	}
	for i := range 3 * fleet.MaxEvents {
		store.Event(fleet.Event{Time: noon, Detail: strconv.Itoa(i)})
	}
	events := open(t, folder, noon).Events()
	if len(events) != fleet.MaxEvents || cap(events) > 2*fleet.MaxEvents ||
		events[0].Detail != strconv.Itoa(2*fleet.MaxEvents) {
		t.Errorf("%d events in room for %d, the first is %q", len(events), cap(events), events[0].Detail)
	}
}

// Incidents outlive a restart too, and a bad network must not fill the memory.
func TestIncidents(t *testing.T) {
	folder := t.TempDir()
	now := time.Now().UTC().Truncate(time.Second)
	store := open(t, folder, now)
	store.Incident(health.Incident{Time: now.Add(-keep - time.Hour), Panel: "a", Kind: health.Wifi})
	store.Incident(health.Incident{Time: now.Add(-time.Hour), Panel: "a", Kind: health.Wifi, Seconds: 7.5, Reason: 201})
	store.Incident(health.Incident{Time: now, Panel: "a", Kind: health.Wifi, Count: 2})
	store = open(t, folder, now)
	all := store.Incidents(now.Add(-2 * time.Hour))
	if len(store.incidents) != 2 || len(all) != 2 || all[0].Seconds != 7.5 || all[0].Reason != 201 || all[1].Count != 2 {
		t.Errorf("after a restart: %+v", all)
	}
	if !store.HasIncident("a", health.Wifi, now.Add(-time.Hour+time.Second), time.Second) ||
		store.HasIncident("a", health.Wifi, now, time.Second) || // one without a known time
		store.HasIncident("b", health.Wifi, now.Add(-time.Hour), time.Second) {
		t.Error("a known incident is not found, or another one is")
	}
	full := open(t, "", now)
	for range maxIncidents + 5 {
		full.Incident(health.Incident{Time: now})
	}
	if len(full.Incidents(now)) != maxIncidents {
		t.Errorf("%d are kept", len(full.Incidents(now)))
	}
}

func TestOldFilesAreDeleted(t *testing.T) {
	folder := t.TempDir()
	for _, name := range []string{"2026-11-30.jsonl", "2026-12-01.jsonl", "notes.txt", "2020-01-01.txt"} {
		if err := os.WriteFile(filepath.Join(folder, name), []byte("{}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	open(t, folder, noon).Event(fleet.Event{Time: noon})
	entries, _ := os.ReadDir(folder)
	names := ""
	for _, entry := range entries {
		names += entry.Name() + " "
	}
	if names != "2020-01-01.txt 2026-12-01.jsonl 2026-12-31.jsonl notes.txt " {
		t.Errorf("left: %s", names)
	}
}

func TestFolderOfSomebodyElse(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(file, noon); err == nil {
		t.Error("a file was taken as a folder")
	}
}
