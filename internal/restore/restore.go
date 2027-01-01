// Package restore puts a saved copy of the settings back on a panel, or on the
// new panel that takes its place.
package restore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/config"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/copies"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/panel"
)

// The reasons why nothing was sent.
var (
	ErrNoCopy  = errors.New("there is no such copy")
	ErrNoPanel = errors.New("there is no such panel")
	ErrBusy    = errors.New("the Hub is restoring a panel already")
	ErrAlert   = errors.New("there is an air alert now, try again after it")
	ErrTaken   = errors.New("this address belongs to a panel of the Hub already")
)

// ErrUnsure means that the settings were sent and the panel did not confirm
// them. It may have taken them, so the Hub does not send them again by itself.
var ErrUnsure = errors.New("the panel did not confirm the settings")

const (
	prepareTime = 25 * time.Second // three requests of 8 s at most and a file
	importTime  = 10 * time.Second
	// MaxTime is the longest time that Restore takes.
	MaxTime = prepareTime + importTime
)

// network are the settings that decide how the panel is reached. They stay as
// they are: a copy has no passwords, so the panel could be lost with them.
var network = []string{"hostname", "wifi", "staSsid", "staPassSet", "apSsid", "apPassSet", "auth"}

// device are the settings of the glass, which can differ between two panels.
var device = []string{"backlightInverted", "display"}

// Client talks to a panel. panel.Client is the real one.
type Client interface {
	Read(ctx context.Context, target config.Panel) (panel.Status, error)
	Settings(ctx context.Context, target config.Panel) ([]byte, error)
	Import(ctx context.Context, target config.Panel, body []byte) error
}

// Copies holds the saved settings. copies.Store is the real one.
type Copies interface {
	Read(panel, id string) ([]byte, error)
	Save(panel string, settings []byte, now time.Time) error
}

// Restorer restores one panel at a time.
type Restorer struct {
	panels []config.Panel
	client Client
	copies Copies
	busy   sync.Mutex
}

// New makes a Restorer for the panels of the setup.
func New(panels []config.Panel, client Client, copies Copies) *Restorer {
	return &Restorer{panels: panels, client: client, copies: copies}
}

// Restore sends a copy to its panel; the panel then starts again by itself.
// With an address the copy goes to the new panel there, and the one of the
// list is not touched.
func (r *Restorer) Restore(ctx context.Context, name, id, host string) error {
	if !r.busy.TryLock() {
		return ErrBusy
	}
	defer r.busy.Unlock()
	target, err := r.target(name, host)
	if err != nil {
		return err
	}
	saved, err := r.copies.Read(name, id)
	if errors.Is(err, os.ErrNotExist) {
		return ErrNoCopy
	}
	if err != nil {
		return err
	}
	isNew := host != ""
	body, err := choose(saved, isNew)
	if err != nil {
		return err
	}
	if err := r.prepare(ctx, target, isNew); err != nil {
		return err
	}
	if err := r.send(ctx, target, body); err != nil {
		return err
	}
	slog.Info("settings restored", "panel", name, "copy", id, "new panel", isNew)
	return nil
}

// send gives the settings to the panel, once. It does not stop in the middle
// when the owner closes the page.
func (r *Restorer) send(ctx context.Context, target config.Panel, body []byte) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), importTime)
	defer cancel()
	err := r.client.Import(ctx, target, body)
	if errors.Is(err, panel.ErrNoAnswer) {
		return fmt.Errorf("%w: %w", ErrUnsure, err)
	}
	return err
}

// target finds the panel in the list. A new one has the usual login name and
// an address that no panel of the list has: nothing of that one would be saved.
func (r *Restorer) target(name, host string) (config.Panel, error) {
	index := slices.IndexFunc(r.panels, func(one config.Panel) bool { return one.Name == name })
	if index < 0 {
		return config.Panel{}, ErrNoPanel
	}
	if host == "" {
		return r.panels[index], nil
	}
	if config.HasAddress(r.panels, host) {
		return config.Panel{}, ErrTaken
	}
	return config.NewPanel(name, host)
}

// prepare makes sure that there is a panel without an alert, and saves what it
// has now: so the owner can go back. The settings of a new panel are of no use.
// Saving takes time, so the alert is looked at once more after it.
func (r *Restorer) prepare(ctx context.Context, target config.Panel, isNew bool) error {
	ctx, cancel := context.WithTimeout(ctx, prepareTime)
	defer cancel()
	if err := r.checkAlert(ctx, target); err != nil || isNew {
		return err
	}
	now, err := r.client.Settings(ctx, target)
	if err == nil {
		err = r.copies.Save(target.Name, now, time.Now())
	}
	if err != nil {
		return fmt.Errorf("the settings of now were not saved first: %w", err)
	}
	return r.checkAlert(ctx, target)
}

// checkAlert asks the panel whether there is an alert now.
func (r *Restorer) checkAlert(ctx context.Context, target config.Panel) error {
	status, err := r.client.Read(ctx, target)
	if err == nil && (status.Alert == "active" || status.Alert == "stale-active") {
		return ErrAlert
	}
	return err
}

// choose leaves out of a copy what must not be changed. A panel keeps every
// setting that it does not get.
func choose(saved []byte, isNew bool) ([]byte, error) {
	settings, err := copies.Check(saved)
	if err != nil {
		return nil, err
	}
	without := network
	if isNew {
		without = slices.Concat(network, device)
	}
	for _, name := range without {
		delete(settings, name)
	}
	return json.Marshal(settings)
}
