// Package panel talks to one USP Mini panel over the home network.
//
// It reads GET /api/status, the schedule and the weather (GET /api/view) and,
// only when the file says so, a copy of the settings (GET /api/export). It sends values to the "Home server" screen
// (POST /api/widgets) and calendar events; messages of
// rules too (POST /api/notify). For panels that work together it
// also changes settings (POST /api/config) and chooses the screen
// (POST /api/screen). Only when the owner asks for it, it puts a copy of the
// settings back (POST /api/import), after which the panel starts again. It
// never installs firmware.
package panel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/config"
)

const (
	statusPath     = "/api/status"
	widgetsPath    = "/api/widgets"
	eventsPath     = "/api/events"
	exportPath     = "/api/export"
	configPath     = "/api/config"
	importPath     = "/api/import"
	screenPath     = "/api/screen"
	viewPath       = "/api/view"
	notifyPath     = "/api/notify"
	connectTimeout = 4 * time.Second
	replyTimeout   = 8 * time.Second // the whole request, the login included
	maxReplyBytes  = 32 * 1024       // the largest reply accepted
	noticeSeconds  = "20"            // how long a message stays on the screen
)

// The reasons why a panel could not be read. The page explains each one.
var (
	ErrNoAnswer  = errors.New("no answer")
	ErrLogin     = errors.New("the web password is missing or wrong")
	ErrRefused   = errors.New("the panel refused the request")
	ErrBadAnswer = errors.New("the answer is not from a panel with USP Mini")
	ErrOff       = errors.New("the Home server screen is off on the panel")
	ErrBusy      = errors.New("the panel needs its memory for something else")
)

// Status holds the values of a panel that the Hub shows. The panel sends many
// more; the rest, such as the name of the Wi-Fi network, is not kept.
// A pointer is nil when the firmware does not send that value.
type Status struct {
	Variant     string         `json:"variant"`             // the build: board and options
	Version     string         `json:"version"`             // firmware version
	Build       string         `json:"build"`               // source commit of the firmware
	Hostname    string         `json:"hostname"`            // network name
	Uptime      int64          `json:"uptime"`              // seconds since the start
	Restart     string         `json:"miniRestart"`         // why the panel started
	Alert       string         `json:"miniAlert"`           // clear, active, stale-active, unknown
	Screen      string         `json:"miniScreen"`          // what it shows: time, weather, alert
	Update      *string        `json:"miniUpdate"`          // newer version, "" when none
	UpdateError string         `json:"miniUpdateError"`     // why the check for it failed
	Mains       string         `json:"miniSvitlobot"`       // power on, power off, waiting, off
	Plan        *int           `json:"miniPowerState"`      // the outage schedule: 0 none, 1 good, 2 old
	Emergency   bool           `json:"miniPowerEmergency"`  // outages that no schedule names
	Signal      *int           `json:"rssi"`                // Wi-Fi signal, dBm
	Heap        *int64         `json:"heap"`                // free memory now, bytes
	LowHeap     *int64         `json:"lowHeap"`             // the lowest since the start
	Fails       map[string]int `json:"miniFails"`           // failed requests of each source
	Pauses      map[string]int `json:"miniPauses"`          // sources that do not answer now
	GoodAge     *int64         `json:"miniAlertGoodAgeSec"` // since the last good alert answer
	Checks      *int64         `json:"miniAlertChecks"`     // alert checks since the start
	GoodChecks  *int64         `json:"miniAlertGoodChecks"` // those with a good answer
	AnswerMs    int64          `json:"answerMs"`            // how long the Hub waited for this answer
	Network     Network        `json:"-"`                   // for package health, not for the page
}

// What a panel says about the mains when it watches them.
const (
	MainsOn  = "power on"
	MainsOff = "power off"
)

// HasPlan says whether the outage schedule of the panel is in force.
func (s *Status) HasPlan() bool { return s.Plan != nil && *s.Plan == 1 && !s.Emergency }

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
	began := time.Now()
	raw, err := c.get(ctx, target, statusPath)
	if err != nil {
		return Status{}, err
	}
	took := time.Since(began)
	status, err := decode(raw)
	status.AnswerMs = took.Milliseconds()
	return status, err
}

// Settings asks one panel for its settings. The panel leaves out all
// passwords and keys.
func (c *Client) Settings(ctx context.Context, target config.Panel) ([]byte, error) {
	return c.get(ctx, target, exportPath)
}

