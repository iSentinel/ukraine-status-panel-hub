package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/alerts"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/calendar"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/config"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/copies"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/fleet"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/health"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/history"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/notify"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/panel"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/rules"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/setup"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/share"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/source"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/stats"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/values"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/web"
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
	alerts  *alerts.Server // nil: not wanted
	shared  *share.Store   // nil: not wanted
}

// prepare checks a setup with its secrets. Nothing runs yet, so the page can
// check a new setup before it is saved.
func prepare(file *config.File, secrets setup.Secrets, o options) (*parts, error) {
	made := &parts{file: file, key: secrets.Values, readers: map[string]source.Reader{},
		senders: map[string]bool{}, links: map[string]string{}}
	if err := made.addSources(secrets); err != nil {
		return nil, err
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
	if file.AlertServer {
		if made.alerts, err = newAlerts(secrets, o); err != nil {
			return nil, err
		}
	}
	if file.ShareData {
		made.shared = share.New()
	}
	if file.SettingsCopies {
		made.copies, err = openCopies(o)
	}
	return made, err
}

// addSources makes the readers of the sources of values.
func (p *parts) addSources(secrets setup.Secrets) error {
	for _, name := range slices.Sorted(maps.Keys(p.file.Sources)) {
		reader, err := source.New(p.file.Sources[name], p.file.Language, source.Tokens{Proxmox: secrets.Proxmox, HomeAssistant: secrets.HomeAssistant})
		if err != nil {
			return fmt.Errorf("source %q: %w", name, err)
		}
		if reader == nil {
			p.senders[name] = true
		} else {
			p.readers[name] = reader
		}
	}
	if len(p.senders) > 0 && len(p.key) < minKey {
		return fmt.Errorf("a source of the type values needs USP_HUB_VALUES_KEY with at least %d characters", minKey)
	}
	return nil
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

// newAlerts prepares the alert server.
func newAlerts(secrets setup.Secrets, o options) (*alerts.Server, error) {
	if o.data == "" {
		return nil, errors.New(`"alertServer" needs the option -data with a folder`)
	}
	if !alerts.IsKey(secrets.AlertKey) {
		return nil, errors.New(`"alertServer" needs USP_HUB_ALERT_KEY with 32 letters and digits`)
	}
	return alerts.New(alerts.Options{Listen: o.alertListen, Key: secrets.AlertKey, Token: secrets.AlertsInUA, Folder: o.data}), nil
}

// listeners get everything that the Hub learns of the panels.
type listeners struct {
	*history.Store
	stats *stats.Store
	watch *health.Watcher
	phone *notify.Notifier
}

// Poll passes on an answer of a panel.
func (l listeners) Poll(name string, status *panel.Status, now time.Time) {
	l.Store.Poll(name, status, now)
	l.stats.Poll(name, status, now)
	l.watch.Poll(name, status, now)
}

// Event passes on what happened to a panel.
func (l listeners) Event(event fleet.Event) {
	l.Store.Event(event)
	l.watch.Event(event)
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
	return listeners{past, counted, health.New(past), p.phone}, nil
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

// serveOwn adds to the page what the Hub does for the panels.
func (p *parts) serveOwn(settings *web.Options, all *fleet.Fleet) {
	if p.alerts != nil {
		settings.Alerts = p.alerts
	}
	if p.shared != nil {
		settings.Shared = p.shared
	}
	settings.Connect = func(ctx context.Context, hub netip.AddrPort) []fleet.Connected {
		return all.Connect(ctx, p.forPanels(hub))
	}
}

// startLoops starts everything that works until ctx ends.
func (p *parts) startLoops(ctx context.Context, all *fleet.Fleet, board *values.Board) *sync.WaitGroup {
	loops := new(sync.WaitGroup)
	loops.Go(func() { all.Run(ctx) })
	loops.Go(func() { rules.New(p.file.Rules, all.Notice, p.phone.Tell).Run(ctx, board.Snapshot) })
	loops.Go(func() { p.phone.Run(ctx, all.Snapshot, board.Snapshot) })
	if p.alerts != nil {
		loops.Go(func() { p.alerts.Run(ctx) })
	}
	if p.shared != nil {
		loops.Go(func() { p.shared.Run(ctx) })
	}
	return loops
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

// forPanels are the settings that lead a panel to this Hub. hub is the
// address of its page at home.
func (p *parts) forPanels(hub netip.AddrPort) map[string]any {
	settings := map[string]any{}
	if p.alerts != nil {
		settings["alertRelay"] = p.alerts.ForPanel(hub.Addr())
	}
	if p.shared != nil {
		settings["hub"] = hub.String()
	}
	return settings
}
