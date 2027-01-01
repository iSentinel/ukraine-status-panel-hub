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
	if err := s.deleteOld(now); err != nil {
		return err
	}
	names, err := s.files()
	for _, name := range names {
		err = errors.Join(err, s.read(name))
	}
	return err
}

// files lists the months on the disk, the oldest first.
func (s *Store) files() ([]string, error) {
	entries, err := os.ReadDir(s.folder) // sorted by name, so by time
	var names []string
	for _, entry := range entries {
		if ours.MatchString(entry.Name()) {
			names = append(names, entry.Name())
		}
	}
	return names, err
}

// deleteOld deletes the months that are too old.
func (s *Store) deleteOld(now time.Time) error {
	oldest := monthOf(s.date(now.AddDate(0, -keepMonths, 0)))
	names, err := s.files()
	for _, name := range names {
		if name < oldest {
			err = errors.Join(err, os.Remove(filepath.Join(s.folder, name)))
		}
	}
	return err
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

// save writes the months that have changed; in a new month it also deletes the
// oldest. The Hub goes on when this fails, for example on a full disk, and
// tries again the next time. The caller holds the lock.
func (s *Store) save(now time.Time) {
	before := s.saved
	s.saved = now
	if s.folder == "" {
		return
	}
	var failure error
	for month := range s.months {
		err := s.writeMonth(month)
		if err == nil {
			delete(s.months, month)
		}
		failure = errors.Join(failure, err)
	}
	if monthOf(s.date(before)) != monthOf(s.date(now)) {
		failure = errors.Join(failure, s.deleteOld(now))
	}
	if failure != nil && !s.failed {
		slog.Error("the statistics were not written", "error", failure)
	}
	s.failed = failure != nil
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
