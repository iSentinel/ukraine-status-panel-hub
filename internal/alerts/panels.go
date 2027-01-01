package alerts

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"slices"
	"sync"
	"time"
)

var (
	errTooMany = errors.New("too many connections")
	errPlace   = errors.New("the server does not know this place")
)

// accept takes the connections of the panels until the listener is closed.
func (s *Server) accept(ctx context.Context, listener net.Listener, loops *sync.WaitGroup) {
	for {
		link, err := listener.Accept()
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			slog.Warn("the alert server could not take a connection", "error", err)
			if !sleep(ctx, time.Second) {
				return
			}
			continue
		}
		loops.Go(func() { s.serve(ctx, link) })
	}
}

// serve answers one panel until it leaves.
func (s *Server) serve(ctx context.Context, link net.Conn) {
	address, _, _ := net.SplitHostPort(link.RemoteAddr().String())
	stop := context.AfterFunc(ctx, func() { _ = link.Close() })
	defer stop()
	defer link.Close()
	err := s.enter(address)
	if err == nil {
		defer s.leave(address)
		err = s.talk(link, address)
	}
	if ctx.Err() == nil {
		slog.Info("the connection of a panel to the alert server ended", "address", address, "reason", err)
	}
}

// enter counts a new connection, unless there are too many.
func (s *Server) enter(address string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	all := 0
	for _, count := range s.panels {
		all += count
	}
	if all >= maxPanels {
		return errTooMany
	}
	s.panels[address]++
	return nil
}

func (s *Server) leave(address string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.panels[address]--; s.panels[address] <= 0 {
		delete(s.panels, address)
	}
}

// talk reads the request and then sends the level: at every change, and every
// few seconds without one.
func (s *Server) talk(link net.Conn, address string) error {
	if err := link.SetReadDeadline(time.Now().Add(requestTime)); err != nil {
		return err
	}
	wanted, err := readRequest(link)
	if err != nil {
		return err
	}
	where := area{wanted.region, wanted.district}
	if !s.knows(where) {
		return fmt.Errorf("%w: region %d, district %q", errPlace, where.region, where.district)
	}
	slog.Info("a panel is connected to the alert server", "address", address, "region", where.region, "district", where.district)
	gone, err := notice(link)
	if err != nil {
		return err
	}
	var last Level
	var sent time.Time
	for {
		now := time.Now()
		if level := s.level(where, now); level != last || now.Sub(sent) >= repeatEvery {
			if err := link.SetWriteDeadline(now.Add(sendTime)); err != nil {
				return err
			}
			if _, err := link.Write(frame(s.options.Key, wanted.raw, level, now)); err != nil {
				return err
			}
			last, sent = level, now
		}
		select {
		case err := <-gone:
			return err
		case <-time.After(lookEvery):
		}
	}
}

// notice tells when the panel closes the connection. A panel sends nothing
// after its request.
func notice(link net.Conn) (<-chan error, error) {
	if err := link.SetReadDeadline(time.Time{}); err != nil {
		return nil, err
	}
	gone := make(chan error, 1)
	go func() {
		_, err := link.Read(make([]byte, 1))
		gone <- err
	}()
	return gone, nil
}

// knows says whether alerts of a place can be recognised.
func (s *Server) knows(where area) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.places != nil && s.places.known[where]
}

// sortedKeys gives the keys in order, never nil.
func sortedKeys(from map[string]int) []string {
	return append([]string{}, slices.Sorted(maps.Keys(from))...)
}
