package source

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"unicode/utf8"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/config"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/values"
)

const (
	maxStateAnswer = 256 * 1024 // bytes; an entity can have long attributes

	// Lengths in bytes that a panel takes.
	maxItemName = 24
	maxItemText = 16
	maxItemUnit = 12
)

// homeAssistant reads the states of some entities of Home Assistant.
type homeAssistant struct {
	config.Source
	token  string // a long-lived access token
	client *http.Client
}

// entityState is the answer about one entity.
type entityState struct {
	State      string `json:"state"`
	Attributes struct {
		Name string `json:"friendly_name"`
		Unit string `json:"unit_of_measurement"`
	} `json:"attributes"`
}

func newHomeAssistant(source config.Source, token string) (Reader, error) {
	if token == "" {
		return nil, errors.New("set USP_HUB_HA_TOKEN for a source of the type homeassistant")
	}
	// The token must not be sent on to another address.
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return homeAssistant{source, token, client}, nil
}

// Read asks for the entities one after another. One that is missing becomes an
// empty value, so that the others stay on the screen.
func (h homeAssistant) Read(ctx context.Context) (values.Screen, error) {
	screen := values.Screen{Title: h.Title, TTL: freshFor, Keep: keepFor, Layout: "cards"}
	var last error
	missing := 0
	for _, entity := range h.Entities {
		state, err := h.ask(ctx, entity.ID)
		if err != nil {
			last = fmt.Errorf("%s: %w", entity.ID, err)
			missing++
			state = entityState{} // a part of it may have been read
		}
		screen.Items = append(screen.Items, state.item(entity))
	}
	if missing == len(h.Entities) {
		return values.Screen{}, last
	}
	return screen, nil
}

// ask gets the state of one entity.
func (h homeAssistant) ask(ctx context.Context, id string) (entityState, error) {
	var state entityState
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, h.URL+"/api/states/"+id, nil)
	if err != nil {
		return state, err
	}
	request.Header.Set("Authorization", "Bearer "+h.token)
	reply, err := h.client.Do(request)
	if err != nil {
		return state, err
	}
	defer reply.Body.Close()
	if reply.StatusCode != http.StatusOK {
		return state, fmt.Errorf("Home Assistant answered HTTP %d", reply.StatusCode)
	}
	err = json.NewDecoder(io.LimitReader(reply.Body, maxStateAnswer)).Decode(&state)
	return state, err
}

// item makes the value for a panel. A state that is not known stays empty.
func (s entityState) item(entity config.Entity) values.Item {
	name := entity.Name
	if name == "" {
		name = s.Attributes.Name
	}
	if name == "" {
		name = entity.ID
	}
	item := values.Item{ID: entity.ID, Name: cut(name, maxItemName), Unit: cut(s.Attributes.Unit, maxItemUnit)}
	switch number, err := strconv.ParseFloat(s.State, 64); {
	case s.State == "" || s.State == "unknown" || s.State == "unavailable":
	case err != nil:
		item.Value = cut(s.State, maxItemText)
	case !math.IsNaN(number) && math.Abs(number) < 1e9: // a panel takes no larger number
		item.Value = math.Round(number*100) / 100
	}
	return item
}

// cut shortens a text to a number of bytes without breaking a letter.
func cut(text string, longest int) string {
	if len(text) <= longest {
		return text
	}
	for longest > 0 && !utf8.RuneStart(text[longest]) {
		longest--
	}
	return text[:longest]
}
