package calendar

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	interval = 15 * time.Minute // between two requests to one calendar
	timeout  = 30 * time.Second // for one request
	maxFile  = 16 * 1024 * 1024 // bytes; many years of a calendar fit
)

var errLarge = errors.New("the calendar is larger than 16 MB")

// CheckLink makes a usual link of a calendar link and refuses one that is
// not encrypted. The link is a secret, so the error does not show it.
func CheckLink(link string) (string, error) {
	// Phones give a link that begins with webcal://.
	if rest, ok := strings.CutPrefix(link, "webcal://"); ok {
		link = "https://" + rest
	}
	address, err := url.Parse(link)
	if err != nil || address.Scheme != "https" || address.Host == "" {
		return "", errors.New("the link must begin with https:// or webcal://")
	}
	return link, nil
}

// Watch reads one calendar once per interval until ctx ends.
func Watch(ctx context.Context, name, link string, board *Board) {
	client := &http.Client{CheckRedirect: onlyHTTPS}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		events, err := fetch(ctx, client, link, board.zone)
		if ctx.Err() == nil {
			board.put(name, events, err, time.Now())
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// onlyHTTPS follows a link to another address when it is encrypted too.
func onlyHTTPS(next *http.Request, before []*http.Request) error {
	if next.URL.Scheme != "https" || len(before) > 5 {
		return errors.New("the link leads to an address that is not allowed")
	}
	return nil
}

// fetch asks for the calendar once.
func fetch(ctx context.Context, client *http.Client, link string, zone *time.Location) ([]Event, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return nil, errors.New("the link is wrong")
	}
	reply, err := client.Do(request)
	if err != nil {
		return nil, withoutLink(err)
	}
	defer reply.Body.Close()
	if reply.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the calendar answered HTTP %d", reply.StatusCode)
	}
	limited := &io.LimitedReader{R: reply.Body, N: maxFile + 1}
	events, err := read(limited, zone, time.Now())
	if limited.N <= 0 {
		return nil, errLarge
	}
	return events, err
}

// withoutLink takes the secret link out of the text of an error.
func withoutLink(err error) error {
	if inner, ok := errors.AsType[*url.Error](err); ok {
		return inner.Err
	}
	return err
}
