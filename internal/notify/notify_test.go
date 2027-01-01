package notify

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/config"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/fleet"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/panel"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/values"
)

// pocket is a phone. The first answers can be failures.
type pocket struct {
	failures []error
	attempts int
	got      []string
}

func (*pocket) name() string { return "pocket" }

func (p *pocket) send(_ context.Context, text string) error {
	p.attempts++
	if len(p.failures) > 0 {
		err := p.failures[0]
		p.failures = p.failures[1:]
		return err
	}
	p.got = append(p.got, text)
	return nil
}

// world is what the notifier looks at.
type world struct {
	entries atomic.Pointer[[]fleet.Entry]
	sources atomic.Pointer[[]values.Source]
}

func (w *world) panels(time.Time) ([]fleet.Entry, []fleet.Event) { return *w.entries.Load(), nil }
func (w *world) values(time.Time) []values.Source                { return *w.sources.Load() }

// live runs a notifier with fake time while act changes the world. The time of
// synctest begins at midnight UTC.
func live(t *testing.T, about []string, phone *pocket, act func(n *Notifier, w *world)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		n, err := New(config.Notify{About: about}, "en", time.UTC, Secrets{})
		if err != nil {
			t.Fatal(err)
		}
		n.add(phone)
		ctx, stop := context.WithCancel(t.Context())
		w := &world{}
		w.entries.Store(new([]fleet.Entry))
		w.sources.Store(new([]values.Source))
		go n.Run(ctx, w.panels, w.values)
		synctest.Wait()
		act(n, w)
		stop()
		synctest.Wait()
	})
}

// later lets the fake time pass.
func later(d time.Duration) {
	time.Sleep(d)
	synctest.Wait()
}

