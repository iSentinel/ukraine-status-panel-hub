// Package share loads weather, exchange rates and outage schedules once and
// gives the answers to all panels at home.
//
// A panel asks http://HUB/load/ADDRESS, where ADDRESS is the public one without
// "https://", and gets the same answer as from there. It needs no encryption
// for that, which costs a small panel most of its free memory. When the Hub has
// no fresh answer it says so at once, and the panel asks the source itself.
package share

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Path is where the answers are.
const Path = "/load/"

const (
	maxAnswer   = 256 * 1024             // bytes; the longest one, a schedule, has about 50 KB
	maxAnswers  = 64                     // kept at a time; every place with a weather needs one or two
	loadTime    = 10 * time.Second       // for one request to a source
	answerTime  = 900 * time.Millisecond // a panel waits no longer: alerts come first
	retryAfter  = 30 * time.Second       // after a failure
	keepFor     = 2 * time.Hour          // after the last question; panels ask for rates once an hour
	renewEvery  = 15 * time.Second       // how often old answers are looked for
	renewBefore = 30 * time.Second       // before an answer is too old
)

var (
	errFull = errors.New("the Hub keeps too many answers already")
	errSlow = errors.New("the source has not answered yet")
	errOld  = errors.New("the answer of the source is too old")
)

// answer is what the Hub knows about one address.
type answer struct {
	address string
	from    source

	body []byte
	kind string        // Content-Type
	at   time.Time     // when the source gave it; earlier than it came, when a cache kept it
	err  error         // of the last request
	next time.Time     // no request before, after a failure
	busy chan struct{} // closed when the running request ends; nil: none runs

	asked time.Time // by a panel
}

// isFresh says whether the body may be given to a panel.
func (a *answer) isFresh(now time.Time) bool { return a.body != nil && now.Sub(a.at) < a.from.fresh }

// Store keeps the answers in memory.
type Store struct {
	http *http.Client

	mu      sync.Mutex
	answers map[string]*answer
}

