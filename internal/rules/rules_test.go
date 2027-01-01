package rules

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/config"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/values"
)

// charge is a UPS with this charge.
func charge(value any, isFresh bool) []values.Source {
	return []values.Source{{Name: "other"}, {Name: "ups", Fresh: isFresh,
		Screen: &values.Screen{Title: "UPS", Items: []values.Item{{Name: "Load", Value: 5.0}, {Name: "Charge", Value: value, Unit: "%"}}}}}
}

func TestRule(t *testing.T) {
	limit := 30.0
	var got []string
	e := New([]config.Rule{
		{Source: "ups", Item: "Charge", Below: &limit, Panels: []string{"Kitchen", "Hall"}},
		{Source: "ups", Item: "Charge", Below: &limit, Phone: true, Text: "Save your work"},
		{Source: "ups", Item: "Gone", Below: &limit, Phone: true},
	}, func(names []string, text string) { got = append(got, fmt.Sprint(names, text)) },
		func(text string) { got = append(got, text) })
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	both := []string{"[Kitchen Hall]UPS: Charge 29 %", "Save your work"}
	for _, step := range []struct {
		name    string
		after   time.Duration
		sources []values.Source
		want    []string
	}{
		{"enough", 0, charge(80.0, true), nil},
		{"old values", time.Minute, charge(10.0, false), nil},
		{"low", time.Minute, charge(29.0, true), both},
		{"still low", time.Hour, charge(28.0, true), nil},
		{"not known", time.Minute, charge(nil, true), nil},
		{"low after not known", time.Minute, charge(28.0, true), nil},
		{"enough again", time.Minute, charge(31.0, true), nil},
		{"low again", time.Minute, charge(29.0, true), both},
		{"up", time.Minute, charge(31.0, true), nil},
		{"down too soon", time.Minute, charge(29.0, true), nil},
		{"still down after the pause", quiet, charge(29.0, true), both},
		{"told already", quiet, charge(29.0, true), nil},
	} {
		now, got = now.Add(step.after), nil
		e.check(step.sources, now)
		if !slices.Equal(got, step.want) {
			t.Errorf("%s: %q", step.name, got)
		}
	}
}

// TestSameNames: a long name is cut, so two values can look the same. A rule
// never takes the wrong one.
func TestSameNames(t *testing.T) {
	limit := 5.0
	const name = "Температура: "
	bedroom := values.Item{ID: "sensor.bedroom", Name: name, Value: 25.0}
	kitchen := values.Item{ID: "sensor.kitchen", Name: name, Value: 2.0}
	failed := values.Item{ID: "sensor.kitchen", Name: "sensor.kitchen"}
	for what, test := range map[string]struct {
		item  string
		items []values.Item
		want  int
	}{
		"the second one":              {"sensor.kitchen", []values.Item{bedroom, kitchen}, 1},
		"the first one":               {"sensor.kitchen", []values.Item{kitchen, bedroom}, 1},
		"the other one is warm":       {"sensor.bedroom", []values.Item{kitchen, bedroom}, 0},
		"it failed, the other is low": {"sensor.kitchen", []values.Item{{ID: "sensor.bedroom", Name: name, Value: 2.0}, failed}, 0},
		"twice without an id":         {name, []values.Item{{Name: name, Value: 25.0}, {Name: name, Value: 2.0}}, 0},
		"twice, the low one first":    {name, []values.Item{{Name: name, Value: 2.0}, {Name: name, Value: 25.0}}, 0},
		"once without an id":          {name, []values.Item{{Name: name, Value: 2.0}}, 1},
	} {
		count := 0
		e := New([]config.Rule{{Source: "home", Item: test.item, Below: &limit, Phone: true}}, nil, func(string) { count++ })
		e.check([]values.Source{{Name: "home", Fresh: true, Screen: &values.Screen{Title: "Home", Items: test.items}}}, time.Now())
		if count != test.want {
			t.Errorf("%s: %d messages", what, count)
		}
	}
}

func TestRunLooksAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		limit, count := 30.0, 0
		e := New([]config.Rule{{Source: "ups", Item: "Charge", Below: &limit, Phone: true}}, nil, func(string) { count++ })
		ctx, stop := context.WithTimeout(t.Context(), 55*time.Second)
		defer stop()
		looks := 0
		e.Run(ctx, func(time.Time) []values.Source { looks++; return charge(10.0, true) })
		if looks != 6 || count != 1 {
			t.Errorf("%d looks, %d messages", looks, count)
		}
	})
}
