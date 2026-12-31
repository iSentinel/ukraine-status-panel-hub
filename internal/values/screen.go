// Package values holds the values that the Hub shows on the panels: what a
// source has reported last, and which source a panel shows next.
package values

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// MaxBytes is the longest text that a panel takes at once.
const MaxBytes = 512

// Limits of a panel for one screen (docs/LOCAL_API.md of USP Mini).
const (
	minTTL     = 10
	maxTTL     = 3600
	defaultTTL = 300
	maxTitle   = 32 // bytes
	maxItems   = 4
)

// Item is one value on the screen.
type Item struct {
	Name   string   `json:"name"`
	Value  any      `json:"v"` // a number, a text, or nil for "not known"
	Unit   string   `json:"u,omitempty"`
	Digits *int     `json:"d,omitempty"`  // digits after the point
	Low    *float64 `json:"lo,omitempty"` // below it the value is yellow
	High   *float64 `json:"hi,omitempty"` // above it the value is yellow
	State  string   `json:"st,omitempty"` // ok, warn or bad
}

// Screen is the text of the "Home server" screen of a panel.
type Screen struct {
	Schema  int    `json:"schema,omitempty"`
	Title   string `json:"title"`
	TTL     int    `json:"ttl,omitempty"`  // seconds the values stay fresh
	Keep    int    `json:"keep,omitempty"` // seconds they then stay as old ones
	Seconds int    `json:"sec,omitempty"`  // how long the screen is shown in a turn
	Layout  string `json:"layout,omitempty"`
	Status  string `json:"status,omitempty"`
	Items   []Item `json:"items"`

	// Urgent: show only this screen until it ends (a UPS on battery).
	Urgent bool `json:"-"`
}

// Parse reads a screen that a program has sent to the Hub. It checks what
// the Hub itself needs; the panel checks every value once more.
func Parse(raw []byte) (Screen, error) {
	var screen Screen
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&screen); err != nil {
		return Screen{}, err
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return Screen{}, errors.New("there is extra text after the values")
	}
	if screen.TTL == 0 {
		screen.TTL = defaultTTL
	}
	return screen, screen.check()
}

// check compares a screen with the limits of a panel.
func (s Screen) check() error {
	if s.Title == "" || len(s.Title) > maxTitle {
		return fmt.Errorf(`"title" must have 1 to %d bytes`, maxTitle)
	}
	if s.TTL < minTTL || s.TTL > maxTTL {
		return fmt.Errorf(`"ttl" must be %d to %d seconds`, minTTL, maxTTL)
	}
	if len(s.Items) == 0 || len(s.Items) > maxItems {
		return fmt.Errorf(`"items" must have 1 to %d values`, maxItems)
	}
	for _, item := range s.Items {
		switch item.Value.(type) {
		case nil, string, float64, int:
		default:
			return fmt.Errorf("the value of %q is not a number, a text or null", item.Name)
		}
	}
	_, err := s.encode()
	return err
}

// encode makes the text for the panel.
func (s Screen) encode() ([]byte, error) {
	var text bytes.Buffer
	encoder := json.NewEncoder(&text)
	encoder.SetEscapeHTML(false) // "<" must stay one byte
	if err := encoder.Encode(s); err != nil {
		return nil, err
	}
	body := bytes.TrimSpace(text.Bytes())
	if len(body) > MaxBytes {
		return nil, fmt.Errorf("the text has %d bytes, a panel takes %d", len(body), MaxBytes)
	}
	return body, nil
}
