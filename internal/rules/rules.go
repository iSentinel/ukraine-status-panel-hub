// Package rules watches the values of the sources and sends a message when one
// of them begins to fit a rule, such as "the charge of the UPS is below 30 %".
package rules

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/config"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/values"
)

const (
	look  = 10 * time.Second // between two looks at the values
	quiet = 10 * time.Minute // a value that goes up and down tells no more often
)

// Engine holds the rules and what it knows about each.
type Engine struct {
	rules  []config.Rule
	states []state
	panels func(names []string, text string) // shows a message on panels
	phone  func(text string)                 // sends a message to the phone
}

// state is what a rule has told.
type state struct {
	isTold bool // that the value fits; false again when it does not
	told   time.Time
}

// New makes an engine; panels and phone take the messages and must not wait.
func New(rules []config.Rule, panels func([]string, string), phone func(string)) *Engine {
	return &Engine{rules: rules, states: make([]state, len(rules)), panels: panels, phone: phone}
}

// Run looks at the sources until ctx ends.
func (e *Engine) Run(ctx context.Context, sources func(time.Time) []values.Source) {
	if len(e.rules) == 0 {
		return
	}
	ticker := time.NewTicker(look)
	defer ticker.Stop()
	for ctx.Err() == nil {
		e.check(sources(time.Now()), time.Now())
		select {
		case <-ctx.Done():
		case <-ticker.C:
		}
	}
}

// check compares all rules with the values of now.
func (e *Engine) check(sources []values.Source, now time.Time) {
	for i, rule := range e.rules {
		title, item, isThere := find(sources, rule)
		if !isThere {
			continue // old values, or none: nothing is known, so nothing changes
		}
		fits, isKnown := rule.Fits(item.Value)
		if !isKnown {
			continue
		}
		last := &e.states[i]
		if !fits {
			last.isTold = false
			continue
		}
		if last.isTold || now.Sub(last.told) < quiet {
			continue // told already, or it waits until the pause is over
		}
		last.isTold, last.told = true, now
		text := rule.Text
		if text == "" {
			text = title + ": " + words(item)
		}
		if len(rule.Panels) > 0 {
			e.panels(rule.Panels, text)
		}
		if rule.Phone {
			e.phone(text)
		}
	}
}

// find gives the value that a rule is about, when it is fresh.
func find(sources []values.Source, rule config.Rule) (title string, item values.Item, isThere bool) {
	for _, source := range sources {
		if source.Name != rule.Source || source.Screen == nil || !source.Fresh {
			continue
		}
		at := slices.IndexFunc(source.Screen.Items, func(one values.Item) bool { return one.Name == rule.Item })
		if at >= 0 {
			return source.Screen.Title, source.Screen.Items[at], true
		}
	}
	return "", values.Item{}, false
}

// words writes a value with its name and unit.
func words(item values.Item) string {
	text := fmt.Sprintf("%s %v", item.Name, item.Value)
	if item.Unit != "" {
		text += " " + item.Unit
	}
	return text
}
