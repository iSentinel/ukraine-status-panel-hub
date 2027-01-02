package share

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

const (
	weather = "api.open-meteo.com/v1/forecast?latitude=50.45"
	plan    = "raw.githubusercontent.com/uapowerguardkit/outage-data-ua/main/data/kyiv.json"
)

// internet answers instead of the real sources.
type internet struct {
	mu    sync.Mutex
	asked []string
	wait  time.Duration // before the answer begins
	slow  time.Duration // from then until its end
	code  int
	age   string
	body  string
	err   error
}

func (i *internet) RoundTrip(r *http.Request) (*http.Response, error) {
	i.mu.Lock()
	i.asked = append(i.asked, r.URL.String())
	wait := i.wait
	i.mu.Unlock()
	time.Sleep(wait)
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.err != nil {
		return nil, i.err
	}
	header := http.Header{"Content-Type": {"application/json"}}
	if i.age != "" {
		header.Set("Age", i.age)
	}
	return &http.Response{StatusCode: i.code, Header: header, Body: io.NopCloser(&slowBody{strings.NewReader(i.body), i.slow})}, nil
}

// slowBody waits before its first byte.
type slowBody struct {
	io.Reader
	wait time.Duration
}

func (b *slowBody) Read(to []byte) (int, error) {
	time.Sleep(b.wait)
	b.wait = 0
	return b.Reader.Read(to)
}

// set changes the answers.
func (i *internet) set(change func()) {
	i.mu.Lock()
	defer i.mu.Unlock()
	change()
}

// count says how many requests there were.
func (i *internet) count() int {
	i.mu.Lock()
	defer i.mu.Unlock()
	return len(i.asked)
}

// try runs a test with a store, made-up sources and a made-up clock.
func try(t *testing.T, run func(t *testing.T, s *Store, net *internet)) {
	synctest.Test(t, func(t *testing.T) {
		net := &internet{code: 200, body: "0123456789"}
		s := New()
		s.http.Transport = net
		run(t, s, net)
	})
}

// load asks the store like a panel.
func load(t *testing.T, s *Store, address, part string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequestWithContext(t.Context(), "GET", "/load/"+address, nil)
	if part != "" {
		request.Header.Set("Range", part)
	}
	recorder := httptest.NewRecorder()
	s.ServeHTTP(recorder, request)
	return recorder
}

func TestOneRequestForAllPanels(t *testing.T) {
	try(t, func(t *testing.T, s *Store, net *internet) {
		net.wait = time.Second / 2
		for range 5 {
			go load(t, s, weather, "")
		}
		if reply := load(t, s, weather, ""); reply.Code != 200 || reply.Body.String() != net.body || reply.Header().Get("Content-Length") != "10" {
			t.Errorf("HTTP %d %q", reply.Code, reply.Body)
		}
		time.Sleep(9 * time.Minute)
		load(t, s, weather, "")
		if net.count() != 1 || net.asked[0] != "https://"+weather {
			t.Errorf("asked %q", net.asked)
		}
		if state := s.Snapshot(time.Now()); len(state) != 1 || state[0] != (State{"api.open-meteo.com", 1, 1}) {
			t.Errorf("%+v", state)
		}
		time.Sleep(2 * time.Minute)
		if load(t, s, weather, ""); net.count() != 2 {
			t.Error("an old answer was given")
		}
	})
}

func TestPartsOfAnAnswer(t *testing.T) {
	try(t, func(t *testing.T, s *Store, net *internet) {
		first, second := load(t, s, plan, "bytes=0-3"), load(t, s, plan, "bytes=4-99")
		if first.Code != 206 || first.Body.String() != "0123" || first.Header().Get("Content-Range") != "bytes 0-3/10" || second.Body.String() != "456789" {
			t.Errorf("HTTP %d %q %q %q", first.Code, first.Body, first.Header(), second.Body)
		}
		mark := first.Header().Get("ETag")
		if mark == "" || mark != second.Header().Get("ETag") {
			t.Error("the parts do not belong together")
		}
		time.Sleep(11 * time.Minute)
		net.body = "abcdefghij"
		if load(t, s, plan, "bytes=0-3").Header().Get("ETag") == mark {
			t.Error("a new answer has the old mark")
		}
	})
}

// The age is counted from the source, not from the moment the Hub got it.
func TestAge(t *testing.T) {
	try(t, func(t *testing.T, s *Store, net *internet) {
		net.age = "100"
		if age := load(t, s, weather, "").Header().Get("Age"); age != "100" {
			t.Errorf("the age is %q at first", age)
		}
		time.Sleep(8 * time.Minute)
		if age := load(t, s, weather, "").Header().Get("Age"); age != "580" || net.count() != 1 {
			t.Errorf("the age is %q after 8 minutes, %d requests", age, net.count())
		}
		time.Sleep(20 * time.Second)
		if age := load(t, s, weather, "").Header().Get("Age"); age != "100" || net.count() != 2 {
			t.Errorf("an answer older than 10 minutes was kept: %q, %d requests", age, net.count())
		}
	})
}

