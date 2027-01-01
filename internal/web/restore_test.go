package web

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/panel"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/restore"
)

// workshop is a Restorer with made-up answers.
type workshop struct{}

func (workshop) Restore(_ context.Context, name, id, host string) error {
	if id != "1" {
		return restore.ErrNoCopy
	}
	return map[string]error{"Alert": restore.ErrAlert, "Busy": restore.ErrBusy, "Lost": panel.ErrNoAnswer}[name+host]
}

func TestRestore(t *testing.T) {
	for _, test := range []struct {
		id, body, site string
		code           int
	}{
		{"1", `{"panel":"Kitchen"}`, "", 204},
		{"1", `{"panel":"Lo","host":"st"}`, "", 422},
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
