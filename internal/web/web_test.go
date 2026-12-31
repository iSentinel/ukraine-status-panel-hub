package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/fleet"
)

// fixed is a fleet that never changes.
type fixed struct{}

func (fixed) Snapshot() ([]fleet.Entry, []fleet.Event) {
	return []fleet.Entry{{Name: "Kitchen", State: fleet.Waiting}}, []fleet.Event{}
}

// ask sends one request; change may edit it first.
func ask(password, method, path string, change func(*http.Request)) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, nil)
	request.Host = "192.168.1.10:8080"
	if change != nil {
		change(request)
	}
	recorder := httptest.NewRecorder()
	Handler(fixed{}, "1.2.3", password).ServeHTTP(recorder, request)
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
