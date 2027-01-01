package web

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/calendar"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/copies"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/fleet"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/health"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/history"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/stats"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/values"
)

const testKey = "0123456789abcdef"

// fixed is a fleet that never changes.
type fixed struct{}

func (fixed) Snapshot(time.Time) ([]fleet.Entry, []fleet.Event) {
	return []fleet.Entry{{Name: "Kitchen", State: fleet.Waiting}}, []fleet.Event{}
}

// calendarOfDays has one day of one panel.
type calendarOfDays struct{}

func (calendarOfDays) Read(name string, _ time.Time) ([]stats.Day, string) {
	if name != "Kitchen" {
		return []stats.Day{}, "2026-12-31"
	}
	return []stats.Day{{Date: "2026-12-30", Alert: stats.Total{Count: 2, Seconds: 600, Known: 86400}}}, "2026-12-31"
}

// ask sends one request; change may edit it first.
func ask(password, method, path string, change func(*http.Request)) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, nil)
	request.Host = "192.168.1.10:8080"
	if change != nil {
		change(request)
	}
	recorder := httptest.NewRecorder()
	board := values.NewBoard([]string{"ups", "limits"}, nil)
	options := Options{"1.2.3", password, testKey, map[string]bool{"limits": true}, saved{}, desk{}, desk{}, handset{}, calendarOfDays{}, workshop{}, nil, joinAll, nil}
	Handler(fixed{}, board, calendar.NewBoard(nil, time.UTC), past{}, options).ServeHTTP(recorder, request)
	return recorder
}

func TestData(t *testing.T) {
	reply := ask("", "GET", "/api/panels", nil)
	var data map[string]any
	if err := json.Unmarshal(reply.Body.Bytes(), &data); err != nil {
		t.Fatal(err)
	}
	if data["version"] != "1.2.3" || len(data["panels"].([]any)) != 1 || len(data["events"].([]any)) != 0 {
		t.Errorf("wrong data: %v", data)
	}
}

func TestPageLoadsNothingFromOutside(t *testing.T) {
	for _, path := range []string{"/", "/app.js", "/texts.js", "/style.css"} {
		reply := ask("", "GET", path, nil)
		if reply.Code != http.StatusOK {
			t.Errorf("%s: HTTP %d", path, reply.Code)
		}
		if strings.Contains(reply.Body.String(), "https://") {
			t.Errorf("%s names an address outside", path)
		}
		if !strings.Contains(reply.Header().Get("Content-Security-Policy"), "default-src 'self'") {
			t.Errorf("%s has no protection header", path)
		}
	}
}

func TestNothingCanBeChanged(t *testing.T) {
	for _, method := range []string{"POST", "PUT", "DELETE", "PATCH"} {
		if code := ask("", method, "/api/panels", nil).Code; code != http.StatusMethodNotAllowed {
			t.Errorf("%s: HTTP %d", method, code)
		}
	}
}

func TestSendValues(t *testing.T) {
	const good = `{"title":"A","items":[{"name":"B","v":1}]}`
	for name, test := range map[string]struct {
		path, key, body string
		want            int
	}{
		"good":            {"limits", testKey, good, 204},
		"no key":          {"limits", "", good, 401},
		"wrong key":       {"limits", "0123456789abcdeF", good, 401},
		"unknown source":  {"other", testKey, good, 404},
		"source of a UPS": {"ups", testKey, good, 404},
		"too long":        {"limits", testKey, strings.Repeat(" ", values.MaxBytes) + good, 413},
		"not values":      {"limits", testKey, `{"title":"A"}`, 400},
	} {
		// The key alone decides: the program does not know the page password.
		reply := ask("secret", "POST", "/api/values/"+test.path, func(r *http.Request) {
			r.Body = io.NopCloser(strings.NewReader(test.body))
			r.Header.Set("Authorization", "Bearer "+test.key)
		})
		if reply.Code != test.want {
			t.Errorf("%s: HTTP %d, want %d", name, reply.Code, test.want)
		}
	}
	if code := ask("", "GET", "/api/values/limits", nil).Code; code != 404 && code != 405 {
		t.Errorf("reading the address: HTTP %d", code)
	}
}

// past is a history with one point.
type past struct{}

func (past) Incidents(since time.Time) []health.Incident {
	return []health.Incident{{Time: since.Add(time.Hour), Panel: "Kitchen", Kind: health.Wifi, Seconds: 7, Reason: 201}}
}

func (past) Read(string, int, time.Time) ([]history.Point, int64) {
	return []history.Point{{Time: 1, Asked: 5}}, 300
}

