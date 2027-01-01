package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"time"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/calendar"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/config"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/copies"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/fleet"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/history"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/notify"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/panel"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/setup"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/source"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/stats"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/values"
)

// minKey is the shortest key for sending values, in characters.
const minKey = 16

// parts is everything that a setup asks for, checked and ready to start.
type parts struct {
	file    *config.File
	readers map[string]source.Reader // sources that the Hub reads
	senders map[string]bool          // sources that send by themselves
	links   map[string]string        // of the calendars
	zone    *time.Location
	key     string        // for the programs that send values
	copies  *copies.Store // nil: no copies of the settings are wanted
	phone   *notify.Notifier
}

// prepare checks a setup with its secrets. Nothing runs yet, so the page can
// check a new setup before it is saved.
func prepare(file *config.File, secrets setup.Secrets, o options) (*parts, error) {
	made := &parts{file: file, key: secrets.Values, readers: map[string]source.Reader{},
		senders: map[string]bool{}, links: map[string]string{}}
	for _, name := range slices.Sorted(maps.Keys(file.Sources)) {
		reader, err := source.New(file.Sources[name], file.Language, source.Tokens{Proxmox: secrets.Proxmox, HomeAssistant: secrets.HomeAssistant})
		if err != nil {
			return nil, fmt.Errorf("source %q: %w", name, err)
		}
		if reader == nil {
			made.senders[name] = true
		} else {
			made.readers[name] = reader
		}
	}
	if len(made.senders) > 0 && len(made.key) < minKey {
		return nil, fmt.Errorf("a source of the type values needs USP_HUB_VALUES_KEY with at least %d characters", minKey)
	}
	var err error
	for name := range file.Calendars {
		if made.links[name], err = calendar.CheckLink(secrets.Calendars[name]); err != nil {
			return nil, fmt.Errorf("calendar %q, the variable %s: %w", name, config.LinkVariable(name), err)
		}
	}
	if made.zone, err = time.LoadLocation(file.Timezone); err != nil {
		return nil, err
	}
	if made.phone, err = newPhone(file, secrets, made.zone); err != nil {
		return nil, err
	}
	if file.SettingsCopies {
		made.copies, err = openCopies(o)
	}
	return made, err
}

// newPhone prepares the messages to the phone. Without any in the setup it
// sends nothing.
func newPhone(file *config.File, secrets setup.Secrets, zone *time.Location) (*notify.Notifier, error) {
	var wanted config.Notify
	if file.Notify != nil {
		wanted = *file.Notify
	}
	return notify.New(wanted, file.Language, zone, notify.Secrets{Token: secrets.Telegram, Address: secrets.Ntfy})
}

// listeners get everything that the Hub learns of the panels.
type listeners struct {
	*history.Store
	stats *stats.Store
	phone *notify.Notifier
}

// Poll passes on an answer of a panel.
func (l listeners) Poll(name string, status *panel.Status, now time.Time) {
	l.Store.Poll(name, status, now)
	l.stats.Poll(name, status, now)
}

// Event passes on what happened to a panel.
func (l listeners) Event(event fleet.Event) {
	l.Store.Event(event)
	l.phone.Event(event)
}

// Close writes what is not on the disk yet.
func (l listeners) Close() {
	l.Store.Close()
	l.stats.Close()
}

// listen opens the history and the statistics in the data folder; without one
// they stay in memory.
func (p *parts) listen(data string) (listeners, error) {
	past, err := history.Open(data, time.Now())
	if err != nil {
		return listeners{}, fmt.Errorf("the folder for the history: %w", err)
	}
	folder := ""
	if data != "" {
		folder = filepath.Join(data, "statistics")
	}
	counted, err := stats.Open(folder, p.zone, time.Now())
	if err != nil {
		return listeners{}, fmt.Errorf("the folder for the statistics: %w", err)
	}
	return listeners{past, counted, p.phone}, nil
}

// start begins to read the sources and the calendars until ctx ends.
func (p *parts) start(ctx context.Context) (*values.Board, *calendar.Board) {
	board := values.NewBoard(slices.Sorted(maps.Keys(p.file.Sources)), p.file.Show)
	for name, reader := range p.readers {
		go source.Watch(ctx, name, reader, board)
	}
	calendars := calendar.NewBoard(p.file.Calendars, p.zone)
	for name, link := range p.links {
		go calendar.Watch(ctx, name, link, calendars)
	}
	return board, calendars
}

// openCopies prepares the folder for the copies of the settings. They hold the
// names of the Wi-Fi networks and the place of the home, so not everyone at
// home may download them.
func openCopies(o options) (*copies.Store, error) {
	if o.data == "" {
		return nil, errors.New(`"settingsCopies" needs the option -data with a folder`)
	}
	if o.hubPassword == "" {
		return nil, errors.New(`"settingsCopies" needs the password of the page, USP_HUB_PASSWORD`)
	}
	store, err := copies.Open(filepath.Join(o.data, "settings"))
	if err != nil {
		return nil, fmt.Errorf("the folder for the copies of the settings: %w", err)
	}
	return store, nil
}
