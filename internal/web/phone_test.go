package web

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/notify"
)

// handset is a Phone with made-up answers.
type handset struct{}

func (handset) Test(context.Context) error { return errors.New("Telegram: chat not found") }

func (handset) Chats(_ context.Context, token string) ([]notify.Chat, error) {
	if token == "bad" {
		return nil, errors.New("wrong token")
	}
	return []notify.Chat{{ID: "77", Name: "Olena"}}, nil
}

func TestPhone(t *testing.T) {
	for _, test := range []struct {
		path, body, site string
		code             int
		answer           string
	}{
		{"test", "", "", 422, "chat not found"},
		{"test", "", "cross-site", 403, ""},
		{"chats", `{"token":""}`, "", 200, `[{"id":"77","name":"Olena"}]`},
		{"chats", `{"token":""}`, "cross-site", 403, ""},
		{"chats", `{"token":"bad"}`, "", 422, "wrong token"},
		{"chats", `{"token":"` + strings.Repeat("1", maxToken) + `"}`, "", 400, ""},
	} {
		reply := ask("secret", "POST", "/api/phone/"+test.path, func(r *http.Request) {
			r.SetBasicAuth("me", "secret")
			r.Header.Set("Sec-Fetch-Site", test.site)
			r.Body = io.NopCloser(strings.NewReader(test.body))
		})
		if reply.Code != test.code || !strings.Contains(reply.Body.String(), test.answer) {
			t.Errorf("%s %.40s %s: HTTP %d %s", test.path, test.body, test.site, reply.Code, reply.Body)
		}
	}
	if code := ask("secret", "POST", "/api/phone/test", nil).Code; code != 401 {
		t.Errorf("without the password: HTTP %d", code)
	}
}
