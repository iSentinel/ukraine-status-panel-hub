// Package setup keeps what the owner has set on the page of the Hub: the list
// of panels with everything else of panels.json, and the secrets for it.
//
// The Hub may only read panels.json, so the page writes to a file of its own
// in the data folder. When that file is there, the Hub uses it and not
// panels.json. Delete it to go back.
package setup

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/config"
)

// fileName is the file in the data folder.
const fileName = "setup.json"

// Secrets are what must never be shown again. An empty text: not known.
type Secrets struct {
	Calendars map[string]string `json:"calendars,omitempty"` // name: its link
	Proxmox   string            `json:"proxmox,omitempty"`   // user@realm!name=secret
	Values    string            `json:"values,omitempty"`    // key of the programs that send values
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
	return Secrets{links, first(s.Proxmox, other.Proxmox), first(s.Values, other.Values)}
}

func first(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// For leaves out the links of calendars that are no longer in the file.
func (s Secrets) For(file *config.File) Secrets {
	links := map[string]string{}
	for name := range file.Calendars {
		if s.Calendars[name] != "" {
			links[name] = s.Calendars[name]
		}
	}
	s.Calendars = links
	return s
}

// stored is the form of the file.
type stored struct {
	File    json.RawMessage `json:"file"`
	Secrets Secrets         `json:"secrets"`
}

// Store reads and writes the setup.
type Store struct {
	given  string // panels.json
	edited string // the file of the page; "" without a data folder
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
			file, secrets, err = parse(raw)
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
func parse(raw []byte) (*config.File, Secrets, error) {
	var all stored
	if err := json.Unmarshal(raw, &all); err != nil {
		return nil, Secrets{}, err
	}
	file, err := config.Parse(all.File)
	return file, all.Secrets, err
}

// Save writes the setup. The old one stays whole when this fails.
func (s *Store) Save(file *config.File, secrets Secrets) error {
	text, err := json.Marshal(file)
	if err != nil {
		return err
	}
	raw, err := json.MarshalIndent(stored{text, secrets.For(file)}, "", "  ")
	if err != nil {
		return err
	}
	// Only the Hub may read it: CreateTemp gives the rights 600.
	next, err := os.CreateTemp(filepath.Dir(s.edited), ".setup-*")
	if err != nil {
		return err
	}
	_, err = next.Write(raw)
	err = errors.Join(err, next.Sync(), next.Close())
	if err == nil {
		err = os.Rename(next.Name(), s.edited)
	}
	if err != nil {
		os.Remove(next.Name())
	}
	return err
}
