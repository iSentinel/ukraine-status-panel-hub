package copies

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

var noon = time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)

// settings is a short answer of a panel.
func settings(brightness int) []byte {
	return fmt.Appendf(nil, `{"hostname":"usp","brightness":%d,"clock":{"miniScreens":1}}`, brightness)
}

// open makes a store in a new folder.
func open(t *testing.T) *Store {
	t.Helper()
	store, err := Open(filepath.Join(t.TempDir(), "settings"))
	if err != nil {
		t.Fatal(err)
	}
	return store
}

// save stores settings and fails the test when it cannot.
func save(t *testing.T, store *Store, panel string, text []byte, now time.Time) {
	t.Helper()
	if err := store.Save(panel, text, now); err != nil {
		t.Fatal(err)
	}
}

// count gives the number of copies of a panel.
func count(t *testing.T, store *Store, panel string) int {
	t.Helper()
	all, err := store.List(panel)
	if err != nil {
		t.Fatal(err)
	}
	return len(all)
}

func TestOnlyChangesAreSaved(t *testing.T) {
	const name = "../Кухня/.." // a name must never lead out of the folder
	store := open(t)
	save(t, store, name, settings(1), noon)
	save(t, store, name, []byte(`{"clock":{"miniScreens":1}, "brightness":1, "hostname":"usp"}`), noon.Add(time.Hour))
	if got := count(t, store, name); got != 1 {
		t.Errorf("%d copies of the same settings", got)
	}
	save(t, store, name, settings(2), noon.Add(2*time.Hour))
	save(t, store, name, settings(1), noon.Add(3*time.Hour)) // the first ones again
	all, _ := store.List(name)
	if len(all) != 3 || !all[0].Time.Equal(noon.Add(3*time.Hour)) || all[2].ID != "20261231T120000Z" {
		t.Fatalf("wrong copies: %+v", all)
	}
	if text, err := store.Read(name, all[1].ID); err != nil || string(text) != string(settings(2))+"\n" {
		t.Errorf("%s, %v", text, err)
	}
	if got := count(t, store, "Office"); got != 0 {
		t.Errorf("another panel has %d copies", got)
	}
	if entries, _ := os.ReadDir(filepath.Dir(store.folder)); len(entries) != 1 {
		t.Errorf("something was written outside: %v", entries)
	}
}

func TestOnlyWholeSettings(t *testing.T) {
	store := open(t)
	whole := string(settings(1))
	for name, text := range map[string]string{
		"empty": "", "a page": "<!DOCTYPE html>", "cut off": whole[:len(whole)-3], "a list": "[]", "null": "null",
		"other device": `{"hostname":"usp"}`, "extra text": whole + "{}",
	} {
		if err := store.Save("a", []byte(text), noon); !errors.Is(err, ErrNotSettings) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if got := count(t, store, "a"); got != 0 {
		t.Errorf("%d copies", got)
	}
}

func TestOldCopiesAreDeleted(t *testing.T) {
	store := open(t)
	notes := filepath.Join(store.folderOf("a"), "notes.json")
	save(t, store, "a", settings(0), noon)
	if err := os.WriteFile(notes, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= maxCopies+2; i++ {
		save(t, store, "a", settings(i), noon.Add(time.Duration(i)*time.Hour))
	}
	all, _ := store.List("a")
	if len(all) != maxCopies || !all[maxCopies-1].Time.Equal(noon.Add(3*time.Hour)) {
		t.Errorf("%d copies, the oldest is %v", len(all), all[len(all)-1].Time)
	}
	if _, err := os.Stat(notes); err != nil {
		t.Errorf("a file of somebody else is gone: %v", err)
	}
}

// TestDamagedCopy: after a full disk or a wrong edit new copies go on.
func TestDamagedCopy(t *testing.T) {
	store := open(t)
	save(t, store, "a", settings(1), noon)
	if err := os.WriteFile(filepath.Join(store.folderOf("a"), "20261231T120000Z.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	save(t, store, "a", settings(1), noon.Add(time.Hour))
	if got := count(t, store, "a"); got != 2 {
		t.Errorf("%d copies", got)
	}
}

func TestWrongID(t *testing.T) {
	store := open(t)
	save(t, store, "a", settings(1), noon)
	for _, id := range []string{"", "20261231T120001Z", "../20261231T120000Z", "20261231T120000Z.json"} {
		if _, err := store.Read("a", id); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%q: %v", id, err)
		}
	}
}
