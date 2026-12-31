package copies

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

var noon = time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)

// export is the answer of the real settings code of USP Mini (main of
// December 2026, GET /api/export of its screen simulator).
//
//go:embed testdata/export.json
var export string

// settings is an answer of a panel with this brightness.
func settings(brightness int) []byte {
	return []byte(strings.Replace(export, `"brightness":50`, fmt.Sprintf(`"brightness":%d`, brightness), 1))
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
	save(t, store, name, append([]byte("\n "), settings(1)...), noon.Add(time.Hour))
	if got := count(t, store, name); got != 1 {
		t.Errorf("%d copies of the same settings", got)
	}
	save(t, store, name, settings(2), noon.Add(2*time.Hour))
	save(t, store, name, settings(1), noon.Add(3*time.Hour)) // the first ones again
	all, _ := store.List(name)
	if len(all) != 3 || !all[0].Time.Equal(noon.Add(3*time.Hour)) || all[2].ID != "20261231T120000Z" {
		t.Fatalf("wrong copies: %+v", all)
	}
	var got, want map[string]any
	text, err := store.Read(name, all[1].ID)
	if err := errors.Join(err, json.Unmarshal(text, &got), json.Unmarshal(settings(2), &want)); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) || got["brightness"] != 2.0 {
		t.Errorf("the copy differs: %s", text)
	}
	if got := count(t, store, "Office"); got != 0 {
		t.Errorf("another panel has %d copies", got)
	}
	if entries, _ := os.ReadDir(filepath.Dir(store.folder)); len(entries) != 1 {
		t.Errorf("something was written outside: %v", entries)
	}
}

// TestOnlySafeSettings: only a whole answer without secrets becomes a file.
func TestOnlySafeSettings(t *testing.T) {
	with := func(old, new string) string {
		if !strings.Contains(export, old) {
			t.Fatalf("%s is not in the sample", old)
		}
		return strings.Replace(export, old, new, 1)
	}
	for text, want := range map[string]error{
		"": ErrNotSettings, "<!DOCTYPE html>": ErrNotSettings, "[]": ErrNotSettings, "null": ErrNotSettings,
		export[:len(export)-3]:                                                 ErrNotSettings,
		export + "{}":                                                          ErrNotSettings,
		`{"hostname":"x","clock":{}}`:                                          ErrNotSettings,
		with(`"mode":"mini"`, `"mode":"tv"`):                                   ErrNotSettings,
		with(`"lang":"uk",`, ""):                                               ErrNotSettings,
		with(`"rotation":0`, `"rotation":"0"`):                                 ErrNotSettings,
		with(`"display":`, `"other":`):                                         ErrNotSettings,
		with(`"display":{`, `"display":{},"other":{`):                          ErrNotSettings,
		with(`"rGain":100`, `"rGain":null`):                                    ErrNotSettings,
		with(`"wifi":[]`, `"wifi":["a",1]`):                                    ErrNotSettings,
		with(`"wifi":[]`, `"wifi":[{"ssid":"a","passSet":true},{"ssid":"b"}]`): ErrNotSettings,
		with(`"wifi":[]`, `"wifi":{}`):                                         ErrNotSettings,
		with(`"miniDistrict":{"key":""`, `"miniDistrict":{"key":{"a":"b"}`):    ErrNotSettings,
		with(`"miniDistrict":{"key":""`, `"miniDistrict":{"key":["b"]`):        ErrNotSettings,
		with(`"mode":`, `"clock.miniDistrict.key":"b","mode":`):                ErrSecret,
		with(`"mode":`, `"clock.miniDistrict":{"key":"b"},"mode":`):            ErrSecret,
		with(`"wifi":[]`, `"wifi":[{"ssid":"a","passSet":true}]`):              nil,
		with(`"wifi":[]`, `"wifi":[{"ssid":"a","passSet":true,"pass":"b"}]`):   ErrSecret,
		with(`"mode":`, `"staPass":"","mode":`):                                ErrSecret,
		with(`"user":"admin"`, `"user":"admin","pass":"b"`):                    ErrSecret,
		with(`"keySet":false`, `"keySet":true,"key":"b"`):                      ErrSecret,
		with(`"topic":""`, `"topic":"","Password":"b"`):                        ErrSecret,
		with(`"mode":`, `"clock":{"token":"b"},"mode":`):                       nil, // the second "clock" counts
		export: nil,
	} {
		store := open(t)
		err := store.Save("a", []byte(text), noon)
		if !errors.Is(err, want) {
			t.Errorf("%.60s: %v", text, err)
		}
		all, _ := store.List("a")
		if (len(all) == 1) != (want == nil) {
			t.Errorf("%.60s: %d copies", text, len(all))
		}
		if want == nil {
			if saved, _ := store.Read("a", all[0].ID); strings.Contains(string(saved), "token") {
				t.Error("a field that was not checked is in the file")
			}
		}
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