func TestStatistics(t *testing.T) {
	for name, want := range map[string]string{
		"Kitchen": `{"days":[{"d":"2026-12-30","alert":{"n":2,"s":600,"k":86400},"power":{"n":0,"s":0,"k":0}}],"today":"2026-12-31"}`,
		"other":   `{"days":[],"today":"2026-12-31"}`,
	} {
		if got := strings.TrimSpace(ask("", "GET", "/api/statistics?panel="+name, nil).Body.String()); got != want {
			t.Errorf("%s: %s", name, got)
		}
	}
}

func TestHistory(t *testing.T) {
	for query, want := range map[string]int{"days=1&panel=a": 200, "days=30": 200, "days=31": 400, "days=0": 400, "": 400} {
		reply := ask("", "GET", "/api/history?"+query, nil)
		if reply.Code != want {
			t.Errorf("%q: HTTP %d", query, reply.Code)
		}
		if want == 200 && strings.TrimSpace(reply.Body.String()) != `{"points":[{"t":1,"n":5}],"step":300}` {
			t.Errorf("%q: %s", query, reply.Body)
		}
	}
	if code := ask("secret", "GET", "/api/history?days=1", nil).Code; code != 401 {
		t.Errorf("without the password: HTTP %d", code)
	}
}

func TestNetwork(t *testing.T) {
	for query, want := range map[string]int{"days=7": 200, "days=31": 400, "": 400} {
		reply := ask("", "GET", "/api/network?"+query, nil)
		if reply.Code != want || want == 200 && !strings.Contains(reply.Body.String(), `"kind":"wifi","seconds":7,"reason":201,"cause":"not-found"}]`) {
			t.Errorf("%q: HTTP %d %s", query, reply.Code, reply.Body)
		}
	}
	if code := ask("secret", "GET", "/api/network?days=1", nil).Code; code != 401 {
		t.Errorf("without the password: HTTP %d", code)
	}
}

// saved has one copy of the panel "a b".
type saved struct{}

func (saved) List(panel string) ([]copies.Copy, error) {
	if panel != "a b" {
		return []copies.Copy{}, nil
	}
	return []copies.Copy{{ID: "1", Time: time.Unix(0, 0).UTC()}}, nil
}

func (saved) Read(panel, id string) ([]byte, error) {
	if panel != "a b" || id != "1" {
		return nil, os.ErrNotExist
	}
	return []byte("{}\n"), nil
}

func TestCopies(t *testing.T) {
	for path, want := range map[string]string{
		"/api/settings?panel=a+b":   `200 [{"id":"1","time":"1970-01-01T00:00:00Z"}]`,
		"/api/settings?panel=c":     "200 []",
		"/api/settings/1?panel=a+b": "200 {}",
		"/api/settings/2?panel=a+b": "404 There is no such copy.",
	} {
		reply := ask("", "GET", path, nil)
		if got := fmt.Sprintf("%d %s", reply.Code, strings.TrimSpace(reply.Body.String())); got != want {
			t.Errorf("%s: %s", path, got)
		}
		if isFile := strings.HasPrefix(reply.Header().Get("Content-Disposition"), "attachment"); isFile != (want == "200 {}") {
			t.Errorf("%s: wrong Content-Disposition", path)
		}
	}
	for _, path := range []string{"/api/settings?panel=a+b", "/api/settings/1?panel=a+b"} {
		if code := ask("secret", "GET", path, nil).Code; code != 401 {
			t.Errorf("%s without the password: HTTP %d", path, code)
		}
	}
}

func TestPassword(t *testing.T) {
	for given, want := range map[string]int{"": 401, "wrong": 401, "secret": 200} {
		reply := ask("secret", "GET", "/api/panels", func(r *http.Request) { r.SetBasicAuth("any", given) })
		if reply.Code != want {
			t.Errorf("password %q: HTTP %d", given, reply.Code)
		}
	}
	// With a password any name is fine: a home server may have a real one.
	reply := ask("secret", "GET", "/", func(r *http.Request) {
		r.Host = "hub.example.com"
		r.SetBasicAuth("", "secret")
	})
	if reply.Code != http.StatusOK {
		t.Errorf("own name with a password: HTTP %d", reply.Code)
	}
}

func TestHomeAddress(t *testing.T) {
	for host, want := range map[string]bool{
		"192.168.1.10": true, "192.168.1.10:8080": true, "[fd00::1]:8080": true,
		"localhost:8080": true, "hub": true, "Hub.Local": true, "hub.fritz.box:8080": true,
		"": false, "evil.example": false, "192.168.1.10.evil.example": false,
		"local.evil.example:8080": false,
	} {
		if homeAddress(host) != want {
			t.Errorf("%q: want %v", host, want)
		}
	}
	reply := ask("", "GET", "/api/panels", func(r *http.Request) { r.Host = "evil.example" })
	if reply.Code != http.StatusForbidden {
		t.Errorf("a foreign name: HTTP %d", reply.Code)
	}
}
