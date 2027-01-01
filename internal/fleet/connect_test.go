package fleet

import (
	"context"
	"slices"
	"testing"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/config"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/panel"
)

// street has a new panel, an old one and one that does not answer.
type street struct{ Client }

func (street) Change(_ context.Context, target config.Panel, body []byte) error {
	if target.Name == "lost" || string(body) != `{"alertRelay":{"port":8642}}` {
		return panel.ErrNoAnswer
	}
	return nil
}

func (street) Settings(_ context.Context, target config.Panel) ([]byte, error) {
	return map[string][]byte{"new": []byte(`{"alertRelay":{},"clock":{}}`), "old": []byte(`{"clock":{}}`), "odd": []byte(`?`)}[target.Name], nil
}

func TestConnect(t *testing.T) {
	f := New([]config.Panel{{Name: "new"}, {Name: "old"}, {Name: "lost"}, {Name: "odd"}}, street{}, turns{}, &lists{}, &noHistory{}, nil)
	got := f.Connect(t.Context(), map[string]any{"alertRelay": map[string]any{"port": 8642}})
	want := []Connected{{"new", ""}, {"old", oldFirmware}, {"lost", "no-answer"}, {"odd", "bad-answer"}}
	if !slices.Equal(got, want) {
		t.Errorf("%+v", got)
	}
}
