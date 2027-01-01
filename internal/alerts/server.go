// Package alerts is the "Own alert server" of USP Mini inside the Hub.
//
// It asks the public alert services every few seconds and tells the panels
// about a change at once, over a connection that stays open. The panels go on
// asking their own sources: without the Hub nothing is missing.
package alerts

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/disk"
)

const (
	regionsURL   = "https://siren.pp.ua/api/v3/regions"
	regionsFile  = "regions.json"   // the saved list of regions
	maxAnswer    = 2_000_000        // bytes of an answer of a service
	answerTime   = 8 * time.Second  // the longest wait for a service
	refusedPause = 5 * time.Minute  // after "forbidden" or "too many requests"
	retryRegions = time.Minute      // while there is no list of regions
	freshFor     = 30 * time.Second // an older answer says nothing about now

	maxPanels   = 64                     // all panels of a home, and old links of some that lost power
	requestTime = 5 * time.Second        // for the request of a panel
	repeatEvery = 5 * time.Second        // between two messages without a change
	lookEvery   = 200 * time.Millisecond // how often a change is looked for
	sendTime    = 10 * time.Second       // a panel that takes nothing so long is dropped
)

// Options are the settings of the server.
type Options struct {
	Listen string // address and port
	Key    string // the panels have the same
	Token  string // of alerts.in.ua; may be empty
	Folder string // for the list of regions
}

// answered is what a service has said last.
type answered struct {
	levels map[area]Level
	at     time.Time
	err    error
}

// Server asks the services and answers the panels.
type Server struct {
	options  Options
	services []service
	regions  string // address of the list of regions
	http     *http.Client

	mu     sync.RWMutex
	places *places // nil until the list is there
	last   []answered
	panels map[string]int // address of a panel: its connections
}

// New prepares a server; Run starts it.
func New(options Options) *Server {
	services := allServices(options.Token)
	return &Server{options: options, services: services, regions: regionsURL, last: make([]answered, len(services)),
		http: &http.Client{Timeout: answerTime}, panels: map[string]int{}}
}

// Run works until ctx ends.
func (s *Server) Run(ctx context.Context) {
	listener, err := new(net.ListenConfig).Listen(ctx, "tcp", s.options.Listen)
	if err != nil {
		slog.Error("the alert server did not start", "error", err)
		return
	}
	var loops sync.WaitGroup
	defer loops.Wait()
	loops.Go(func() { s.accept(ctx, listener, &loops) })
	context.AfterFunc(ctx, func() { _ = listener.Close() })
	slog.Info("alert server started", "listen", s.options.Listen, "services", len(s.services))
	if !s.loadPlaces(ctx) {
		return
	}
	for index := range s.services {
		loops.Go(func() { s.watch(ctx, index) })
	}
}

// loadPlaces gets the list of regions, or the saved one when the site is
// silent. It tries until there is one; false: ctx has ended.
func (s *Server) loadPlaces(ctx context.Context) bool {
	for {
		found, err := s.askPlaces(ctx)
		if err == nil {
			s.mu.Lock()
			s.places = found
			s.mu.Unlock()
			return true
		}
		slog.Warn("no list of regions for the alert server", "error", err)
		if !sleep(ctx, retryRegions) {
			return false
		}
	}
}

// askPlaces reads the list from the site and saves it, or reads the saved one.
func (s *Server) askPlaces(ctx context.Context) (*places, error) {
	path := filepath.Join(s.options.Folder, regionsFile)
	raw, err := s.download(ctx, s.regions, "")
	if err == nil {
		var found *places
		if found, err = readPlaces(raw); err == nil {
			if errSave := disk.Replace(path, raw); errSave != nil {
				slog.Warn("the list of regions was not saved", "error", errSave)
			}
			return found, nil
		}
	}
	saved, errSaved := os.ReadFile(path)
	if errSaved != nil {
		return nil, errors.Join(err, errSaved)
	}
	return readPlaces(saved)
}

