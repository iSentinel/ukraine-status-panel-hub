package source

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/config"
)

// home runs a made-up Home Assistant.
func home(t *testing.T) string {
	t.Helper()
	states := map[string]string{
		"sensor.room":   `{"state":"21.456","attributes":{"friendly_name":"Температура у вітальні","unit_of_measurement":"°C"}}`,
		"switch.boiler": `{"state":"on","attributes":{}}`,
		"sensor.lost":   `{"state":"unavailable","attributes":{"friendly_name":"Lost"}}`,
		"sensor.broken": `{"state":"2","attributes":{"friendly_name":"Broken","unit_of_measurement":false}}`,
		"sensor.odd":    `{"state":"NaN","attributes":{"friendly_name":"Odd"}}`,
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		state, isThere := states[r.URL.Path[len("/api/states/"):]]
		switch {
		case r.Header.Get("Authorization") != "Bearer secret":
			w.WriteHeader(http.StatusUnauthorized)
		case !isThere:
			w.WriteHeader(http.StatusNotFound)
		default:
			fmt.Fprint(w, state)
		}
	}))
	t.Cleanup(server.Close)
	return server.URL
}

func TestHomeAssistant(t *testing.T) {
	source := config.Source{Type: config.TypeHomeAssistant, Title: "Home", URL: home(t), Entities: []config.Entity{
		{ID: "sensor.room"}, {ID: "switch.boiler", Name: "Boiler"}, {ID: "sensor.lost"}, {ID: "sensor.broken"}}}
	reader, err := New(source, "en", Tokens{HomeAssistant: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	screen, err := reader.Read(t.Context())
	if err != nil || len(screen.Items) != 4 {
		t.Fatalf("%+v, %v", screen, err)
	}
	for i, want := range []string{"Температура  21.46 °C", "Boiler on ", "Lost <nil> ", "sensor.broken <nil> "} {
		item := screen.Items[i]
		if got := fmt.Sprintf("%s %v %s", item.Name, item.Value, item.Unit); got != want {
			t.Errorf("value %d: %q instead of %q", i, got, want)
		}
		if item.Key() != source.Entities[i].ID {
			t.Errorf("value %d: a rule calls it %q", i, item.Key())
		}
	}
}

func TestHomeAssistantFails(t *testing.T) {
	source := config.Source{Type: config.TypeHomeAssistant, URL: home(t), Entities: []config.Entity{{ID: "sensor.room"}}}
	if _, err := New(source, "en", Tokens{}); err == nil {
		t.Error("it works without a token")
	}
	reader, err := New(source, "en", Tokens{HomeAssistant: "wrong"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reader.Read(t.Context()); err == nil {
		t.Error("a wrong token is no failure")
	}
}

func TestOddNumberIsNotKnown(t *testing.T) {
	for _, state := range []string{"NaN", "inf", "1e12", "unknown", ""} {
		if value := (entityState{State: state}).item(config.Entity{ID: "a.b"}).Value; value != nil {
			t.Errorf("%q became %v", state, value)
		}
	}
}
