package panel

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/config"
)

const goodReply = `{"fw":"USP Mini","version":"0.6.2","variant":"esp8266","ssid":"Home",
	"uptime":3600,"rssi":-58,"heap":31000,"lowHeap":6584,"miniAlert":"clear",
	"miniUpdate":"","miniFails":{"fuel":4},"miniPauses":{"fuel":60},"miniRestart":"update"}`

// read starts a made-up panel and reads it once.
func read(t *testing.T, password string, handler http.HandlerFunc) (Status, error) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	host := strings.TrimPrefix(server.URL, "http://")
	return NewClient(password).Read(context.Background(), config.Panel{Name: "a", Host: host, User: "admin"})
}

// answer makes a panel that always sends the same reply.
func answer(code int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(code)
		fmt.Fprint(w, body)
	}
}

func TestGoodReply(t *testing.T) {
	status, err := read(t, "", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/status" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		fmt.Fprint(w, goodReply)
	})
	if err != nil {
		t.Fatal(err)
	}
	if status.Version != "0.6.2" || *status.Signal != -58 || *status.LowHeap != 6584 ||
		status.Fails["fuel"] != 4 || *status.Update != "" {
		t.Errorf("wrong values: %+v", status)
	}
}

func TestOldFirmwareWithoutNewValues(t *testing.T) {
	status, err := read(t, "", answer(200, `{"miniAlert":"unknown"}`))
	if err != nil {
		t.Fatal(err)
	}
	if status.Heap != nil || status.Signal != nil || status.Update != nil {
		t.Errorf("a missing value must stay unknown: %+v", status)
	}
}

func TestWrongReplies(t *testing.T) {
	for name, test := range map[string]struct {
		handler http.HandlerFunc
		want    error
	}{
		"not JSON":       {answer(200, "<html>"), ErrBadAnswer},
		"other device":   {answer(200, `{"uptime":5}`), ErrBadAnswer},
		"wrong type":     {answer(200, `{"miniAlert":"clear","uptime":"5"}`), ErrBadAnswer},
		"negative time":  {answer(200, `{"miniAlert":"clear","uptime":-5}`), ErrBadAnswer},
		"too large":      {answer(200, strings.Repeat(" ", maxReplyBytes)+goodReply), ErrBadAnswer},
		"refused":        {answer(403, ""), ErrRefused},
		"redirect":       {http.RedirectHandler("/other", 302).ServeHTTP, ErrRefused},
		"needs password": {answer(401, ""), ErrLogin},
		"busy":           {answer(503, ""), ErrBusy},
	} {
		if _, err := read(t, "", test.handler); !errors.Is(err, test.want) {
			t.Errorf("%s: got %v, want %v", name, err, test.want)
		}
	}
}

func TestNoAnswer(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	host := strings.TrimPrefix(server.URL, "http://")
	server.Close() // now nothing listens there
	_, err := NewClient("").Read(context.Background(), config.Panel{Host: host})
	if !errors.Is(err, ErrNoAnswer) {
		t.Errorf("got %v", err)
	}
}

func TestSlowPanelIsGivenUp(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "{")
		w.(http.Flusher).Flush()
		<-release
	}))
	defer server.Close()
	defer close(release)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	host := strings.TrimPrefix(server.URL, "http://")
	if _, err := NewClient("").Read(ctx, config.Panel{Host: host}); !errors.Is(err, ErrNoAnswer) {
		t.Errorf("got %v", err)
	}
}

func TestSettings(t *testing.T) {
	for want, handler := range map[error]http.HandlerFunc{
		nil: func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet || r.URL.String() != "/api/export" {
				t.Errorf("unexpected request %s %s", r.Method, r.URL)
			}
			fmt.Fprint(w, "{}")
		},
		ErrLogin:     answer(401, ""),
		ErrRefused:   answer(404, ""),
		ErrBadAnswer: answer(200, strings.Repeat(" ", maxReplyBytes+1)),
	} {
		server := httptest.NewServer(handler)
		text, err := NewClient("").Settings(t.Context(), config.Panel{Host: strings.TrimPrefix(server.URL, "http://")})
		server.Close()
		if !errors.Is(err, want) || want == nil && string(text) != "{}" {
			t.Errorf("got %s, %v, want %v", text, err, want)
		}
	}
}

