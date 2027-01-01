package history

import (
	"bufio"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/fleet"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/health"
)

// line is one line of a file: a point of a panel, an event or an incident.
type line struct {
	Panel    string           `json:"p,omitempty"`
	Point    *Point           `json:"v,omitempty"`
	Event    *fleet.Event     `json:"e,omitempty"`
	Incident *health.Incident `json:"i,omitempty"`
}

// ours is the form of the file names. Other files are never read or deleted.
var ours = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}\.jsonl$`)

// fileOf is the name of the file for a day.
func fileOf(day time.Time) string { return day.UTC().Format(time.DateOnly) + ".jsonl" }

// load reads all files that are not too old.
func (s *Store) load(now time.Time) error {
	if err := os.MkdirAll(s.folder, 0o750); err != nil {
		return err
	}
	names, err := s.files()
	if err != nil {
		return err
	}
	oldest := now.Add(-keep)
	for _, name := range names {
		if name >= fileOf(oldest) {
			if err := s.read(name, oldest); err != nil {
				return err
			}
		}
	}
	for name := range s.points { // the clock of the computer may have been changed
		slices.SortFunc(s.points[name], func(a, b Point) int { return int(a.Time - b.Time) })
	}
	return s.canWrite()
}

// files lists the days in the folder, the oldest first.
func (s *Store) files() ([]string, error) {
	entries, err := os.ReadDir(s.folder)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		if ours.MatchString(entry.Name()) && entry.Type().IsRegular() {
			names = append(names, entry.Name())
		}
	}
	return names, nil
}

// read takes over one file. A line that is cut off, as after a power failure,
// is left out.
func (s *Store) read(name string, oldest time.Time) error {
	file, err := os.Open(filepath.Join(s.folder, name))
	if err != nil {
		return err
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		var next line
		if json.Unmarshal(scanner.Bytes(), &next) != nil {
			continue
		}
		if next.Point != nil && next.Point.Time >= oldest.Unix() {
			s.points[next.Panel] = append(s.points[next.Panel], *next.Point)
		}
		if next.Event != nil && !next.Event.Time.Before(oldest) {
			if len(s.events) == fleet.MaxEvents { // the page shows no more than these
				s.events = slices.Delete(s.events, 0, 1)
			}
			s.events = append(s.events, *next.Event)
		}
		if next.Incident != nil && !next.Incident.Time.Before(oldest) {
			s.addIncident(*next.Incident)
		}
	}
	if errors.Is(scanner.Err(), bufio.ErrTooLong) {
		slog.Warn("a file of the history is damaged, a part of it was left out", "file", name)
		return nil
	}
	return scanner.Err()
}

// canWrite tells at the start, and not five minutes later, that the folder
// belongs to somebody else.
func (s *Store) canWrite() error {
	file, err := os.CreateTemp(s.folder, ".test-*")
	if err != nil {
		return err
	}
	return errors.Join(file.Close(), os.Remove(file.Name()))
}

// write adds a line to the file of today. The Hub goes on when this fails, for
// example on a full disk. The caller holds the lock.
func (s *Store) write(next line, now time.Time) {
	if s.folder == "" {
		return
	}
	err := s.appendLine(next, fileOf(now))
	if err != nil && !s.failed {
		slog.Error("the history was not written", "error", err)
	}
	s.failed = err != nil
	if today := fileOf(now); today != s.day {
		s.day = today
		s.deleteOld(now)
	}
}

// appendLine writes one line at the end of a file. After a line that was cut
// off it begins a new one, or both would be lost.
func (s *Store) appendLine(next line, name string) error {
	text, err := json.Marshal(next)
	if err != nil {
		return err
	}
	file, err := os.OpenFile(filepath.Join(s.folder, name), os.O_APPEND|os.O_CREATE|os.O_RDWR, 0o640)
	if err != nil {
		return err
	}
	if !endsWithLine(file) {
		text = append([]byte{'\n'}, text...)
	}
	_, err = file.Write(append(text, '\n'))
	return errors.Join(err, file.Close())
}

// endsWithLine says whether the last line of a file has its line end. An
// empty file needs none.
func endsWithLine(file *os.File) bool {
	info, err := file.Stat()
	if err != nil || info.Size() == 0 {
		return err == nil
	}
	last := make([]byte, 1)
	_, err = file.ReadAt(last, info.Size()-1)
	return err == nil && last[0] == '\n'
}

// deleteOld removes the files of days that are too old.
func (s *Store) deleteOld(now time.Time) {
	names, err := s.files()
	if err != nil {
		slog.Warn("old files of the history were not deleted", "error", err)
		return
	}
	for _, name := range names {
		if name < fileOf(now.Add(-keep)) {
			if err := os.Remove(filepath.Join(s.folder, name)); err != nil {
				slog.Warn("an old file of the history was not deleted", "error", err)
			}
		}
	}
}
