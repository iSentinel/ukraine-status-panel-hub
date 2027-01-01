package restore

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/config"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/panel"
)

// house is a panel and the folder with its copies. It notes what was done.
type house struct {
	alert   string
	later   string // the alert after the settings are saved
	saveErr error
	slow    time.Duration // until every answer
	lost    bool          // the answer to the settings does not arrive
	done    []string
	body    map[string]any
}

// wait passes the time until an answer, as the real client does.
func (h *house) wait(ctx context.Context) error {
	select {
	case <-time.After(h.slow):
		return nil
	case <-ctx.Done():
		return panel.ErrNoAnswer
	}
}

func (h *house) Read(ctx context.Context, target config.Panel) (panel.Status, error) {
	h.done = append(h.done, "read "+target.Host)
	if err := h.wait(ctx); err != nil {
		return panel.Status{}, err
	}
	if target.Host == "192.168.1.99" {
		return panel.Status{}, panel.ErrNoAnswer
	}
	return panel.Status{Alert: h.alert}, nil
}

func (h *house) Settings(ctx context.Context, _ config.Panel) ([]byte, error) {
	return nil, h.wait(ctx)
}

func (h *house) Import(ctx context.Context, target config.Panel, body []byte) error {
	h.done = append(h.done, "import "+target.Host)
	if err := h.wait(ctx); err != nil || h.lost {
		return panel.ErrNoAnswer
	}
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
		"a listed address":    {house{}, "Kitchen", "good", "192.168.1.51", ErrTaken, nil},
		"the same, longer":    {house{}, "Kitchen", "good", "192.168.1.51.:80", ErrTaken, nil},
		"its own address":     {house{}, "Kitchen", "good", "192.168.1.50", ErrTaken, nil},
		"no confirmation":     {house{alert: "clear", lost: true}, "Kitchen", "good", "192.168.1.60", ErrUnsure, []string{"read 192.168.1.60", "import 192.168.1.60"}},
		"no copy":             {house{}, "Kitchen", "other", "", ErrNoCopy, nil},
		"a panel not listed":  {house{}, "Garage", "good", "", ErrNoPanel, nil},
		"not only an address": {house{}, "Kitchen", "good", "evil.com/path?", config.ErrPanel, nil},
	} {
		h := test.house
		r := New([]config.Panel{{Name: "Kitchen", Host: "192.168.1.50"}, {Name: "Hall", Host: "192.168.1.51"}}, &h, folder{&h})
		if err := r.Restore(t.Context(), test.panel, test.id, test.host); !errors.Is(err, test.err) {
			t.Errorf("%s: %v", name, err)
		}
		if !slices.Equal(h.done, test.done) {
			t.Errorf("%s: %q", name, h.done)
		}
	}
}

// restoreSlowly restores a panel that needs some time for every answer.
func restoreSlowly(ctx context.Context, slow time.Duration) (*house, error, time.Duration) {
	h := &house{alert: "clear", slow: slow}
	began := time.Now()
	err := New([]config.Panel{{Name: "Kitchen", Host: "192.168.1.50"}}, h, folder{h}).Restore(ctx, "Kitchen", "good", "")
	return h, err, time.Since(began)
}

func TestSlowPanel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, err, took := restoreSlowly(t.Context(), 7800*time.Millisecond) // every answer comes just in time
		if err != nil || h.body == nil || took > MaxTime {
			t.Errorf("after %s: %v, %q", took, err, h.done)
		}
		h, err, took = restoreSlowly(t.Context(), 9*time.Second)
		if err == nil || h.body != nil || slices.Contains(h.done, "import 192.168.1.50") || took > MaxTime {
			t.Errorf("too slow, after %s: %v, %q", took, err, h.done)
		}
	})
}

// The owner closes the page while the panel takes the settings.
func TestClosedPageDoesNotStopTheImport(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, closePage := context.WithTimeout(t.Context(), 22*time.Second)
		defer closePage()
		if h, err, _ := restoreSlowly(ctx, 7*time.Second); err != nil || h.body == nil {
			t.Errorf("%v, %q", err, h.done)
		}
	})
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
