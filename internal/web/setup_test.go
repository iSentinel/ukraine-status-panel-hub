package web

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/config"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/find"
)

// desk is an editor and a finder with made-up answers.
type desk struct{}

func (desk) Setup() Setup {
	return Setup{File: &config.File{Panels: []config.Panel{{Name: "Kitchen", Host: "192.168.1.50"}}}, Revision: "1"}
}

func (desk) Save(change SetupChange) error {
	switch change.Revision {
	case "1":
		return nil
	case "0":
		return ErrOldSetup
	case "late":
		return ErrRestarting
	case "disk":
		return fmt.Errorf("%w: full", ErrNotSaved)
	}
	return io.ErrUnexpectedEOF
}

func (desk) Search(_ context.Context, known []string, panels []config.Panel) ([]find.Found, error) {
	if known[0] == "192.168.1.10:8080" && len(panels) == 1 {
		return []find.Found{{Host: "192.168.1.51"}}, nil
	}
	return nil, find.ErrBusy
}

// put sends a new setup.
func put(body string, headers map[string]string) int {
	return ask("secret", "PUT", "/api/setup", func(r *http.Request) {
		r.SetBasicAuth("me", "secret")
		r.Body = io.NopCloser(strings.NewReader(body))
		for name, value := range headers {
			r.Header.Set(name, value)
		}
	}).Code
}

func TestSaveSetup(t *testing.T) {
	for body, want := range map[string]int{
		`{"revision":"1"}`:    204,
		`{"revision":"0"}`:    409,
		`{"revision":"disk"}`: 500,
		`{"revision":"late"}`: 503,
		`{"revision":"x"}`:    422,
		`nonsense`:            400,
		`{"revision":"` + strings.Repeat("1", maxSetup) + `"}`: 400,
	} {
		if got := put(body, nil); got != want {
			t.Errorf("%.30s: HTTP %d, want %d", body, got, want)
		}
	}
}

func TestForeignPageCannotChangeTheSetup(t *testing.T) {
	for name, want := range map[string]int{"http://evil.example": 403, "http://192.168.1.10:8080": 204} {
		if got := put(`{"revision":"1"}`, map[string]string{"Origin": name}); got != want {
			t.Errorf("%s: HTTP %d, want %d", name, got, want)
		}
	}
	if got := ask("secret", "PUT", "/api/setup", nil).Code; got != 401 {
		t.Errorf("without the password: HTTP %d", got)
	}
}

func TestFind(t *testing.T) {
	reply := ask("", "POST", "/api/find", nil)
	if reply.Code != 200 || !strings.Contains(reply.Body.String(), "192.168.1.51") {
		t.Errorf("HTTP %d %s", reply.Code, reply.Body)
	}
	if reply = ask("", "GET", "/api/setup", nil); !strings.Contains(reply.Body.String(), `"revision":"1"`) {
		t.Errorf("no setup: %s", reply.Body)
	}
}
