package fleet

import (
	"bytes"
	"context"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/config"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/panel"
)

// street has a good panel, an old one and some that did not take the settings.
// The value is what the panel exports after the change.
type street struct {
	Client
	exports map[string]string
}

func (s street) Change(_ context.Context, target config.Panel, _ []byte) error {
	if _, isThere := s.exports[target.Name]; !isThere {
		return panel.ErrNoAnswer
	}
	return nil
}

func (s street) Settings(_ context.Context, target config.Panel) ([]byte, error) {
	return []byte(s.exports[target.Name]), nil
}

func TestConnect(t *testing.T) {
	relay := func(fields string) string { return `{"clock":{},"alertRelay":` + fields + `}` }
	home := street{exports: map[string]string{
		"good":       relay(`{"enabled":true,"host":"192.168.1.10","port":8642,"keySet":true}`),
		"old":        `{"clock":{}}`,
		"odd":        `?`,
		"empty":      relay(`{}`),
		"null":       relay(`null`),
		"off":        relay(`{"enabled":false,"host":"192.168.1.10","port":8642,"keySet":true}`),
		"other host": relay(`{"enabled":true,"host":"192.168.1.9","port":8642,"keySet":true}`),
		"other port": relay(`{"enabled":true,"host":"192.168.1.10","port":8643,"keySet":true}`),
		"no key":     relay(`{"enabled":true,"host":"192.168.1.10","port":8642,"keySet":false}`),
	}}
	want := []Connected{{"good", ""}, {"old", oldFirmware}, {"lost", "no-answer"}, {"odd", "bad-answer"}, {"empty", notTaken}, {"null", notTaken},
		{"off", notTaken}, {"other host", notTaken}, {"other port", notTaken}, {"no key", notTaken}}
	var panels []config.Panel
	for _, one := range want {
		panels = append(panels, config.Panel{Name: one.Panel})
	}
	var log bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	defer slog.SetDefault(before)
	f := New(panels, home, turns{}, &lists{}, &noHistory{}, nil)
	got := f.Connect(t.Context(), map[string]any{"alertRelay": map[string]any{"enabled": true, "host": "192.168.1.10", "port": 8642, "key": "a-secret"}})
	if !slices.Equal(got, want) {
		t.Errorf("%+v", got)
	}
	if text := log.String(); strings.Contains(text, "a-secret") || !strings.Contains(text, "no key") {
		t.Errorf("the log: %s", text)
	}
}

// TestHasTaken: the address for shared data is a plain text, not a group.
func TestHasTaken(t *testing.T) {
	for _, test := range []struct {
		has  any
		want bool
	}{{"192.168.1.10:8080", true}, {"", false}, {"192.168.1.9:8080", false}, {nil, false}, {map[string]any{}, false}} {
		if hasTaken("192.168.1.10:8080", test.has) != test.want {
			t.Errorf("%v", test.has)
		}
	}
}
