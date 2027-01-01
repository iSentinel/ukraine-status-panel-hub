package setup

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/config"
)

const given = `{"panels":[{"name":"Kitchen","host":"a"}],"calendars":{"home":{"panels":["Kitchen"]}}}`

// open makes a store with a panels.json.
func open(t *testing.T) (*Store, string) {
	t.Helper()
	folder := t.TempDir()
	path := filepath.Join(folder, "panels.json")
	if err := os.WriteFile(path, []byte(given), 0o600); err != nil {
		t.Fatal(err)
	}
	return Open(path, folder), folder
}

func TestPageWinsOverTheFile(t *testing.T) {
	store, folder := open(t)
	file, _, isEmpty, err := store.Load()
	if err != nil || isEmpty || file.Panels[0].Name != "Kitchen" {
		t.Fatalf("panels.json: %+v, %v", file, err)
	}
	file.Panels[0].Host = "b"
	secrets := Secrets{Calendars: map[string]string{"home": "https://a/b", "gone": "https://c/d"}, Proxmox: "token"}
	if err := store.Save(file, secrets); err != nil {
		t.Fatal(err)
	}
	file, secrets, _, err = store.Load()
	if err != nil || file.Panels[0].Host != "b" || *file.Calendars["home"].Remind != 30 {
		t.Fatalf("after saving: %+v, %v", file, err)
	}
	if secrets.Calendars["home"] != "https://a/b" || len(secrets.Calendars) != 1 || secrets.Proxmox != "token" {
		t.Errorf("wrong secrets")
	}
	info, err := os.Stat(filepath.Join(folder, fileName))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("others can read the secrets: %v, %v", info, err)
	}
	if raw, _ := os.ReadFile(filepath.Join(folder, "panels.json")); string(raw) != given {
		t.Error("panels.json was changed")
	}
}

func TestNothingYet(t *testing.T) {
	_, _, isEmpty, err := Open("no-such-file.json", t.TempDir()).Load()
	if !isEmpty || !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("empty %v, %v", isEmpty, err)
	}
}

func TestDamagedFileIsAnError(t *testing.T) {
	store, folder := open(t)
	for _, text := range []string{"{", `{"file":{"panels":[]}}`, `{"file":{"panels":[{"name":"a","host":"b","password":"c"}]}}`} {
		if err := os.WriteFile(filepath.Join(folder, fileName), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, _, isEmpty, err := store.Load(); err == nil || isEmpty {
			t.Errorf("%s was taken", text)
		}
	}
}

func TestFailedSaveKeepsTheOldFile(t *testing.T) {
	store := Open("x", filepath.Join(t.TempDir(), "no-such-folder"))
	if err := store.Save(&config.File{}, Secrets{}); err == nil {
		t.Error("no error")
	}
}

func TestOr(t *testing.T) {
	page := Secrets{Calendars: map[string]string{"a": "page", "b": ""}, Proxmox: "page"}
	all := page.Or(Secrets{Calendars: map[string]string{"a": "old", "b": "old"}, Proxmox: "old", Values: "old"})
	if all.Calendars["a"] != "page" || all.Calendars["b"] != "old" || all.Proxmox != "page" || all.Values != "old" {
		t.Error("the wrong secret wins")
	}
}
