package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const example = "../../panels.example.json"

func TestLockedPanelsNeedLockedHub(t *testing.T) {
	err := run(context.Background(), options{panels: example, panelPassword: "secret"})
	if err == nil || !strings.Contains(err.Error(), "USP_HUB_PASSWORD") {
		t.Errorf("got %v", err)
	}
}

func TestSourcesNeedTheirKeys(t *testing.T) {
	const list = `{"panels":[{"name":"a","host":"b"}],"sources":{"x":%s}}`
	for want, source := range map[string]string{
		"PROXMOX_TOKEN":      `{"type":"proxmox","url":"https://127.0.0.1:1"}`,
		"USP_HUB_VALUES_KEY": `{"type":"values"}`,
	} {
		path := filepath.Join(t.TempDir(), "panels.json")
		if err := os.WriteFile(path, fmt.Appendf(nil, list, source), 0o600); err != nil {
			t.Fatal(err)
		}
		err := run(context.Background(), options{panels: path, valuesKey: "too short"})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want %s", err, want)
		}
	}
}

func TestCalendarNeedsItsLink(t *testing.T) {
	path := filepath.Join(t.TempDir(), "panels.json")
	list := `{"panels":[{"name":"a","host":"b"}],"calendars":{"home":{"panels":["a"]}}}`
	if err := os.WriteFile(path, []byte(list), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("USP_HUB_CALENDAR_HOME", "http://a/secret")
	err := run(context.Background(), options{panels: path})
	if err == nil || !strings.Contains(err.Error(), "USP_HUB_CALENDAR_HOME") || strings.Contains(err.Error(), "secret") {
		t.Errorf("got %v", err)
	}
}

func TestCopiesNeedAFolderAndAPassword(t *testing.T) {
	folder := t.TempDir()
	path := filepath.Join(folder, "panels.json")
	list := `{"panels":[{"name":"a","host":"b"}],"settingsCopies":true}`
	if err := os.WriteFile(path, []byte(list), 0o600); err != nil {
		t.Fatal(err)
	}
	for want, o := range map[string]options{
		"-data":            {panels: path, hubPassword: "secret"},
		"USP_HUB_PASSWORD": {panels: path, data: folder}, // also when the panels have no password
	} {
		if err := run(context.Background(), o); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want %s", err, want)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if err := run(ctx, options{panels: path, listen: "127.0.0.1:0", data: folder, hubPassword: "secret"}); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(filepath.Join(folder, "settings")); err != nil {
		t.Error(err)
	}
}

func TestMissingList(t *testing.T) {
	err := run(context.Background(), options{panels: "no-such-file.json"})
	if err == nil || !strings.Contains(err.Error(), "no-such-file.json") {
		t.Errorf("got %v", err)
	}
}

func TestStopsWhenTold(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if err := run(ctx, options{panels: example, listen: "127.0.0.1:0"}); err != nil {
		t.Errorf("got %v", err)
	}
}

// A request can still change the setup while the Hub stops. The next start must
// wait for it.
func TestServeEndsAfterTheLastAnswer(t *testing.T) {
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := free.Addr().String()
	free.Close()
	ctx, cancel := context.WithCancel(t.Context())
	var isAnswered atomic.Bool
	server := newServer(address, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		cancel()
		time.Sleep(200 * time.Millisecond)
		isAnswered.Store(true)
	}))
	go func() {
		for ctx.Err() == nil { // until the server listens
			if reply, err := http.Get("http://" + address); err == nil {
				reply.Body.Close()
			}
		}
	}()
	if err := serve(ctx, server); err != nil || !isAnswered.Load() {
		t.Errorf("answered: %v, error: %v", isAnswered.Load(), err)
	}
}