func TestShow(t *testing.T) {
	for code, want := range map[int]error{200: nil, 409: ErrOff, 503: ErrBusy, 400: ErrRefused, 302: ErrRefused} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			if r.Method != "POST" || r.URL.Path != "/api/widgets" || string(body) != "{}" ||
				r.Header.Get("Content-Type") != "application/json" {
				t.Errorf("wrong request: %s %s %q", r.Method, r.URL.Path, body)
			}
			w.WriteHeader(code)
		}))
		host := strings.TrimPrefix(server.URL, "http://")
		err := NewClient("").Show(context.Background(), config.Panel{Host: host}, []byte("{}"))
		server.Close()
		if !errors.Is(err, want) {
			t.Errorf("HTTP %d: %v", code, err)
		}
	}
}

func TestShowWithPassword(t *testing.T) {
	var got string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.Header.Get("Authorization") == "" {
			w.Header().Set("WWW-Authenticate", `Digest realm="USP", qop="auth", nonce="1"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		got = string(body)
	}))
	defer server.Close()
	target := config.Panel{Host: strings.TrimPrefix(server.URL, "http://"), User: "admin"}
	if err := NewClient("secret").Show(context.Background(), target, []byte("{}")); err != nil || got != "{}" {
		t.Errorf("the second request must carry the values too: %q, %v", got, err)
	}
}

// lockedPanel accepts only the right answer to its login question.
func lockedPanel(password string) http.HandlerFunc {
	const nonce = "00001234abcd"
	return func(w http.ResponseWriter, r *http.Request) {
		fields := map[string]string{}
		for _, m := range digestField.FindAllStringSubmatch(r.Header.Get("Authorization"), -1) {
			fields[m[1]] = m[2] + m[3]
		}
		want := md5Hex(strings.Join([]string{md5Hex("admin:USP:" + password), nonce,
			fields["nc"], fields["cnonce"], "auth", md5Hex("GET:/api/status")}, ":"))
		if fields["response"] != want {
			w.Header().Set("WWW-Authenticate",
				`Digest realm="USP", qop="auth", nonce="`+nonce+`"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		fmt.Fprint(w, goodReply)
	}
}

func TestPassword(t *testing.T) {
	if _, err := read(t, "secret", lockedPanel("secret")); err != nil {
		t.Errorf("the right password: %v", err)
	}
	if _, err := read(t, "other", lockedPanel("secret")); !errors.Is(err, ErrLogin) {
		t.Errorf("a wrong password: %v", err)
	}
	// A login that would send the password itself is refused.
	basic := func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("the password was sent")
		}
		w.Header().Set("WWW-Authenticate", `Basic realm="x"`)
		w.WriteHeader(http.StatusUnauthorized)
	}
	if _, err := read(t, "secret", basic); !errors.Is(err, ErrLogin) {
		t.Errorf("the simple login: %v", err)
	}
}

func TestChangeImportAndTurn(t *testing.T) {
	var got string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = fmt.Sprintf("%s %s %s %s", r.Method, r.URL, r.Header.Get("Content-Type"), body)
	}))
	defer server.Close()
	client, target := NewClient(""), config.Panel{Host: strings.TrimPrefix(server.URL, "http://")}
	if err := client.Change(t.Context(), target, []byte("{}")); err != nil || got != "POST /api/config application/json {}" {
		t.Errorf("settings: %v, %s", err, got)
	}
	if err := client.Import(t.Context(), target, []byte("{}")); err != nil || got != "POST /api/import application/json {}" {
		t.Errorf("a copy: %v, %s", err, got)
	}
	if err := client.Notify(t.Context(), target, "Мало & 5 %"); err != nil ||
		got != "POST /api/notify application/x-www-form-urlencoded sec=20&text=%D0%9C%D0%B0%D0%BB%D0%BE+%26+5+%25" {
		t.Errorf("a message: %v, %s", err, got)
	}
	if err := client.Turn(t.Context(), target, "weather2"); err != nil ||
		got != "POST /api/screen application/x-www-form-urlencoded page=weather2" {
		t.Errorf("screen: %v, %s", err, got)
	}
}
