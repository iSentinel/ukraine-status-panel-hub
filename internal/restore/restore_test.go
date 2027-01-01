package restore

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/config"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/panel"
)

// house is a panel and the folder with its copies. It notes what was done.
type house struct {
	alert   string
	later   string // the alert after the settings are saved
	saveErr error
	done    []string
	body    map[string]any
}

func (h *house) Read(_ context.Context, target config.Panel) (panel.Status, error) {
	h.done = append(h.done, "read "+target.Host)
	if target.Host == "192.168.1.99" {
		return panel.Status{}, panel.ErrNoAnswer
	}
	return panel.Status{Alert: h.alert}, nil
}

func (h *house) Settings(context.Context, config.Panel) ([]byte, error) { return nil, nil }

func (h *house) Import(_ context.Context, target config.Panel, body []byte) error {
	h.done = append(h.done, "import "+target.Host)
	return json.Unmarshal(body, &h.body)
}

// folder is the copies of the house.
type folder struct{ *house }

func (folder) Read(name, id string) ([]byte, error) {
	if id != "good" {
		return nil, os.ErrNotExist
	}
	return os.ReadFile("../copies/testdata/export.json")
}

func (f folder) Save(string, []byte, time.Time) error {
	f.done = append(f.done, "save")
	if f.later != "" {
		f.alert = f.later
	}
	return f.saveErr
}

func TestRestore(t *testing.T) {
	disk := errors.New("the disk is full")
	for name, test := range map[string]struct {
		house           house
		panel, id, host string
		err             error
		done            []string
	}{
		"the same panel":      {house{alert: "clear"}, "Kitchen", "good", "", nil, []string{"read 192.168.1.50", "save", "read 192.168.1.50", "import 192.168.1.50"}},
		"an alert meanwhile":  {house{alert: "clear", later: "active"}, "Kitchen", "good", "", ErrAlert, []string{"read 192.168.1.50", "save", "read 192.168.1.50"}},
		"a new panel":         {house{alert: "unknown"}, "Kitchen", "good", "192.168.1.60", nil, []string{"read 192.168.1.60", "import 192.168.1.60"}},
		"an alert":            {house{alert: "active"}, "Kitchen", "good", "", ErrAlert, []string{"read 192.168.1.50"}},
		"an alert, no data":   {house{alert: "stale-active"}, "Kitchen", "good", "", ErrAlert, []string{"read 192.168.1.50"}},
		"no way back":         {house{alert: "clear", saveErr: disk}, "Kitchen", "good", "", disk, []string{"read 192.168.1.50", "save"}},
		"nobody there":        {house{}, "Kitchen", "good", "192.168.1.99", panel.ErrNoAnswer, []string{"read 192.168.1.99"}},
		"no copy":             {house{}, "Kitchen", "other", "", ErrNoCopy, nil},
		"a panel not listed":  {house{}, "Garage", "good", "", ErrNoPanel, nil},
		"not only an address": {house{}, "Kitchen", "good", "evil.com/path?", config.ErrPanel, nil},
	} {
		h := test.house
		r := New([]config.Panel{{Name: "Kitchen", Host: "192.168.1.50"}}, &h, folder{&h})
		if err := r.Restore(t.Context(), test.panel, test.id, test.host); !errors.Is(err, test.err) {
			t.Errorf("%s: %v", name, err)
		}
		if !slices.Equal(h.done, test.done) {
			t.Errorf("%s: %q", name, h.done)
		}
	}
}

// The panel must stay in reach, and a new one keeps the settings of its glass.
func TestChoose(t *testing.T) {
	for _, isNew := range []bool{false, true} {
		h := &house{alert: "clear"}
		host := ""
		if isNew {
			host = "192.168.1.60"
		}
		r := New([]config.Panel{{Name: "Kitchen", Host: "192.168.1.50"}}, h, folder{h})
		if err := r.Restore(t.Context(), "Kitchen", "good", host); err != nil {
			t.Fatal(err)
		}
		for _, name := range network {
			if _, isThere := h.body[name]; isThere {
				t.Errorf("new %v: %q was sent", isNew, name)
			}
		}
		_, hasDisplay := h.body["display"]
		_, hasClock := h.body["clock"]
		if hasDisplay == isNew || !hasClock || h.body["brightness"] != 50.0 {
			t.Errorf("new %v: wrong settings %v", isNew, h.body)
		}
	}
}