// The time of the transfer counts too: an answer can become too old on its way.
func TestSlowTransfer(t *testing.T) {
	const schedule = "svitlopulse.andrewboyko.name/api/v1/summary" // fresh for 30 seconds
	for name, test := range map[string]struct {
		age  string
		slow time.Duration
		code int
		want string // the age that the second panel gets
	}{
		"too old at the end": {"29", 3 * time.Second, 503, ""},
		"just too old":       {"27", 3 * time.Second, 503, ""},
		"still fresh":        {"10", 3 * time.Second, 200, "14"},
		"without an age":     {"", 3 * time.Second, 200, "4"},
		"a wrong age":        {"29s", 0, 503, ""},
		"a negative age":     {"-1", 0, 503, ""},
	} {
		try(t, func(t *testing.T, s *Store, net *internet) {
			net.age, net.slow = test.age, test.slow
			load(t, s, schedule, "") // the first panel does not wait for the end
			time.Sleep(4*time.Second - min(test.slow, answerTime))
			reply := load(t, s, schedule, "")
			if reply.Code != test.code || reply.Header().Get("Age") != test.want {
				t.Errorf("%s: HTTP %d, age %q", name, reply.Code, reply.Header().Get("Age"))
			}
			time.Sleep(retryAfter + time.Second)
			net.set(func() { net.age, net.slow = "0", 0 })
			if reply := load(t, s, schedule, ""); reply.Code != 200 {
				t.Errorf("%s: HTTP %d after a good answer", name, reply.Code)
			}
		})
	}
}

// An answer that is fresh for the last moment when it comes is no empty one.
func TestTooOldWhileWaiting(t *testing.T) {
	try(t, func(t *testing.T, s *Store, _ *internet) {
		done := make(chan struct{})
		one := &answer{address: weather, from: source{fresh: time.Minute}, busy: done}
		s.answers[weather] = one
		go func() {
			time.Sleep(time.Second / 2)
			s.mu.Lock()
			defer s.mu.Unlock()
			one.body, one.at, one.busy = []byte("old"), time.Now().Add(-time.Minute), nil
			close(done)
		}()
		if reply := load(t, s, weather, ""); reply.Code != 503 {
			t.Errorf("HTTP %d %q", reply.Code, reply.Body)
		}
	})
}

// A failure never makes an old answer look new, and a panel does not wait long.
func TestFailures(t *testing.T) {
	for name, change := range map[string]func(*internet){
		"no network": func(n *internet) { n.err = errors.New("no route") },
		"HTTP 500":   func(n *internet) { n.code = 500 },
		"redirect":   func(n *internet) { n.code = 302 },
		"old":        func(n *internet) { n.age = "600" },
		"too long":   func(n *internet) { n.body = strings.Repeat("x", maxAnswer+1) },
		"slow":       func(n *internet) { n.wait = 5 * time.Second },
	} {
		try(t, func(t *testing.T, s *Store, net *internet) {
			load(t, s, weather, "")
			time.Sleep(11 * time.Minute)
			net.set(func() { change(net) })
			began := time.Now()
			reply := load(t, s, weather, "")
			if reply.Code != 503 || time.Since(began) > answerTime || strings.Contains(reply.Body.String(), "latitude") {
				t.Errorf("%s: HTTP %d after %s: %s", name, reply.Code, time.Since(began), reply.Body)
			}
			load(t, s, weather, "")
			if net.count() != 2 {
				t.Errorf("%s: asked again at once", name)
			}
			time.Sleep(retryAfter + time.Second)
			net.set(func() { net.code, net.body, net.age, net.err, net.wait = 200, "new", "", nil, 0 })
			if reply := load(t, s, weather, ""); reply.Body.String() != "new" && name != "slow" {
				t.Errorf("%s: HTTP %d %s", name, reply.Code, reply.Body)
			}
		})
	}
}

