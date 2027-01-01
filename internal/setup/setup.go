// Package setup keeps what the owner has set on the page of the Hub: the list
// of panels with everything else of panels.json, and the secrets for it.
//
// The Hub may only read panels.json, so the page writes to a file of its own
// in the data folder. When that file is there, the Hub uses it and not
// panels.json. Delete it to go back.
package setup

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/config"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/disk"
)

// fileName is the file in the data folder.
const fileName = "setup.json"

// Secrets are what must never be shown again. An empty text: not known.
type Secrets struct {
	Calendars     map[string]string `json:"calendars,omitempty"`     // name: its link
	Proxmox       string            `json:"proxmox,omitempty"`       // user@realm!name=secret
	HomeAssistant string            `json:"homeAssistant,omitempty"` // long-lived access token
	Values        string            `json:"values,omitempty"`        // key of the programs that send values
	Telegram      string            `json:"telegram,omitempty"`      // token of the bot
	Ntfy          string            `json:"ntfy,omitempty"`          // address of the topic
	AlertKey      string            `json:"alertKey,omitempty"`      // signs the messages of the alert server
	AlertsInUA    string            `json:"alertsInUa,omitempty"`    // personal token of alerts.in.ua
}

// Or fills the gaps with other secrets.
func (s Secrets) Or(other Secrets) Secrets {
	links := map[string]string{}
	for _, some := range []map[string]string{other.Calendars, s.Calendars} {
		for name, link := range some {
			if link != "" {
				links[name] = link
			}
		}
	}
	return Secrets{
		Calendars:     links,
		Proxmox:       first(s.Proxmox, other.Proxmox),
		HomeAssistant: first(s.HomeAssistant, other.HomeAssistant),
		Values:        first(s.Values, other.Values),
		Telegram:      first(s.Telegram, other.Telegram),
		Ntfy:          first(s.Ntfy, other.Ntfy),
		AlertKey:      first(s.AlertKey, other.AlertKey),
		AlertsInUA:    first(s.AlertsInUA, other.AlertsInUA),
	}
}

func first(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// For leaves out the secrets of calendars and messages that are no longer in
// the file.
func (s Secrets) For(file *config.File) Secrets {
	links := map[string]string{}
	for name := range file.Calendars {
		if s.Calendars[name] != "" {
			links[name] = s.Calendars[name]
		}
	}
	s.Calendars = links
	if file.Notify == nil || file.Notify.TelegramChat == "" {
		s.Telegram = ""
	}
	if file.Notify == nil || !file.Notify.Ntfy {
		s.Ntfy = ""
	}
	return s
}

// stored is the form of the file.
type stored struct {
	File    json.RawMessage `json:"file"`
	Secrets Secrets         `json:"secrets"`
	Saves   int             `json:"saves"` // how many times the page has saved
}

// Store reads and writes the setup.
type Store struct {
	given  string // panels.json
	edited string // the file of the page; "" without a data folder
	saves  int    // as in the file of the page
}

// Open prepares a store. folder may be empty: then nothing can be saved.
func Open(given, folder string) *Store {
	store := &Store{given: given}
	if folder != "" {
		store.edited = filepath.Join(folder, fileName)
	}
	return store
}

// Load gives the setup of the page, or panels.json when there is none.
// isEmpty: neither of the two is there yet.
func (s *Store) Load() (file *config.File, secrets Secrets, isEmpty bool, err error) {
	if s.edited != "" {
		raw, err := os.ReadFile(s.edited)
		if err == nil {
			file, secrets, err = s.parse(raw)
			if err != nil {
				err = fmt.Errorf("the file %s: %w", s.edited, err)
			}
			return file, secrets, false, err
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return nil, Secrets{}, false, err
		}
	}
	file, err = config.Load(s.given)
	if err != nil {
		err = fmt.Errorf("the file %s: %w", s.given, err)
	}
	return file, Secrets{}, errors.Is(err, fs.ErrNotExist), err
}

// parse checks the file of the page as strictly as panels.json.
func (s *Store) parse(raw []byte) (*config.File, Secrets, error) {
	var all stored
	if err := json.Unmarshal(raw, &all); err != nil {
		return nil, Secrets{}, err
	}
	s.saves = all.Saves
	file, err := config.Parse(all.File)
	return file, all.Secrets, err
}

// Save writes the setup. The old one stays whole when this fails.
func (s *Store) Save(file *config.File, secrets Secrets) error {
	text, err := json.Marshal(file)
	if err != nil {
		return err
	}
	raw, err := json.MarshalIndent(stored{text, secrets.For(file), s.saves + 1}, "", "  ")
	if err != nil {
		return err
	}
	if err := disk.Replace(s.edited, raw); err != nil {
		return err
	}
	s.saves++
	return nil
}

// Revision changes with every change of the setup. The number of saves stands
// for a new secret alone: nothing about the secrets may be seen from outside.
func (s *Store) Revision(file *config.File) string {
	text, _ := json.Marshal(file) // plain texts and numbers always work
	sum := sha256.Sum256(fmt.Appendf(text, "%d", s.saves))
	return hex.EncodeToString(sum[:8])
}
