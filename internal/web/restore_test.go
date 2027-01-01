package web

import (
	"context"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/panel"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/restore"
)

// workshop is a Restorer with made-up answers.
type workshop struct{}

func (workshop) Restore(_ context.Context, name, id, host string) error {
	if id != "1" {
		return restore.ErrNoCopy
	}
	return map[string]error{"Alert": restore.ErrAlert, "Busy": restore.ErrBusy, "Lost": panel.ErrNoAnswer, "Unsure": restore.ErrUnsure, "Taken": restore.ErrTaken}[name+host]
}

func TestRestore(t *testing.T) {
	for _, test := range []struct {
		id, body, site string
		code           int
	}{
		{"1", `{"panel":"Kitchen"}`, "", 204},
		{"1", `{"panel":"Lo","host":"st"}`, "", 422},
		{"1", `{"panel":"Unsure"}`, "", 504},
		{"1", `{"panel":"Taken"}`, "", 409},
		{"1", `{"panel":"Alert"}`, "", 409},
		{"1", `{"panel":"Busy"}`, "", 409},
		{"2", `{"panel":"Kitchen"}`, "", 404},
		{"1", `Kitchen`, "", 400},
		{"1", `{"panel":"Kitchen"}`, "cross-site", 403},
	} {
		code := ask("secret", "POST", "/api/settings/"+test.id+"/restore", func(r *http.Request) {
			r.SetBasicAuth("me", "secret")
			r.Header.Set("Sec-Fetch-Site", test.site)
			r.Body = io.NopCloser(strings.NewReader(test.body))
		}).Code
		if code != test.code {
			t.Errorf("%+v: HTTP %d", test, code)
		}
	}
}

// The page must not give up while the Hub still works: the owner would read
// "failed" about settings that arrive a moment later.
func TestPageWaitsLongerThanTheHub(t *testing.T) {
	text, err := files.ReadFile("static/copies.js")
	if err != nil {
		t.Fatal(err)
	}
	found := regexp.MustCompile(`RESTORE_MS = (\d+);`).FindSubmatch(text)
	if found == nil {
		t.Fatal("RESTORE_MS is not in copies.js")
	}
	page, _ := strconv.Atoi(string(found[1]))
	if wait := time.Duration(page) * time.Millisecond; wait < restoreTime+5*time.Second || restoreTime <= restore.MaxTime {
		t.Errorf("the page waits %s, the Hub answers within %s, the work takes up to %s", wait, restoreTime, restore.MaxTime)
	}
}
