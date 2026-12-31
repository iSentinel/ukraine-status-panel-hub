package history

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/fleet"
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

func TestHistoryOutlivesARestart(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "new")
	store := open(t, folder, noon)
	store.Poll("a", good(1, -1), noon)
	store.Poll("a", nil, noon.Add(step))
	store.Event(fleet.Event{Time: noon, Panel: "a", Kind: fleet.Restarted, Detail: "power"})
	store.Close()
	// A power failure in the middle of a line.
	file, err := os.OpenFile(filepath.Join(folder, "2026-12-31.jsonl"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = file.WriteString(`{"p":"a","v":{"t":17`)
	_ = file.Close()

	store = open(t, folder, noon.Add(time.Hour))
	points, _ := store.Read("a", 1, noon.Add(time.Hour))
	if len(points) != 2 || *points[0].Signal != -1 || points[1].Failed != 1 {
		t.Errorf("wrong points: %+v", points)
	}
	if events := store.Events(); len(events) != 1 || events[0].Detail != "power" || !events[0].Time.Equal(noon) {
		t.Errorf("wrong events: %+v", events)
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
