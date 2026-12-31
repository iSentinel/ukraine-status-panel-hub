package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sync"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/config"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/setup"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/web"
)

// editor lets the page read and change the setup.
type editor struct {
	store   *setup.Store
	options options
	restart func() // starts the Hub again with the new setup

	mu    sync.Mutex
	file  *config.File
	saved setup.Secrets // typed on the page
	given setup.Secrets // from the environment; the page wins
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
	return setup.Secrets{Calendars: links, Proxmox: o.proxmoxToken, Values: o.valuesKey}
}

// Setup gives the setup for the page. Of the secrets it says only whether
// they are known.
func (e *editor) Setup() web.Setup {
	e.mu.Lock()
	defer e.mu.Unlock()
	all := e.saved.Or(e.given).For(e.file)
	known := web.KnownSecrets{Calendars: map[string]bool{}, Proxmox: all.Proxmox != "", Values: all.Values != ""}
	for name := range all.Calendars {
		known.Calendars[name] = true
	}
	return web.Setup{File: e.file, Known: known, Revision: revisionOf(e.file)}
}

// revisionOf changes with every change of the setup.
func revisionOf(file *config.File) string {
	text, _ := json.Marshal(file) // plain texts and numbers always work
	sum := sha256.Sum256(text)
	return hex.EncodeToString(sum[:8])
}

// Save checks a new setup, writes it and starts the Hub again with it.
func (e *editor) Save(change web.SetupChange) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if change.Revision != revisionOf(e.file) {
		return web.ErrOldSetup
	}
	file, err := config.Parse(change.File)
	if err != nil {
		return err
	}
	saved := change.Secrets.Or(e.saved)
	if _, err := prepare(file, saved.Or(givenSecrets(file, e.options)), e.options); err != nil {
		return err
	}
	if err := e.store.Save(file, saved); err != nil {
		return fmt.Errorf("%w: %w", web.ErrNotSaved, err)
	}
	slog.Info("the setup was changed on the page")
	e.file, e.saved = file, saved.For(file)
	e.restart()
	return nil
}
