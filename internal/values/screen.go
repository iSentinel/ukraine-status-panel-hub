// Package values holds the values that the Hub shows on the panels: what a
// source has reported last, and which source a panel shows next.
package values

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxBytes is the longest text that a panel takes at once.
const MaxBytes = 512

// Limits of a panel for one screen (docs/LOCAL_API.md of USP Mini).
const (
	minTTL     = 10
	maxTTL     = 3600
	defaultTTL = 300
	maxKeep    = 3600
	minSeconds = 5
	maxSeconds = 300
	maxItems   = 4
	maxDigits  = 2
	maxNumber  = 1e9 // a number must be smaller

	// Lengths in bytes.
	maxTitle  = 32
	maxStatus = 32
	maxName   = 24
	maxText   = 16
	maxUnit   = 12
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

	// ID names the value for the rules when its name on the screen may change
	// or be there twice. A panel does not get it.
	ID string `json:"-"`
}

// Key is what a rule calls the value.
func (i Item) Key() string { return cmp.Or(i.ID, i.Name) }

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

// Parse reads a screen that a program has sent to the Hub. It refuses what a
// panel would refuse, so that a mistake never replaces good values.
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
	if err := checkPresent(raw); err != nil {
		return Screen{}, err
	}
	if screen.TTL == 0 {
		screen.TTL = defaultTTL
	}
	return screen, screen.check()
}

// checkPresent finds what a Screen cannot tell apart: a value that is left
// out from null, and a zero from a number that is left out.
func checkPresent(raw []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return err
	}
	for _, name := range []string{"schema", "ttl", "sec"} {
		if string(fields[name]) == "0" {
			return fmt.Errorf("%q must not be 0", name)
		}
	}
	var items []map[string]json.RawMessage
	if err := json.Unmarshal(fields["items"], &items); err != nil {
		return fmt.Errorf(`"items": %w`, err)
	}
	for i, item := range items {
		if _, ok := item["v"]; !ok {
			return fmt.Errorf(`item %d has no "v"; write null for a value that is not known`, i+1)
		}
	}
	return nil
}

// check compares a screen with the limits of a panel.
func (s Screen) check() error {
	if s.Schema != 0 && s.Schema != 1 {
		return errors.New(`"schema" must be 1`)
	}
	if err := checkText("title", s.Title, 1, maxTitle); err != nil {
		return err
	}
	if err := checkText("status", s.Status, 0, maxStatus); err != nil {
		return err
	}
	if s.TTL < minTTL || s.TTL > maxTTL {
		return fmt.Errorf(`"ttl" must be %d to %d seconds`, minTTL, maxTTL)
	}
	if s.Keep < 0 || s.Keep > maxKeep {
		return fmt.Errorf(`"keep" must be 0 to %d seconds`, maxKeep)
	}
	if s.Seconds != 0 && (s.Seconds < minSeconds || s.Seconds > maxSeconds) {
		return fmt.Errorf(`"sec" must be %d to %d seconds`, minSeconds, maxSeconds)
	}
	if len(s.Items) == 0 || len(s.Items) > maxItems {
		return fmt.Errorf(`"items" must have 1 to %d values`, maxItems)
	}
	for i, item := range s.Items {
		if err := item.check(); err != nil {
			return fmt.Errorf("item %d: %w", i+1, err)
		}
	}
	_, err := s.encode()
	return err
}

// check compares one value with the limits of a panel.
func (i Item) check() error {
	if err := checkText("name", i.Name, 1, maxName); err != nil {
		return err
	}
	if err := checkText("u", i.Unit, 0, maxUnit); err != nil {
		return err
	}
	if i.Digits != nil && (*i.Digits < 0 || *i.Digits > maxDigits) {
		return fmt.Errorf(`"d" must be 0 to %d`, maxDigits)
	}
	if i.Low != nil && i.High != nil && *i.Low > *i.High {
		return errors.New(`"lo" is above "hi"`)
	}
	if !slices.Contains([]string{"", "ok", "warn", "bad"}, i.State) {
		return errors.New(`"st" must be ok, warn or bad`)
	}
	switch value := i.Value.(type) {
	case nil:
		return nil
	case string:
		return checkText("v", value, 1, maxText)
	case int:
		return checkNumber(float64(value))
	case float64:
		return checkNumber(value)
	default:
		return errors.New(`"v" must be a number, a text or null`)
	}
}

// checkNumber refuses a number that does not fit on the screen.
func checkNumber(value float64) error {
	if math.IsNaN(value) || math.Abs(value) >= maxNumber {
		return errors.New(`"v" must be below one billion`)
	}
	return nil
}

// checkText looks at the length of a text in bytes and at its characters.
func checkText(field, text string, shortest, longest int) error {
	if len(text) < shortest || len(text) > longest {
		return fmt.Errorf("%q must have %d to %d bytes", field, shortest, longest)
	}
	if !utf8.ValidString(text) || strings.ContainsFunc(text, unicode.IsControl) {
		return fmt.Errorf("%q has a character that a panel cannot show", field)
	}
	return nil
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
