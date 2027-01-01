package web

import (
	"context"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"testing"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/fleet"
)

// joinAll connects a made-up panel.
func joinAll(_ context.Context, hub netip.AddrPort) []fleet.Connected {
	return []fleet.Connected{{Panel: "Kitchen " + hub.String()}}
}

func TestConnect(t *testing.T) {
	for _, test := range []struct {
		body, site string
		code       int
	}{
		{`{"host":"192.168.1.5","port":8080}`, "", 200},
		{`{"host":"127.0.0.1","port":8080}`, "", 422},
		{`{"host":"0.0.0.0","port":8080}`, "", 422},
		{`{"host":"fe80::1","port":8080}`, "", 422},
		{`{"host":"hub.local","port":8080}`, "", 422},
		{`{"host":"192.168.1.5"}`, "", 422},
		{`{}`, "", 422},
		{`nonsense`, "", 422},
		{`{"host":"192.168.1.5","port":8080}`, "cross-site", 403},
	} {
		reply := ask("secret", "POST", "/api/connect", func(r *http.Request) {
			r.SetBasicAuth("me", "secret")
			r.Header.Set("Sec-Fetch-Site", test.site)
			r.Body = io.NopCloser(strings.NewReader(test.body))
		})
		if reply.Code != test.code || test.code == 200 && !strings.Contains(reply.Body.String(), "Kitchen 192.168.1.5:8080") {
			t.Errorf("%+v: HTTP %d %s", test, reply.Code, reply.Body)
		}
	}
	if code := ask("secret", "POST", "/api/connect", nil).Code; code != 401 {
		t.Errorf("without the password: HTTP %d", code)
	}
}