// New makes an empty store. Nothing is loaded before a panel asks.
func New() *Store {
	return &Store{answers: map[string]*answer{}, http: &http.Client{
		Timeout: loadTime,
		// Another address could be outside of the list.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// Run renews the answers that panels still ask for, until ctx ends. So a panel
// does not have to wait for the source. Answers that belong together are only
// loaded when a panel asks (source.first).
func (s *Store) Run(ctx context.Context) {
	ticker := time.NewTicker(renewEvery)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			s.renew(now)
		}
	}
}

// renew forgets answers that nobody wants and loads the others in time.
func (s *Store) renew(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for address, one := range s.answers {
		if one.busy == nil && now.Sub(one.asked) > keepFor {
			delete(s.answers, address)
		} else if one.from.first == "" && !one.isFresh(now.Add(renewBefore)) {
			s.load(one, now)
		}
	}
}

// fits says whether a panel may get this answer: it is fresh, and not older than
// the one that the panel has read before it. The caller holds the lock.
func (s *Store) fits(one *answer, now time.Time) bool {
	first := s.answers[one.from.host+one.from.first]
	return one.isFresh(now) && (one.from.first == "" || first == nil || !one.at.Before(first.at))
}

// load starts a request for an answer, unless one runs or has just failed. The
// caller holds the lock.
func (s *Store) load(one *answer, now time.Time) {
	if one.busy != nil || now.Before(one.next) {
		return
	}
	done := make(chan struct{})
	one.busy = done
	go func() {
		body, kind, at, err := s.download(one.address, one.from.fresh)
		s.mu.Lock()
		defer s.mu.Unlock()
		if err == nil {
			one.body, one.kind, one.at, one.next = body, kind, at, time.Time{}
		} else {
			one.next = time.Now().Add(retryAfter)
			name, _, _ := strings.Cut(one.address, "/")
			slog.Debug("a shared source gave no answer", "source", name, "error", err)
		}
		one.err, one.busy = err, nil
		close(done)
	}()
}

// download asks a source for the body, its type and the time when it was new: a
// cache on the way can have kept it. An answer that is too old already is not
// good.
func (s *Store) download(address string, fresh time.Duration) (body []byte, kind string, at time.Time, err error) {
	request, err := http.NewRequest(http.MethodGet, "https://"+address, nil)
	if err != nil {
		return nil, "", at, err
	}
	request.Header.Set("User-Agent", "USP-Hub")
	request.Header.Set("Accept", "application/json")
	began := time.Now() // the time of the transfer counts as age too
	reply, err := s.http.Do(request)
	if err != nil {
		var full *url.Error
		if errors.As(err, &full) {
			err = full.Err // without the address: it can hold the place of the home
		}
		return nil, "", at, err
	}
	defer reply.Body.Close()
	if reply.StatusCode != http.StatusOK {
		return nil, "", at, fmt.Errorf("HTTP %d", reply.StatusCode)
	}
	age, err := ageOf(reply.Header)
	if err != nil {
		return nil, "", at, err
	}
	at = began.Add(-age)
	body, err = io.ReadAll(io.LimitReader(reply.Body, maxAnswer+1))
	if err == nil && len(body) > maxAnswer {
		err = errors.New("the answer is too long")
	}
	if err == nil && time.Since(at) >= fresh {
		err = errOld
	}
	return body, reply.Header.Get("Content-Type"), at, err
}

// ageOf reads how long a cache has kept the answer. Without a cache there is no
// age; one that cannot be read tells nothing, so the answer is not good.
func ageOf(header http.Header) (time.Duration, error) {
	if len(header.Values("Age")) == 0 {
		return 0, nil
	}
	seconds, err := strconv.ParseUint(header.Get("Age"), 10, 31)
	if err != nil {
		return 0, errors.New("the answer has a wrong age")
	}
	return time.Duration(seconds) * time.Second, nil
}

// get gives a fresh answer. When it has to be loaded first, get waits for it,
// but not for long; the request then goes on for the next question.
func (s *Store) get(ctx context.Context, address string, from source) (answer, error) {
	now := time.Now()
	s.mu.Lock()
	one := s.answers[address]
	if one == nil {
		if len(s.answers) >= maxAnswers {
			s.mu.Unlock()
			return answer{}, errFull
		}
		one = &answer{address: address, from: from}
		s.answers[address] = one
	}
	one.asked = now
	isGood := s.fits(one, now)
	if !isGood {
		s.load(one, now)
	}
	found, busy := *one, one.busy
	s.mu.Unlock()
	if isGood {
		return found, nil
	}
	if busy == nil {
		return answer{}, found.err
	}
	select {
	case <-busy:
	case <-time.After(answerTime):
		return answer{}, errSlow
	case <-ctx.Done():
		return answer{}, ctx.Err()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.fits(one, time.Now()) {
		return answer{}, cmp.Or(one.err, errOld)
	}
	return *one, nil
}

// ServeHTTP answers GET /load/ADDRESS. It can also give a part of an answer.
func (s *Store) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	address, err := url.Parse("https://" + strings.TrimPrefix(r.URL.RequestURI(), Path))
	if err != nil {
		http.Error(w, "This is not an address.", http.StatusBadRequest)
		return
	}
	from, isShared := find(address)
	if !isShared {
		http.Error(w, "The Hub does not share this address.", http.StatusForbidden)
		return
	}
	found, err := s.get(r.Context(), address.Host+address.RequestURI(), from)
	if err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	sum := sha256.Sum256(found.body)
	w.Header().Set("ETag", fmt.Sprintf(`"%x"`, sum[:8])) // the parts of one answer belong together
	w.Header().Set("Content-Type", found.kind)
	// The age since the source gave it: the panel has limits of its own.
	w.Header().Set("Age", strconv.Itoa(int(time.Since(found.at).Seconds())))
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(found.body))
}

// State is what the page shows about one source.
type State struct {
	Name    string `json:"name"`    // the host
	Answers int    `json:"answers"` // different ones, such as the weather of two places
	Fresh   int    `json:"fresh"`   // of them
}

// Snapshot gives the sources that panels ask for, never nil.
func (s *Store) Snapshot(now time.Time) []State {
	s.mu.Lock()
	defer s.mu.Unlock()
	byName := map[string]State{}
	for _, one := range s.answers {
		name, _, _ := strings.Cut(one.address, "/")
		state := byName[name]
		state.Name = name
		state.Answers++
		if one.isFresh(now) {
			state.Fresh++
		}
		byName[name] = state
	}
	all := []State{}
	for _, name := range slices.Sorted(maps.Keys(byName)) {
		all = append(all, byName[name])
	}
	return all
}
