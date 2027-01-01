package fleet

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/panel"
)

// oldFirmware is the reason when a panel does not know a setting.
const oldFirmware = "old-firmware"

// Connected says whether a panel took the settings that lead it to the Hub.
type Connected struct {
	Panel  string `json:"panel"`
	Reason string `json:"reason"` // why not, or ""
}

// Connect sends settings to all panels at the same time.
func (f *Fleet) Connect(ctx context.Context, settings map[string]any) []Connected {
	all := make([]Connected, len(f.panels))
	var loops sync.WaitGroup
	for index, target := range f.panels {
		loops.Go(func() { all[index] = Connected{target.Name, f.connect(ctx, index, settings)} })
	}
	loops.Wait()
	return all
}

// connect sends the settings to one panel and gives the reason of a failure. A
// panel keeps quiet about a setting that its firmware does not know, so its
// settings are read again.
func (f *Fleet) connect(ctx context.Context, index int, settings map[string]any) string {
	target := f.panels[index]
	body, err := json.Marshal(settings)
	if err == nil {
		err = f.client.Change(ctx, target, body)
	}
	var now []byte
	if err == nil {
		now, err = f.client.Settings(ctx, target)
	}
	if err != nil {
		slog.Warn("a panel was not connected to the Hub", "panel", target.Name, "error", err)
		return reasonOf(err)
	}
	var known map[string]json.RawMessage
	if err := json.Unmarshal(now, &known); err != nil {
		return reasonOf(panel.ErrBadAnswer)
	}
	for name := range settings {
		if known[name] == nil {
			return oldFirmware
		}
	}
	return ""
}
