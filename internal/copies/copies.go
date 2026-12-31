// Package copies keeps the settings of the panels in files, so that they can
// be put back after a mistake or on a new panel. A panel gives them without
// passwords and keys (GET /api/export).
package copies

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	maxCopies  = 30                 // for one panel; the oldest ones are deleted
	timeFormat = "20060102T150405Z" // of the file names
)

// ErrNotSettings: the panel sent something else or only a part.
var ErrNotSettings = errors.New("the answer holds no settings of a panel")

// copyID is the form of a file name without its ending. Nothing else is ever
// read or deleted.
var copyID = regexp.MustCompile(`^\d{8}T\d{6}Z$`)

// Copy is one saved copy.
type Copy struct {
	ID   string    `json:"id"`
	Time time.Time `json:"time"`
}

// Store holds the copies in a folder, with one folder inside for each panel.
type Store struct{ folder string }

// Open prepares the folder.
func Open(folder string) (*Store, error) {
	return &Store{folder}, os.MkdirAll(folder, 0o700)
}

// folderOf is the folder of a panel. Its name may have any characters, so the
// folder is called by a number made from it.
func (s *Store) folderOf(panel string) string {
	return filepath.Join(s.folder, fmt.Sprintf("%x", sha256.Sum256([]byte(panel)))[:16])
}

// Save stores the settings of a panel when they differ from the last copy.
func (s *Store) Save(panel string, settings []byte, now time.Time) error {
	next, err := parse(settings)
	if err != nil {
		return err
	}
	all, err := s.List(panel)
	if err != nil {
		return err
	}
	if len(all) > 0 {
		last, err := s.Read(panel, all[0].ID)
		if err != nil {
			return err
		}
		// A damaged last copy is no reason to stop making new ones.
		if old, err := parse(last); err == nil && reflect.DeepEqual(old, next) {
			return nil
		}
	}
	if err := write(s.folderOf(panel), now.UTC().Format(timeFormat), settings); err != nil {
		return err
	}
	return s.deleteOld(panel)
}

// parse checks that a text holds the whole settings of a USP Mini.
func parse(text []byte) (map[string]any, error) {
	var settings map[string]any
	if json.Unmarshal(text, &settings) != nil {
		return nil, ErrNotSettings
	}
	_, hasClock := settings["clock"].(map[string]any)
	if _, hasName := settings["hostname"].(string); !hasClock || !hasName {
		return nil, ErrNotSettings
	}
	return settings, nil
}

// write makes a file that is either whole or not there. Only the user of the
// Hub may read it: it has the names of the Wi-Fi networks.
func write(folder, id string, text []byte) error {
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return err
	}
	file, err := os.CreateTemp(folder, ".new-*")
	if err != nil {
		return err
	}
	_, err = file.Write(append(bytes.TrimSpace(text), '\n'))
	err = errors.Join(err, file.Sync(), file.Close())
	if err == nil {
		err = os.Rename(file.Name(), filepath.Join(folder, id+".json"))
	}
	if err != nil {
		_ = os.Remove(file.Name())
	}
	return err
}

// List gives the copies of a panel, the newest first.
func (s *Store) List(panel string) ([]Copy, error) {
	entries, err := os.ReadDir(s.folderOf(panel))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	all := []Copy{}
	for _, entry := range entries {
		id, isCopy := strings.CutSuffix(entry.Name(), ".json")
		if !isCopy || !copyID.MatchString(id) || !entry.Type().IsRegular() {
			continue
		}
		if made, err := time.Parse(timeFormat, id); err == nil {
			all = append(all, Copy{id, made})
		}
	}
	slices.Reverse(all) // the folder is sorted by name, so by time
	return all, nil
}

// Read gives one copy as the panel sent it.
func (s *Store) Read(panel, id string) ([]byte, error) {
	if !copyID.MatchString(id) {
		return nil, os.ErrNotExist
	}
	return os.ReadFile(filepath.Join(s.folderOf(panel), id+".json"))
}

// deleteOld keeps the newest copies of a panel.
func (s *Store) deleteOld(panel string) error {
	all, err := s.List(panel)
	if err != nil {
		return err
	}
	for len(all) > maxCopies {
		last := all[len(all)-1]
		if err := os.Remove(filepath.Join(s.folderOf(panel), last.ID+".json")); err != nil {
			return err
		}
		all = all[:len(all)-1]
	}
	return nil
}
