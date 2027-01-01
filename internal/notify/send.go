package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	telegramServer = "https://api.telegram.org"
	sendTimeout    = 8 * time.Second
	maxAnswer      = 256 * 1024 // bytes of an answer that are read
)

// errRefused means that the same request would fail again.
var errRefused = errors.New("refused")

// sender delivers one text.
type sender interface {
	name() string
	send(ctx context.Context, text string) error
}

// client sends the requests of all senders. It follows no redirect: the
// address and the token are meant for one server only.
var client = &http.Client{
	Timeout:       sendTimeout,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// telegram sends as a bot into one chat.
type telegram struct{ server, token, chat string }

func (telegram) name() string { return "Telegram" }

func (t telegram) send(ctx context.Context, text string) error {
	body, err := json.Marshal(map[string]string{"chat_id": t.chat, "text": text})
	if err != nil {
		return err
	}
	_, err = post(ctx, t.server+"/bot"+t.token+"/sendMessage", "application/json", body)
	return err
}

// ntfy sends to a topic of ntfy.sh or of an own server.
type ntfy struct{ address string }

func (ntfy) name() string { return "ntfy" }

func (n ntfy) send(ctx context.Context, text string) error {
	_, err := post(ctx, n.address, "text/plain; charset=utf-8", []byte(text))
	return err
}

// post sends a request. Its errors never name the address: that holds the
// token of the bot or the name of the topic.
func post(ctx context.Context, address, kind string, body []byte) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(body))
	if err != nil {
		return nil, errors.New("the address or the token is wrong")
	}
	request.Header.Set("Content-Type", kind)
	reply, err := client.Do(request)
	if err != nil {
		if full, ok := errors.AsType[*url.Error](err); ok {
			err = full.Err // without the address
		}
		return nil, err
	}
	defer reply.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(reply.Body, maxAnswer))
	switch {
	case err != nil:
		return nil, err
	case reply.StatusCode == http.StatusOK:
		return answer, nil
	case reply.StatusCode == http.StatusTooManyRequests || reply.StatusCode >= 500:
		return nil, fmt.Errorf("HTTP %d", reply.StatusCode)
	default:
		return nil, fmt.Errorf("%w: HTTP %d %s", errRefused, reply.StatusCode, reasonIn(reply.StatusCode, answer))
	}
}

// reasons are the explanations of Telegram that the log and the page may show.
// Any other text of a server could repeat the token or the topic.
var reasons = []string{
	"Unauthorized",
	"Bad Request: chat not found",
	"Forbidden: bot was blocked by the user",
	"Forbidden: bot was kicked from the group chat",
	"Forbidden: bot is not a member of the channel chat",
	"Forbidden: bots can't send messages to bots",
}

// reasonIn gives the explanation in an answer when it is a known one, and
// otherwise the name of the HTTP code.
func reasonIn(code int, answer []byte) string {
	var words struct{ Description string }
	_ = json.Unmarshal(answer, &words) // no words: the code has to do
	if slices.Contains(reasons, words.Description) {
		return words.Description
	}
	return http.StatusText(code)
}

// tokenPattern is the form of all tokens of Telegram bots.
var tokenPattern = regexp.MustCompile(`^[0-9]{1,20}:[A-Za-z0-9_-]{10,100}$`)

// checkToken refuses what cannot be a token.
func checkToken(token string) error {
	if !tokenPattern.MatchString(token) {
		return errors.New("the token of the Telegram bot must look like 123456:ABC-DEF")
	}
	return nil
}

// checkAddress allows https, and http only for a server at home: the name of
// the topic is as good as a password.
func checkAddress(text string) error {
	address, err := url.Parse(text)
	if err != nil || address.Host == "" || len(strings.Trim(address.Path, "/")) == 0 {
		return errors.New("the ntfy address must look like https://ntfy.sh/your-topic")
	}
	host, err := netip.ParseAddr(address.Hostname())
	isHome := err == nil && (host.IsPrivate() || host.IsLoopback())
	if address.Scheme != "https" && !(address.Scheme == "http" && isHome) {
		return errors.New("the ntfy address must begin with https://")
	}
	return nil
}

// Chat is a chat that has written to the bot.
type Chat struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// chats lists who has written to a bot lately, the one who wrote last at the end.
func chats(ctx context.Context, server, token string) ([]Chat, error) {
	answer, err := post(ctx, server+"/bot"+token+"/getUpdates", "application/json", []byte("{}"))
	if err != nil {
		return nil, err
	}
	type message struct {
		Chat struct {
			ID        int64
			Title     string
			FirstName string `json:"first_name"`
		}
	}
	var updates struct {
		Result []struct {
			Message     *message
			ChannelPost *message `json:"channel_post"`
		}
	}
	if err := json.Unmarshal(answer, &updates); err != nil {
		return nil, errors.New("the answer is not from Telegram")
	}
	found := []Chat{}
	for _, update := range updates.Result {
		for _, one := range []*message{update.Message, update.ChannelPost} {
			if one == nil {
				continue
			}
			id := strconv.FormatInt(one.Chat.ID, 10)
			found = slices.DeleteFunc(found, func(old Chat) bool { return old.ID == id })
			found = append(found, Chat{id, one.Chat.Title + one.Chat.FirstName})
		}
	}
	return found, nil
}