// errRefused means that a service wants fewer requests or none.
var errRefused = errors.New("the service refused the request")

// download reads an address, never more than maxAnswer bytes.
func (s *Server) download(ctx context.Context, address, token string) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", "home-alert-relay/1.0")
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	reply, err := s.http.Do(request)
	if err != nil {
		return nil, err
	}
	defer reply.Body.Close()
	switch reply.StatusCode {
	case http.StatusOK:
	case http.StatusForbidden, http.StatusTooManyRequests:
		return nil, fmt.Errorf("%w: HTTP %d", errRefused, reply.StatusCode)
	default:
		return nil, fmt.Errorf("HTTP %d", reply.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(reply.Body, maxAnswer+1))
	if err == nil && len(raw) > maxAnswer {
		err = errors.New("the answer is too long")
	}
	return raw, err
}

// watch asks one service until ctx ends.
func (s *Server) watch(ctx context.Context, index int) {
	one := s.services[index]
	for {
		began := time.Now()
		var levels map[area]Level
		raw, err := s.download(ctx, one.url, one.token)
		if err == nil {
			levels, err = one.read(raw, s.places, time.Now())
		}
		if ctx.Err() != nil {
			return
		}
		s.note(index, levels, err)
		pause := one.every
		if errors.Is(err, errRefused) {
			pause = refusedPause
		}
		if !sleep(ctx, max(time.Second, pause-time.Since(began))) {
			return
		}
	}
}

// note keeps the answer of a service. After a failure the last good one counts
// until it is too old. The log gets only changes.
func (s *Server) note(index int, levels map[area]Level, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	last := &s.last[index]
	name := s.services[index].name
	if err != nil {
		if last.err == nil {
			slog.Warn("no good answer of an alert service", "service", name, "error", err)
		}
		last.err = err
		return
	}
	if last.err != nil || last.at.IsZero() {
		slog.Info("an alert service answers", "service", name)
	}
	*last = answered{levels: levels, at: time.Now()}
}

// level gives the level of a place. An alert of any service with a fresh
// answer counts. Clear needs a fresh answer without an alert of every service.
// Without a district an alert anywhere in the region counts.
func (s *Server) level(where area, now time.Time) Level {
	s.mu.RLock()
	defer s.mu.RUnlock()
	level := Clear
	for _, last := range s.last {
		if now.Sub(last.at) >= freshFor {
			level = worse(level, Unknown)
			continue
		}
		if where.district != "" {
			level = worse(level, worse(last.levels[where], last.levels[area{region: where.region}]))
			continue
		}
		for place, one := range last.levels {
			if place.region == where.region {
				level = worse(level, one)
			}
		}
	}
	return level
}

// State is what the page shows about the server.
type State struct {
	Port     string         `json:"port"`
	Panels   []string       `json:"panels"`   // addresses of the connected ones
	Services []ServiceState `json:"services"` // in the order of asking
}

// ServiceState says whether a service answers.
type ServiceState struct {
	Name  string `json:"name"`
	Fresh bool   `json:"fresh"`
}

// Snapshot gives the state for the page.
func (s *Server) Snapshot(now time.Time) *State {
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, port, _ := net.SplitHostPort(s.options.Listen)
	state := &State{Port: port, Panels: sortedKeys(s.panels)}
	for index, one := range s.services {
		state.Services = append(state.Services, ServiceState{one.name, now.Sub(s.last[index].at) < freshFor})
	}
	return state
}

// sleep waits; false: ctx has ended.
func sleep(ctx context.Context, wait time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(wait):
		return true
	}
}

// ForPanel gives the setting "alertRelay" of a panel that is to use this server.
func (s *Server) ForPanel(host netip.Addr) map[string]any {
	_, port, _ := net.SplitHostPort(s.options.Listen)
	number, _ := strconv.Atoi(port) // the server could not listen on anything else
	return map[string]any{"enabled": true, "host": host.String(), "port": number, "key": s.options.Key}
}