// get reads an address of a panel, never more than maxReplyBytes of it.
func (c *Client) get(ctx context.Context, target config.Panel, path string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, replyTimeout)
	defer cancel()
	reply, err := c.ask(ctx, target, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	defer reply.Body.Close()
	switch reply.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized:
		return nil, ErrLogin
	case http.StatusServiceUnavailable:
		return nil, ErrBusy
	default:
		return nil, fmt.Errorf("%w: HTTP %d", ErrRefused, reply.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(reply.Body, maxReplyBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNoAnswer, err)
	}
	if len(raw) > maxReplyBytes {
		return nil, fmt.Errorf("%w: more than %d bytes", ErrBadAnswer, maxReplyBytes)
	}
	return raw, nil
}

// Show sends values to the "Home server" screen of one panel.
func (c *Client) Show(ctx context.Context, target config.Panel, body []byte) error {
	return c.post(ctx, target, widgetsPath, body)
}

// SendEvents replaces the list of calendar events of one panel.
func (c *Client) SendEvents(ctx context.Context, target config.Panel, list string) error {
	return c.post(ctx, target, eventsPath, []byte(list))
}

// Change saves settings on one panel. Settings that the body does not name
// stay as they are, and the panel goes on without a restart.
func (c *Client) Change(ctx context.Context, target config.Panel, body []byte) error {
	return c.post(ctx, target, configPath, body)
}

// Import restores settings of a copy on one panel. Settings that the body does
// not name stay as they are. The panel answers and then starts again.
func (c *Client) Import(ctx context.Context, target config.Panel, body []byte) error {
	return c.post(ctx, target, importPath, body)
}

// Turn makes a panel show a screen now, for one full turn.
func (c *Client) Turn(ctx context.Context, target config.Panel, screen string) error {
	return c.post(ctx, target, screenPath, []byte(url.Values{"page": {screen}}.Encode()))
}

// Notify shows a short message on the whole screen of a panel.
func (c *Client) Notify(ctx context.Context, target config.Panel, text string) error {
	return c.post(ctx, target, notifyPath, []byte(url.Values{"text": {text}, "sec": {noticeSeconds}}.Encode()))
}

// post sends data to a panel and turns its answer into an error or nil.
func (c *Client) post(ctx context.Context, target config.Panel, path string, body []byte) error {
	ctx, cancel := context.WithTimeout(ctx, replyTimeout)
	defer cancel()
	reply, err := c.ask(ctx, target, http.MethodPost, path, body)
	if err != nil {
		return err
	}
	defer reply.Body.Close()
	switch reply.StatusCode {
	case http.StatusOK:
		return nil
	case http.StatusUnauthorized:
		return ErrLogin
	case http.StatusConflict:
		return ErrOff
	case http.StatusServiceUnavailable:
		return ErrBusy
	default:
		// The panel says in a few words what is wrong with the data.
		why, _ := io.ReadAll(io.LimitReader(reply.Body, 200))
		return fmt.Errorf("%w: HTTP %d %s", ErrRefused, reply.StatusCode, why)
	}
}

// ask sends a request and, when the panel asks for a login, sends it again
// with the answer to the login question.
func (c *Client) ask(ctx context.Context, target config.Panel, method, path string, body []byte) (*http.Response, error) {
	reply, err := c.send(ctx, target, method, path, body, "")
	if err != nil || reply.StatusCode != http.StatusUnauthorized || c.password == "" {
		return reply, err
	}
	reply.Body.Close()
	return c.send(ctx, target, method, path, body, reply.Header.Get("WWW-Authenticate"))
}

// send sends one request. challenge is the login question of the panel; it
// is empty for the first request.
func (c *Client) send(ctx context.Context, target config.Panel, method, path string, body []byte, challenge string) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, method, "http://"+target.Host+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	switch path {
	case widgetsPath, configPath, importPath:
		request.Header.Set("Content-Type", "application/json")
	case screenPath, notifyPath:
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	case eventsPath:
		request.Header.Set("Content-Type", "text/plain; charset=utf-8")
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

// decode takes over the status reply of a panel.
func decode(raw []byte) (Status, error) {
	var status Status
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return Status{}, fmt.Errorf("%w: %v", ErrBadAnswer, err)
	}
	// An addition of another form must not cost the alert state.
	additions := map[string]**int64{"miniAlertGoodAgeSec": &status.GoodAge, "miniAlertChecks": &status.Checks, "miniAlertGoodChecks": &status.GoodChecks}
	for name, target := range additions {
		*target = readAddition[*int64](fields[name])
		delete(fields, name)
	}
	delete(fields, "answerMs") // the Hub measures it
	rest, err := json.Marshal(fields)
	if err == nil {
		err = json.Unmarshal(rest, &status)
	}
	if err != nil {
		return Status{}, fmt.Errorf("%w: %v", ErrBadAnswer, err)
	}
	// Every USP Mini sends its alert state; other devices do not.
	if status.Alert == "" || status.Uptime < 0 {
		return Status{}, ErrBadAnswer
	}
	err = json.Unmarshal(raw, &status.Network) // it takes every form of its parts
	return status, err
}