func compare(t *testing.T, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

func TestEventsOfPanels(t *testing.T) {
	phone := &pocket{}
	live(t, []string{config.AboutOffline, config.AboutRestart}, phone, func(n *Notifier, _ *world) {
		n.Event(fleet.Event{Panel: "Kitchen", Kind: fleet.WentOffline, Detail: "no-answer"})
		n.Event(fleet.Event{Panel: "Hall", Kind: fleet.Restarted, Detail: "frozen"})
		n.Event(fleet.Event{Panel: "Hall", Kind: fleet.Restarted, Detail: "update"}) // wanted by the owner
		n.Event(fleet.Event{Panel: "Hall", Kind: fleet.NewFirmware, Detail: "0.7.0"})
		later(time.Minute)
		n.Event(fleet.Event{Panel: "Kitchen", Kind: fleet.CameBack})
		later(time.Minute)
	})
	compare(t, phone.got,
		"00:00 Kitchen: the panel does not answer\n00:00 Hall: the panel started again, it was stuck",
		"00:01 Kitchen: the status of the panel is available again")
}

// scripted is a panel that fails with these errors, one for each request, and
// then works. It also stands in for what the Hub would send to the panel.
type scripted struct {
	fleet.Client
	failures []error
}

func (s *scripted) Read(context.Context, config.Panel) (panel.Status, error) {
	var err error
	if len(s.failures) > 0 {
		err, s.failures = s.failures[0], s.failures[1:]
	}
	return panel.Status{Alert: "clear"}, err
}

func (*scripted) View(context.Context, config.Panel) (*panel.View, error) {
	return nil, panel.ErrRefused
}

func (*scripted) Next(string, time.Time) values.Turn { return values.Turn{} }
func (*scripted) List(string, time.Time) string      { return "" }

// toPhone is a history that keeps nothing and tells the notifier.
type toPhone struct{ *Notifier }

func (toPhone) Poll(string, *panel.Status, time.Time) {}
func (toPhone) Events() []fleet.Event                 { return nil }

// Two failures in a row make one message with their reason and one when the
// status is there again; a single failure makes none.
func TestWhyThereIsNoStatus(t *testing.T) {
	for _, test := range []struct {
		failure error
		want    string
	}{
		{panel.ErrNoAnswer, "the panel does not answer"},
		{panel.ErrLogin, "the panel answers, but its web password is missing in the Hub or wrong"},
		{panel.ErrBusy, "the panel answers, but is too short of memory to send its status"},
		{fmt.Errorf("%w: HTTP 403 <secret>", panel.ErrRefused), "the panel refuses the requests of the Hub"},
		{panel.ErrBadAnswer, "the answer from the address of the panel makes no sense"},
	} {
		phone := &pocket{}
		live(t, []string{config.AboutOffline}, phone, func(n *Notifier, _ *world) {
			kitchen := &scripted{failures: []error{nil, test.failure, nil, test.failure, test.failure}}
			all := fleet.New([]config.Panel{{Name: "Kitchen"}}, kitchen, kitchen, kitchen, toPhone{n}, nil)
			ctx, stop := context.WithCancel(context.Background()) // of the fake time
			defer stop()
			go all.Run(ctx)
			later(7 * fleet.Interval)
		})
		compare(t, phone.got, "00:04 Kitchen: "+test.want, "00:05 Kitchen: the status of the panel is available again")
	}
}

func TestOnlyWhatIsWanted(t *testing.T) {
	phone := &pocket{}
	live(t, []string{config.AboutUrgent}, phone, func(n *Notifier, _ *world) {
		n.Event(fleet.Event{Panel: "Kitchen", Kind: fleet.WentOffline})
		later(time.Minute)
	})
	compare(t, phone.got)
}

// at makes panels that answer, with what each says about the mains.
func at(mains ...string) (entries []fleet.Entry) {
	for _, one := range mains {
		entries = append(entries, fleet.Entry{State: fleet.Online, Status: &panel.Status{Mains: one}})
	}
	return entries
}

func TestMains(t *testing.T) {
	phone := &pocket{}
	live(t, config.Abouts, phone, func(_ *Notifier, w *world) {
		lost := at("power off")
		lost[0].State = fleet.Offline // what it said before is not the state of now
		for _, entries := range [][]fleet.Entry{
			at("power on", "off"), lost, at("power off", "power on"), at("waiting"),
			at("power off", "power off"), at("power off"), at("power on"),
		} {
			w.entries.Store(&entries)
			later(time.Minute)
		}
	})
	compare(t, phone.got, "00:04 The power is off", "00:06 The power is back")
}

func TestPlannedOutage(t *testing.T) {
	phone := &pocket{}
	live(t, config.Abouts, phone, func(_ *Notifier, w *world) {
		inForce, isOld := 1, 2
		entry := fleet.Entry{State: fleet.Online, Status: &panel.Status{Plan: &isOld},
			View: &panel.View{Read: time.Now(), Today: []panel.Slot{{20, 90, 2}, {180, 240, 2}}}}
		w.entries.Store(&[]fleet.Entry{entry})
		later(time.Minute) // an old schedule says nothing
		entry.Status = &panel.Status{Plan: &inForce}
		w.entries.Store(&[]fleet.Entry{entry})
		later(139 * time.Minute)
		entry.View = &panel.View{Read: time.Now(), Minute: 140, Today: entry.View.Today} // read again
		w.entries.Store(&[]fleet.Entry{entry})
		later(11 * time.Minute)
	})
	compare(t, phone.got, "00:01 An outage is planned soon, from 00:20 to 01:30", "02:30 An outage is planned soon, from 03:00 to 04:00")
}

// TestOldPlan: the status stays good while the schedule cannot be read again.
// It may have changed since, so nothing is sent until a new one is there.
func TestOldPlan(t *testing.T) {
	phone := &pocket{}
	live(t, config.Abouts, phone, func(_ *Notifier, w *world) {
		inForce := 1
		with := func(minute int, today, tomorrow []panel.Slot) fleet.Entry {
			return fleet.Entry{State: fleet.Online, Status: &panel.Status{Plan: &inForce},
				View: &panel.View{Read: time.Now(), Minute: minute, Today: today, Tomorrow: tomorrow}}
		}
		daily := []panel.Slot{{180, 240, 2}}
		old := with(0, daily, daily)
		w.entries.Store(&[]fleet.Entry{old})
		later(50 * time.Hour) // over two midnights
		// The next panel speaks when the first one has only an old schedule.
		w.entries.Store(&[]fleet.Entry{old, with(120, []panel.Slot{{140, 170, 2}}, nil)})
		later(10 * time.Minute)
		// The first one can be read again.
		w.entries.Store(&[]fleet.Entry{with(130, []panel.Slot{{200, 220, 2}}, nil)})
		later(45 * time.Minute)
	})
	compare(t, phone.got, "02:00 An outage is planned soon, from 02:20 to 02:50", "02:50 An outage is planned soon, from 03:20 to 03:40")
}

func TestUrgentSource(t *testing.T) {
	phone := &pocket{}
	live(t, config.Abouts, phone, func(_ *Notifier, w *world) {
		show := func(status string, isUrgent, isFresh bool) {
			w.sources.Store(&[]values.Source{{Name: "ups", Fresh: isFresh,
				Screen: &values.Screen{Title: "UPS", Status: status, Urgent: isUrgent}}})
			later(time.Minute)
		}
		show("On mains", false, true)
		show("On battery", true, false) // old values
		show("On battery", true, true)
		show("On battery", true, true)
		show("On mains", false, true)
	})
	compare(t, phone.got, "00:02 UPS: On battery", "00:04 UPS: On mains")
}

func TestTriesAgain(t *testing.T) {
	event := fleet.Event{Panel: "Kitchen", Kind: fleet.WentOffline}
	away := errors.New("no internet")
	for name, test := range map[string]struct {
		failures       []error
		attempts, sent int
	}{
		"back soon":  {[]error{away, away}, 3, 1},
		"a refusal":  {[]error{errRefused, nil}, 1, 0},
		"never back": {slices.Repeat([]error{away}, 100), len(pauses) + 1, 0},
	} {
		phone := &pocket{failures: test.failures}
		live(t, config.Abouts, phone, func(n *Notifier, _ *world) {
			n.Event(event)
			later(3 * time.Hour)
		})
		if phone.attempts != test.attempts || len(phone.got) != test.sent {
			t.Errorf("%s: %d attempts, got %q", name, phone.attempts, phone.got)
		}
	}
}

func TestLimits(t *testing.T) {
	phone := &pocket{}
	live(t, config.Abouts, phone, func(n *Notifier, _ *world) {
		for range maxWait + 50 { // must not block
			n.Event(fleet.Event{Panel: "Kitchen", Kind: fleet.CameBack})
		}
		later(time.Minute)
		if lines := strings.Split(phone.got[0], "\n"); len(lines) != maxLines+1 || !strings.HasPrefix(lines[maxLines], "and ") {
			t.Errorf("wrong long message: %q", lines)
		}
		for range 50 { // one message a minute
			n.Event(fleet.Event{Panel: "Kitchen", Kind: fleet.CameBack})
			later(time.Minute)
		}
		if len(phone.got) != maxHour || !strings.Contains(phone.got[maxHour-1], "Too many") {
			t.Errorf("%d messages in an hour", len(phone.got))
		}
		later(time.Hour)
		n.Event(fleet.Event{Panel: "Kitchen", Kind: fleet.CameBack})
		later(time.Minute)
		if len(phone.got) != maxHour+1 {
			t.Error("the next hour stays silent")
		}
	})
}

func TestNeedsSecrets(t *testing.T) {
	good := Secrets{Token: "123456:ABC-DEF_1234", Address: "https://ntfy.sh/topic"}
	for name, test := range map[string]struct {
		settings config.Notify
		secrets  Secrets
		isGood   bool
	}{
		"nothing wanted":  {config.Notify{}, Secrets{}, true},
		"both":            {config.Notify{TelegramChat: "1", Ntfy: true}, good, true},
		"no token":        {config.Notify{TelegramChat: "1"}, Secrets{}, false},
		"path in a token": {config.Notify{TelegramChat: "1"}, Secrets{Token: "1:../../etc/passwd/x"}, false},
		"no address":      {config.Notify{Ntfy: true}, Secrets{}, false},
	} {
		if _, err := New(test.settings, "uk", time.UTC, test.secrets); (err == nil) != test.isGood {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestEveryLanguageHasAllWords(t *testing.T) {
	for language, all := range words {
		if len(all.faults) != len(words["en"].faults) || strings.Contains(fmt.Sprintf("%#v", all), `:""`) {
			t.Errorf("%s: a text is missing", language)
		}
	}
}
