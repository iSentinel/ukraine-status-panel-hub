package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// startHub runs a Hub without panels.json and gives its address.
func startHub(t *testing.T, folder string) string {
	t.Helper()
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := free.Addr().String()
	free.Close()
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan error)
	go func() {
		done <- run(ctx, options{panels: filepath.Join(folder, "none.json"), listen: address, data: folder, hubPassword: "secret"})
	}()
	t.Cleanup(func() {
		stop()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	return "http://" + address
}

// ask sends a request until the Hub answers; it may be starting again.
func ask(t *testing.T, method, url, body string) (int, string) {
	t.Helper()
	for range 50 {
		request, err := http.NewRequestWithContext(t.Context(), method, url, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		request.SetBasicAuth("me", "secret")
		if reply, err := http.DefaultClient.Do(request); err == nil {
			defer reply.Body.Close()
			text, _ := io.ReadAll(reply.Body)
			return reply.StatusCode, string(text)
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the Hub does not answer")
	return 0, ""
}

// revision takes the revision out of the setup.
func revision(text string) string {
	_, rest, _ := strings.Cut(text, `"revision":"`)
	before, _, _ := strings.Cut(rest, `"`)
	return before
}

func TestSetupOnThePage(t *testing.T) {
	folder := t.TempDir()
	hub := startHub(t, folder)
	_, first := ask(t, "GET", hub+"/api/setup", "")
	change := func(calendar, link string) string {
		return `{"file":{"panels":[{"name":"Kitchen","host":"127.0.0.1:1"}],"calendars":{"` + calendar +
			`":{"panels":["Kitchen"]}}},"secrets":{"calendars":{"home":"` + link + `"}},"revision":"` + revision(first) + `"}`
	}
	if code, text := ask(t, "PUT", hub+"/api/setup", change("home", "")); code != 422 || !strings.Contains(text, "home") {
		t.Errorf("a calendar without a link: HTTP %d %s", code, text)
	}
	if code, text := ask(t, "PUT", hub+"/api/setup", change("home", "https://127.0.0.1:1/hidden")); code != 204 {
		t.Fatalf("HTTP %d %s", code, text)
	}
	// The same Hub works with the new list now.
	text := ""
	for range 100 {
		if _, text = ask(t, "GET", hub+"/api/panels", ""); strings.Contains(text, "Kitchen") {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !strings.Contains(text, "Kitchen") {
		t.Errorf("the old list is still in use: %s", text)
	}
	_, second := ask(t, "GET", hub+"/api/setup", "")
	if strings.Contains(second, "hidden") || !strings.Contains(second, `"calendars":{"home":true}`) {
		t.Errorf("wrong secrets: %s", second)
	}
	if code, _ := ask(t, "PUT", hub+"/api/setup", change("home", "")); code != 409 {
		t.Errorf("an old window: HTTP %d", code)
	}
	raw, err := os.ReadFile(filepath.Join(folder, "setup.json"))
	if err != nil || !strings.Contains(string(raw), "hidden") {
		t.Errorf("the link was not kept: %v", err)
	}
}

// Two windows change only a secret. The second one must not replace the first.
func TestOldWindowCannotReplaceASecret(t *testing.T) {
	folder := t.TempDir()
	hub := startHub(t, folder)
	save := func(seen, key string) int {
		code, _ := ask(t, "PUT", hub+"/api/setup", `{"file":{"panels":[{"name":"Kitchen","host":"127.0.0.1:1"}],"sources":{"ai":{"type":"values"}}},`+
			`"secrets":{"values":"`+key+`"},"revision":"`+seen+`"}`)
		return code
	}
	_, empty := ask(t, "GET", hub+"/api/setup", "")
	if code := save(revision(empty), "the-key-at-the-start"); code != 204 {
		t.Fatalf("HTTP %d", code)
	}
	_, both := ask(t, "GET", hub+"/api/setup", "")
	if code := save(revision(both), "the-key-of-the-first-window"); code != 204 {
		t.Errorf("the first window: HTTP %d", code)
	}
	if code := save(revision(both), "the-key-of-the-second-window"); code != 409 {
		t.Errorf("the second window: HTTP %d", code)
	}
	raw, err := os.ReadFile(filepath.Join(folder, "setup.json"))
	if err != nil || !strings.Contains(string(raw), "the-key-of-the-first-window") {
		t.Errorf("the wrong key was kept: %v", err)
	}
	if _, after := ask(t, "GET", hub+"/api/setup", ""); strings.Contains(after, "the-key") {
		t.Errorf("a secret left the Hub: %s", after)
	}
}

func TestEmptyListNeedsAPageThatCanFillIt(t *testing.T) {
	o := options{panels: "no-such-file.json", data: t.TempDir()}
	if err := run(t.Context(), o); err == nil || !strings.Contains(err.Error(), "no-such-file.json") {
		t.Errorf("got %v", err)
	}
}
