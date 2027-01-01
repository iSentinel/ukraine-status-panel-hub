package fleet

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/panel"
)

// The reasons when a panel took the request but not the settings.
const (
	oldFirmware = "old-firmware" // it does not know one of them
	notTaken    = "not-taken"    // it has another value
)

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
// settings are read again and compared.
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
	var wanted, known map[string]any
	if json.Unmarshal(body, &wanted) != nil || json.Unmarshal(now, &known) != nil {
		return reasonOf(panel.ErrBadAnswer)
	}
	for name, value := range wanted {
		has, isKnown := known[name]
		if !isKnown {
			return oldFirmware
		}
		if !hasTaken(value, has) {
			slog.Warn("a panel has another value than the Hub sent", "panel", target.Name, "setting", name)
			return notTaken
		}
	}
	return ""
}

// hasTaken compares a setting that was sent with the one that the panel has
// now. A panel never tells a key, only whether there is one.
func hasTaken(wanted, has any) bool {
	fields, isGroup := wanted.(map[string]any)
	if !isGroup {
		return wanted == has
	}
	known, _ := has.(map[string]any)
	for name, value := range fields {
		if name == "key" {
			name, value = "keySet", true
		}
		if known[name] != value {
			return false
		}
	}
	return true
}
