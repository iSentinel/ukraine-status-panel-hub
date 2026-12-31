// Package together finds out which settings a panel needs to work like the
// main panel of its group. It only compares; package fleet sends.
package together

import (
	"encoding/json"
	"maps"
	"reflect"
	"slices"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/copies"
)

// own are the settings that stay different: a report about the mains must
// come from one panel only, and its key is a secret that no panel gives away.
// The other two are about the care for one device.
var own = []string{"miniSvitlobot", "miniBetaUpdates", "miniHistory"}

// Settings are the common settings by their names. They are the part "clock"
// of the export: screens with their order and times, alerts, weather places,
// language, look, night mode. The network, the name, the brightness, the
// colours of the glass, passwords and servers are in other parts.
type Settings map[string]any

// Read takes the common settings from the answer of a panel.
func Read(export []byte) (Settings, error) {
	all, err := copies.Check(export)
	if err != nil {
		return nil, err
	}
	common := Settings(all["clock"].(map[string]any)) // checked by copies.Check
	for _, name := range own {
		delete(common, name)
	}
	return common, nil
}

// Same says whether two panels have the same common settings.
func (s Settings) Same(other Settings) bool { return reflect.DeepEqual(s, other) }

// Missing gives those settings that a panel does not have yet. The names in
// refused are left out: the firmware of the panel does not know them.
func (s Settings) Missing(have Settings, refused []string) Settings {
	missing := Settings{}
	for name, value := range s {
		if !reflect.DeepEqual(have[name], value) && !slices.Contains(refused, name) {
			missing[name] = value
		}
	}
	return missing
}

// Names lists the names of the settings, sorted.
func (s Settings) Names() []string { return slices.Sorted(maps.Keys(s)) }

// Body is the request that changes these settings and no others.
func (s Settings) Body() ([]byte, error) {
	return json.Marshal(map[string]Settings{"clock": s})
}
