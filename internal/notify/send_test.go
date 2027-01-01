package notify

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

const token = "123456:ABC-DEF_1234"

// serve runs a server with one answer and keeps the last request.
func serve(t *testing.T, code int, answer string) (address string, path, body *string) {
	t.Helper()
	path, body = new(string), new(string)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		text, _ := io.ReadAll(r.Body)
		*path, *body = r.Method+" "+r.URL.Path, string(text)
		w.Header().Set("Location", "/elsewhere")
		w.WriteHeader(code)
		_, _ = io.WriteString(w, answer)
	}))
	t.Cleanup(server.Close)
	return server.URL, path, body
}

func TestTelegram(t *testing.T) {
	server, path, body := serve(t, 200, `{"ok":true}`)
	if err := (telegram{server, token, "-100"}).send(t.Context(), "Привіт \"ok\""); err != nil {
		t.Fatal(err)
	}
	if *path != "POST /bot"+token+"/sendMessage" || *body != `{"chat_id":"-100","text":"Привіт \"ok\""}` {
		t.Errorf("wrong request: %s %s", *path, *body)
	}
}

func TestNtfy(t *testing.T) {
	server, path, body := serve(t, 200, `{}`)
	if err := (ntfy{server + "/home"}).send(t.Context(), "Світло"); err != nil {
		t.Fatal(err)
	}
	if *path != "POST /home" || *body != "Світло" {
		t.Errorf("wrong request: %s %s", *path, *body)
	}
}

func TestAnswersThatAreNotGood(t *testing.T) {
	for code, isFinal := range map[int]bool{302: true, 400: true, 401: true, 429: false, 502: false} {
		server, _, _ := serve(t, code, `{"ok":false,"description":"Bad Request: chat not found"}`)
		err := telegram{server, token, "1"}.send(t.Context(), "x")
		if err == nil || errors.Is(err, errRefused) != isFinal {
			t.Errorf("HTTP %d: %v", code, err)
		}
		if isFinal && !strings.Contains(err.Error(), "chat not found") {
			t.Errorf("no explanation: %v", err)
		}
	}
}

// The log and the page show the errors, so a secret must not be in them.
func TestErrorsHideTheAddress(t *testing.T) {
	for _, to := range []sender{telegram{"http://127.0.0.1:1", token, "1"}, ntfy{"http://127.0.0.1:1/secret-topic"}} {
		err := to.send(t.Context(), "x")
		if err == nil || strings.Contains(err.Error(), "ABC") || strings.Contains(err.Error(), "secret") {
			t.Errorf("%s: %v", to.name(), err)
		}
	}
}

// A server can repeat the secret in its own words. They must reach neither the
// log nor the page, which both show the error.
func TestWordsOfTheServerAreNotShown(t *testing.T) {
	var log bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	defer slog.SetDefault(before)
	server, _, _ := serve(t, 400, `{"description":"bad `+token+`","error":"no secret-topic"}`)
	for _, to := range []sender{telegram{server, token, "1"}, ntfy{server + "/secret-topic"}} {
		n := &Notifier{server: server, token: token}
		n.add(to)
		n.boxes[0].send(t.Context(), "x")
		_, ofChats := n.Chats(t.Context(), "")
		shown := fmt.Sprint(log.String(), n.Test(t.Context()), ofChats)
		if !strings.Contains(shown, "HTTP 400 Bad Request") || strings.Contains(shown, "ABC") || strings.Contains(shown, "secret") {
			t.Errorf("%s: %s", to.name(), shown)
		}
	}
}

func TestChats(t *testing.T) {
	server, path, _ := serve(t, 200, `{"ok":true,"result":[
		{"update_id":1,"message":{"chat":{"id":77,"first_name":"Olena"}}},
		{"update_id":2,"channel_post":{"chat":{"id":-100,"title":"Home"}}},
		{"update_id":3,"message":{"chat":{"id":77,"first_name":"Olena"}}},
		{"update_id":4,"poll":{}}]}`)
	found, err := chats(t.Context(), server, token)
	if err != nil || !slices.Equal(found, []Chat{{"-100", "Home"}, {"77", "Olena"}}) {
		t.Errorf("got %v, %v", found, err)
	}
	if *path != "POST /bot"+token+"/getUpdates" {
		t.Errorf("wrong request: %s", *path)
	}
}

func TestAddress(t *testing.T) {
	for address, isGood := range map[string]bool{
		"https://ntfy.sh/topic":        true,
		"http://192.168.1.5:8093/home": true,
		"http://ntfy.sh/topic":         false,
		"https://ntfy.sh/":             false,
		"ntfy.sh/topic":                false,
		"":                             false,
	} {
		if err := checkAddress(address); (err == nil) != isGood {
			t.Errorf("%q: %v", address, err)
		}
	}
}
