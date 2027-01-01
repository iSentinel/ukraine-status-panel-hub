package stats

import (
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/disk"
)

// ours is the form of the file names, one file for every month. Other files
// are never read or deleted.
var ours = regexp.MustCompile(`^\d{4}-\d{2}\.json$`)

// monthOf is the month of a date such as 2026-12-31.
func monthOf(date string) string { return date[:len("2026-12")] }

// load reads the months that are not too old and deletes the others.
func (s *Store) load(now time.Time) error {
	if err := os.MkdirAll(s.folder, 0o700); err != nil {
		return err
	}
	entries, err := os.ReadDir(s.folder) // sorted by name, so by time
	if err != nil {
		return err
	}
	oldest := monthOf(s.date(now.AddDate(0, -keepMonths, 0)))
	for _, entry := range entries {
		name := entry.Name()
		switch {
		case !ours.MatchString(name):
		case name < oldest:
			err = os.Remove(filepath.Join(s.folder, name))
		default:
			err = s.read(name)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// read takes over one month. A damaged file is put aside: the Hub must work
// without it.
func (s *Store) read(name string) error {
	path := filepath.Join(s.folder, name)
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var month map[string][]Day
	if err := json.Unmarshal(raw, &month); err != nil {
		slog.Warn("a file of the statistics is damaged and was put aside", "file", name, "error", err)
		return os.Rename(path, path+".damaged")
	}
	for panel, days := range month {
		for _, day := range days {
			if len(day.Date) == len(time.DateOnly) && strings.HasPrefix(day.Date, strings.TrimSuffix(name, ".json")) {
				s.days[panel] = append(s.days[panel], day)
			}
		}
	}
	return nil
}

// save writes the month of now and, on its first day, the one before. The Hub
// goes on when this fails, for example on a full disk. The caller holds the lock.
func (s *Store) save(now time.Time) {
	before := s.saved
	s.saved = now
	if s.folder == "" {
		return
	}
	month, last := monthOf(s.date(now)), monthOf(s.date(before))
	err := s.writeMonth(month)
	if last != month {
		err = errors.Join(err, s.writeMonth(last))
	}
	if err != nil && !s.failed {
		slog.Error("the statistics were not written", "error", err)
	}
	s.failed = err != nil
}

// writeMonth writes the days of all panels in a month.
func (s *Store) writeMonth(month string) error {
	days := map[string][]Day{}
	for panel, all := range s.days {
		for _, day := range all {
			if monthOf(day.Date) == month {
				days[panel] = append(days[panel], day)
			}
		}
	}
	if len(days) == 0 {
		return nil
	}
	text, err := json.Marshal(days)
	if err != nil {
		return err
	}
	return disk.Replace(filepath.Join(s.folder, month+".json"), text)
}

// Close writes the last minutes. Call it before the Hub stops.
func (s *Store) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.save(time.Now())
}
