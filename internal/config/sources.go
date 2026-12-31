package config

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"
)

// The types of sources.
const (
	TypeNUT     = "nut"     // a UPS, read from the program upsd of NUT
	TypeProxmox = "proxmox" // a Proxmox VE server
	TypeValues  = "values"  // a program that sends its values to the Hub
)

const (
	maxSources    = 8
	maxTitleBytes = 32 // the panel takes no longer title
)

var (
	sourceName = regexp.MustCompile(`^[a-z0-9-]{1,20}$`)
	upsName    = regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,64}$`)
	languages  = map[string]bool{"uk": true, "ru": true, "en": true}
)

// Source is one source of values. Which fields it needs depends on its type.
type Source struct {
	Type    string `json:"type"`
	Title   string `json:"title"`   // the title on the screen
	Address string `json:"address"` // nut: address and port of upsd
	UPS     string `json:"ups"`     // nut: the name of the UPS there
	URL     string `json:"url"`     // proxmox: https://ADDRESS:8006
	CA      string `json:"ca"`      // proxmox: the file pve-root-ca.pem
}

// checkSources checks the sources and which panel shows which of them.
func checkSources(file *File) error {
	if file.Language == "" {
		file.Language = "uk"
	}
	if !languages[file.Language] {
		return errors.New(`"language" must be uk, ru or en`)
	}
	if len(file.Sources) > maxSources {
		return fmt.Errorf("more than %d sources", maxSources)
	}
	for name, source := range file.Sources {
		if !sourceName.MatchString(name) {
			return fmt.Errorf("source %q: use only small letters, digits and -", name)
		}
		if err := source.check(); err != nil {
			return fmt.Errorf("source %q: %w", name, err)
		}
		file.Sources[name] = source
	}
	return checkShow(file)
}

// check looks at the fields of one source and fills in the usual ones.
func (s *Source) check() error {
	switch s.Type {
	case TypeNUT:
		return s.checkNUT()
	case TypeProxmox:
		if s.Title == "" {
			s.Title = "Proxmox"
		}
		s.URL = strings.TrimRight(s.URL, "/")
		address, err := url.Parse(s.URL)
		if err != nil || address.Scheme != "https" || address.Host == "" || address.Path != "" {
			return errors.New(`"url" must look like https://192.168.1.5:8006`)
		}
	case TypeValues: // the title comes with the values
	default:
		return errors.New(`"type" must be nut, proxmox or values`)
	}
	return s.checkTitle()
}

// checkNUT looks at the fields of a UPS.
func (s *Source) checkNUT() error {
	if s.Title == "" {
		s.Title = "UPS"
	}
	if _, _, err := net.SplitHostPort(s.Address); err != nil {
		return errors.New(`"address" must look like 192.168.1.5:3493`)
	}
	if !upsName.MatchString(s.UPS) {
		return errors.New(`"ups" must be the name of the UPS in NUT`)
	}
	return s.checkTitle()
}

func (s *Source) checkTitle() error {
	if len(s.Title) > maxTitleBytes {
		return fmt.Errorf(`"title" is longer than %d bytes`, maxTitleBytes)
	}
	return nil
}

// checkShow makes sure that "show" names only panels and sources of the file.
func checkShow(file *File) error {
	known := map[string]bool{}
	for _, panel := range file.Panels {
		known[panel.Name] = true
	}
	for panel, sources := range file.Show {
		if !known[panel] {
			return fmt.Errorf(`"show": there is no panel %q`, panel)
		}
		for _, name := range sources {
			if _, ok := file.Sources[name]; !ok {
				return fmt.Errorf(`"show": there is no source %q`, name)
			}
		}
	}
	return nil
}
