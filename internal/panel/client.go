// Package panel reads the state of one USP Mini panel over the home network.
//
// It only sends GET /api/status. It never changes a setting, never restarts
// a panel and never installs firmware.
package panel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/config"
)

const (
	statusPath     = "/api/status"
	connectTimeout = 4 * time.Second
	replyTimeout   = 8 * time.Second // the whole request, the login included
	maxReplyBytes  = 32 * 1024       // the largest status reply accepted
)

// The reasons why a panel could not be read. The page explains each one.
var (
	ErrNoAnswer  = errors.New("no answer")
	ErrLogin     = errors.New("the web password is missing or wrong")
	ErrRefused   = errors.New("the panel refused the request")
	ErrBadAnswer = errors.New("the answer is not from a panel with USP Mini")
)

// Status holds the values of a panel that the Hub shows. The panel sends many
// more; the rest, such as the name of the Wi-Fi network, is not kept.
// A pointer is nil when the firmware does not send that value.
type Status struct {
	Variant     string         `json:"variant"`         // the build: board and options
	Version     string         `json:"version"`         // firmware version
	Build       string         `json:"build"`           // source commit of the firmware
	Hostname    string         `json:"hostname"`        // network name
	Uptime      int64          `json:"uptime"`          // seconds since the start
	Restart     string         `json:"miniRestart"`     // why the panel started
	Alert       string         `json:"miniAlert"`       // clear, active, stale-active, unknown
	Update      *string        `json:"miniUpdate"`      // newer version, "" when none
	UpdateError string         `json:"miniUpdateError"` // why the check for it failed
	Signal      *int           `json:"rssi"`            // Wi-Fi signal, dBm
	Heap        *int64         `json:"heap"`            // free memory now, bytes
	LowHeap     *int64         `json:"lowHeap"`         // the lowest since the start
	Fails       map[string]int `json:"miniFails"`       // failed requests of each source
	Pauses      map[string]int `json:"miniPauses"`      // sources that do not answer now
}

// Client reads panels. One client serves all of them.
type Client struct {
	http     *http.Client
	password string
}

// NewClient makes a client. password is the web password of the panels;
// it may be empty.
func NewClient(password string) *Client {
	dialer := &net.Dialer{Timeout: connectTimeout}
	return &Client{
		password: password,
		http: &http.Client{
			Timeout: replyTimeout,
			Transport: &http.Transport{
				Proxy:       nil, // the home network is reached directly
				DialContext: dialer.DialContext,
				// A panel has room for few connections: do not hold one.
				DisableKeepAlives: true,
			},
			// A panel never sends the reader to another address.
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

// Read asks one panel for its state.
func (c *Client) Read(ctx context.Context, target config.Panel) (Status, error) {
	ctx, cancel := context.WithTimeout(ctx, replyTimeout)
	defer cancel()
	reply, err := c.get(ctx, target, "")
	if err != nil {
		return Status{}, err
	}
	if reply.StatusCode == http.StatusUnauthorized && c.password != "" {
		reply.Body.Close()
		reply, err = c.get(ctx, target, reply.Header.Get("WWW-Authenticate"))
		if err != nil {
			return Status{}, err
		}
	}
	defer reply.Body.Close()
	switch reply.StatusCode {
	case http.StatusOK:
		return decode(reply.Body)
	case http.StatusUnauthorized:
		return Status{}, ErrLogin
	default:
		return Status{}, fmt.Errorf("%w: HTTP %d", ErrRefused, reply.StatusCode)
	}
}

// get sends one request. challenge is the login question of the panel; it is
// empty for the first request.
func (c *Client) get(ctx context.Context, target config.Panel, challenge string) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+target.Host+statusPath, nil)
	if err != nil {
		return nil, err
	}
	if challenge != "" {
		if err := login(request, challenge, target.User, c.password); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrLogin, err)
		}
	}
	reply, err := c.http.Do(request)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNoAnswer, err)
	}
	return reply, nil
}

// decode reads the reply of a panel, never more than maxReplyBytes of it.
func decode(body io.Reader) (Status, error) {
	raw, err := io.ReadAll(io.LimitReader(body, maxReplyBytes+1))
	if err != nil {
		return Status{}, fmt.Errorf("%w: %v", ErrNoAnswer, err)
	}
	if len(raw) > maxReplyBytes {
		return Status{}, fmt.Errorf("%w: more than %d bytes", ErrBadAnswer, maxReplyBytes)
	}
	var status Status
	if err := json.Unmarshal(raw, &status); err != nil {
		return Status{}, fmt.Errorf("%w: %v", ErrBadAnswer, err)
	}
	// Every USP Mini sends its alert state; other devices do not.
	if status.Alert == "" || status.Uptime < 0 {
		return Status{}, ErrBadAnswer
	}
	return status, nil
}