// TestRenew: a panel that asks once an hour, as for the rates, never waits for the source, and
// what nobody asks for is forgotten.
func TestRenew(t *testing.T) {
	try(t, func(t *testing.T, s *Store, net *internet) {
		go s.Run(t.Context())
		load(t, s, weather, "")
		net.set(func() { net.wait = 5 * time.Second })
		for range 4 {
			time.Sleep(time.Hour + time.Minute)
			if reply := load(t, s, weather, ""); reply.Code != 200 {
				t.Errorf("HTTP %d %s", reply.Code, reply.Body)
			}
		}
		if count := net.count(); count < 24 || count > 28 {
			t.Errorf("%d requests in four hours", count)
		}
		time.Sleep(keepFor + time.Minute)
		if len(s.Snapshot(time.Now())) != 0 {
			t.Error("an answer that nobody wants is kept")
		}
	})
}

// The summary of the schedule and the group of a panel belong together: the
// group must not be older, and not much newer.
func TestGroupFitsTheSummary(t *testing.T) {
	const summary, group = "svitlopulse.andrewboyko.name/api/v1/summary", "svitlopulse.andrewboyko.name/api/v1/groups/dtek/1.1"
	try(t, func(t *testing.T, s *Store, net *internet) {
		go s.Run(t.Context())
		began := time.Now()
		go func() { // the source has a new schedule every 30 s
			for number := 0; ; number++ {
				net.set(func() { net.body = strconv.Itoa(number) })
				select {
				case <-t.Context().Done():
					return
				case <-time.After(30 * time.Second):
				}
			}
		}()
		read := func(address string) int {
			reply := load(t, s, address, "")
			number, err := strconv.Atoi(reply.Body.String())
			if reply.Code != 200 || err != nil {
				t.Fatalf("HTTP %d %s", reply.Code, reply.Body)
			}
			return number
		}
		synctest.Wait()
		asked := 0
		for time.Since(began) < 3*time.Hour { // several panels, each with its own pause
			for _, pause := range []time.Duration{2 * time.Second, 11 * time.Second, 15 * time.Second} {
				first := read(summary)
				time.Sleep(pause)
				if second := read(group); second < first || second > first+2 {
					t.Fatalf("after %s: summary %d, group %d", time.Since(began), first, second)
				}
				asked += 2
				time.Sleep(7 * time.Second)
			}
			time.Sleep(time.Minute)
		}
		if net.count() > asked {
			t.Errorf("%d requests to the source for %d questions", net.count(), asked)
		}
	})
}

// A cache on the way can hold a group that is older than the summary also after
// it was loaded again. The panel then gets no answer instead of a wrong pair.
func TestOldGroupFromACache(t *testing.T) {
	const summary, group = "svitlopulse.andrewboyko.name/api/v1/summary", "svitlopulse.andrewboyko.name/api/v1/groups/dtek/1.1"
	try(t, func(t *testing.T, s *Store, net *internet) {
		if reply := load(t, s, summary, ""); reply.Code != 200 {
			t.Fatalf("the summary: HTTP %d", reply.Code)
		}
		time.Sleep(5 * time.Second)
		net.set(func() { net.age = "20" }) // fresh, but 15 s older than the summary
		if reply := load(t, s, group, ""); reply.Code != 503 {
			t.Errorf("an older group: HTTP %d", reply.Code)
		}
		net.set(func() { net.age = "" })
		if reply := load(t, s, group, ""); reply.Code != 200 || net.count() != 3 {
			t.Errorf("a new group: HTTP %d after %d requests", reply.Code, net.count())
		}
	})
}

func TestOnlyTheList(t *testing.T) {
	try(t, func(t *testing.T, s *Store, net *internet) {
		for _, address := range []string{
			"example.com/", "", "kyiv.digital/open-api/air-alert/state", "siren.pp.ua/api/v3/alerts", "neptun.in.ua/api/v1/alerts",
			"api.open-meteo.com/v1/forecasts", "api.open-meteo.com:8443/v1/forecast", "me@api.open-meteo.com/v1/forecast",
			"raw.githubusercontent.com/uapowerguardkit/outage-data-ua/main/data/../../x", "raw.githubusercontent.com/uapowerguardkit/outage-data-ua/main/data/%2e%2e/x",
			"raw.githubusercontent.com/uapowerguardkit/outage-data-ua/main/data//x", "raw.githubusercontent.com/iSentinel/ukraine-status-panel-mini/main/firmware/x",
			"api.open-meteo.com/v1/forecast?" + strings.Repeat("x", maxAddress),
		} {
			if reply := load(t, s, address, ""); reply.Code != 403 {
				t.Errorf("%.90q: HTTP %d", address, reply.Code)
			}
		}
		if len(net.asked) != 0 {
			t.Errorf("asked %q", net.asked)
		}
		for i := range maxAnswers + 1 {
			reply := load(t, s, weather+strings.Repeat("1", i), "")
			if isFull := i == maxAnswers; isFull != (reply.Code == 503) {
				t.Errorf("answer %d: HTTP %d", i, reply.Code)
			}
		}
	})
}
