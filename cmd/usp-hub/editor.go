package main

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sync"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/alerts"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/config"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/setup"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/web"
)

// editor lets the page read and change the setup.
type editor struct {
	store   *setup.Store
	options options
	restart func() // starts the Hub again with the new setup

	mu      sync.Mutex
	file    *config.File
	saved   setup.Secrets // typed on the page
	given   setup.Secrets // from the environment; the page wins
	isEnded bool          // it has saved a setup; the next start has its own editor
}

// loadSetup reads the setup and the secrets. A new Hub without any file starts
// with an empty list when its page can fill it.
func loadSetup(o options) (*editor, error) {
	// Panels with a password must not become readable to everyone at home.
	if o.panelPassword != "" && o.hubPassword == "" {
		return nil, errors.New("USP_PANEL_PASSWORD is set, so set USP_HUB_PASSWORD too")
	}
	store := setup.Open(o.panels, o.data)
	file, saved, isEmpty, err := store.Load()
	if isEmpty && o.canEdit() {
		file, err = &config.File{Language: "uk", Timezone: "Europe/Kyiv"}, nil
		slog.Info("there are no panels yet: add them on the page of the Hub")
	}
	if err != nil {
		return nil, err
	}
	return &editor{store: store, options: o, file: file, saved: saved, given: givenSecrets(file, o)}, nil
}

// givenSecrets are the secrets from the environment.
func givenSecrets(file *config.File, o options) setup.Secrets {
	links := map[string]string{}
	for name := range file.Calendars {
		links[name] = os.Getenv(config.LinkVariable(name))
	}
	return setup.Secrets{Calendars: links, Proxmox: o.proxmoxToken, HomeAssistant: o.homeToken, Values: o.valuesKey,
		Telegram: o.telegramToken, Ntfy: o.ntfy, AlertKey: o.alertKey, AlertsInUA: o.alertsToken}
}

// Setup gives the setup for the page. Of the secrets it says only whether
// they are known.
func (e *editor) Setup() web.Setup {
	e.mu.Lock()
	defer e.mu.Unlock()
	all := e.saved.Or(e.given).For(e.file)
	known := web.KnownSecrets{Calendars: map[string]bool{}, Proxmox: all.Proxmox != "", HomeAssistant: all.HomeAssistant != "", Values: all.Values != "",
		Telegram: all.Telegram != "", Ntfy: all.Ntfy != "", AlertKey: all.AlertKey != "", AlertsInUA: all.AlertsInUA != ""}
	for name := range all.Calendars {
		known.Calendars[name] = true
	}
	return web.Setup{File: e.file, Known: known, Revision: e.store.Revision(e.file)}
}

// Save checks a new setup, writes it and starts the Hub again with it. It
// works once: a slow request of this run must not write over the next one.
func (e *editor) Save(change web.SetupChange) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.isEnded {
		return web.ErrRestarting
	}
	if change.Revision != e.store.Revision(e.file) {
		return web.ErrOldSetup
	}
	file, err := config.Parse(change.File)
	if err != nil {
		return err
	}
	saved := change.Secrets.Or(e.saved)
	given := givenSecrets(file, e.options)
	if file.AlertServer && saved.Or(given).AlertKey == "" {
		saved.AlertKey = alerts.NewKey()
	}
	if _, err := prepare(file, saved.Or(given), e.options); err != nil {
		return err
	}
	if err := e.store.Save(file, saved); err != nil {
		return fmt.Errorf("%w: %w", web.ErrNotSaved, err)
	}
	slog.Info("the setup was changed on the page")
	e.file, e.saved = file, saved.For(file)
	e.isEnded = true
	e.restart()
	return nil
}
