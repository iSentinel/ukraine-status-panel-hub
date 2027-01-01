package find

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/config"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/panel"
)

// home has panels at two addresses; the rest does not answer.
type home struct {
	mu    sync.Mutex
	asked []string
}

func (h *home) Read(ctx context.Context, target config.Panel) (panel.Status, error) {
	h.mu.Lock()
	h.asked = append(h.asked, target.Host)
	h.mu.Unlock()
	if target.Host == "192.168.1.50" || target.Host == "192.168.1.51" {
		return panel.Status{Hostname: "usp", Variant: "esp8266", Version: "0.6.2"}, nil
	}
	<-ctx.Done()
	return panel.Status{}, panel.ErrNoAnswer
}

func TestSearch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		reader, begin := &home{}, time.Now()
		finder := New(reader)
		listed := []config.Panel{{Host: "192.168.1.50:80"}, {Host: "usp-mini.local"}, {Host: "8.8.8.8"}}
		var busy error
		go func() {
			time.Sleep(time.Second)
			_, busy = finder.Search(t.Context(), nil, nil)
		}()
		found, err := finder.Search(t.Context(), []string{"192.168.1.9:8080"}, listed)
		if err != nil || len(found) != 1 || found[0] != (Found{"192.168.1.51", "usp", "esp8266", "0.6.2"}) {
			t.Errorf("found %+v, %v", found, err)
		}
		if slices.Contains(reader.asked, "192.168.1.50") || len(reader.asked) != 253 {
			t.Errorf("asked %d addresses", len(reader.asked))
		}
		if took := time.Since(begin); took > 8*time.Second {
			t.Errorf("the search took %v", took)
		}
		if !errors.Is(busy, ErrBusy) {
			t.Errorf("two searches at a time: %v", busy)
		}
	})
}

func TestOnlyHomeNetworks(t *testing.T) {
	got := networks([]string{"hub.local", "8.8.8.8", "127.0.0.1", "[fd00::1]:80", "10.0.0.5", "10.0.0.77:80", "192.168.1.2", "172.16.0.1"})
	if len(got) != maxNetworks || got[0].String() != "10.0.0.0/24" || got[1].String() != "192.168.1.0/24" {
		t.Errorf("networks %v", got)
	}
}
