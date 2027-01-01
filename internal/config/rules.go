package config

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxRules     = 16
	maxNoteBytes = 96 // the longest message of a panel
)

// Rule sends a message when a value of a source begins to fit a condition.
// Exactly one of Below, Above and Is is set.
type Rule struct {
	Source string   `json:"source"`
	Item   string   `json:"item"` // the name of the value on the screen; homeassistant: the entity
	Below  *float64 `json:"below,omitempty"`
	Above  *float64 `json:"above,omitempty"`
	Is     string   `json:"is,omitempty"`     // for a value in words
	Text   string   `json:"text,omitempty"`   // empty: the name and the value
	Panels []string `json:"panels,omitempty"` // where the message is shown
	Phone  bool     `json:"phone,omitempty"`  // needs "notify"
}

// checkRules checks all rules.
func checkRules(file *File) error {
	if len(file.Rules) > maxRules {
		return fmt.Errorf("more than %d rules", maxRules)
	}
	for i, rule := range file.Rules {
		if err := rule.check(file); err != nil {
			return fmt.Errorf("rule %d: %w", i+1, err)
		}
	}
	return nil
}

func (r Rule) check(file *File) error {
	source, isThere := file.Sources[r.Source]
	if !isThere {
		return fmt.Errorf("there is no source %q", r.Source)
	}
	conditions := 0
	for _, isSet := range []bool{r.Below != nil, r.Above != nil, r.Is != ""} {
		if isSet {
			conditions++
		}
	}
	switch {
	case strings.TrimSpace(r.Item) == "":
		return errors.New(`"item" must be the name of a value`)
	case source.Type == TypeHomeAssistant && !source.hasEntity(r.Item):
		return fmt.Errorf(`"item" must be an entity of the source %q, such as sensor.temperature`, r.Source)
	case conditions != 1:
		return errors.New(`set one of "below", "above" and "is"`)
	case len(r.Text) > maxNoteBytes:
		return fmt.Errorf(`"text" is longer than %d bytes`, maxNoteBytes)
	case !utf8.ValidString(r.Text) || strings.ContainsFunc(r.Text, unicode.IsControl):
		return errors.New(`"text" has a character that a panel cannot show`)
	case len(r.Panels) == 0 && !r.Phone:
		return errors.New(`set "panels" or "phone"`)
	case r.Phone && !file.Notify.isUsed():
		return errors.New("first set up the messages to the phone")
	}
	for _, name := range r.Panels {
		if !file.hasPanel(name) {
			return fmt.Errorf("there is no panel %q", name)
		}
	}
	return nil
}

// Fits says whether a value fits the condition. A value of another kind, or
// one that is not known, does not tell.
func (r Rule) Fits(value any) (fits, isKnown bool) {
	if r.Is != "" {
		text, isText := value.(string)
		return strings.EqualFold(text, r.Is), isText
	}
	number, isNumber := value.(float64)
	if !isNumber || math.IsNaN(number) {
		return false, false
	}
	return r.Below != nil && number < *r.Below || r.Above != nil && number > *r.Above, true
}
