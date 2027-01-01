package fleet

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/config"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/panel"
)

// screenBits are the screens of the models below by their bit in "miniScreens".
var screenBits = []struct {
	bit  int
	name string
}{{1, "time"}, {2, "weather"}, {16, "voltage"}, {32, "currency"}}

// model is a panel that behaves like the firmware: it keeps the settings it
// knows, changes its screens by its own clock and may lack some of them.
type model struct {
	sync.Mutex
	busy     atomic.Bool    // a request is being answered
	settings map[string]any // the part "clock" of its settings
	unknown  []string       // settings that its firmware does not have
	lacks    []string       // screens that it does not have
	slow     float64        // how much longer every turn takes on this panel
	alert    string
	silent   bool          // it does not answer
	late     bool          // it answers only after some seconds
	secret   bool          // its settings have a password inside
	reading  time.Duration // how much longer its settings take
	booted   time.Time

	shown   int // place in the list of its screens
	since   time.Time
	changes int // requests that changed settings
	turns   int
}

// screens lists what the panel shows in turn.
func (m *model) screens() []string {
	var all []string
	for _, one := range screenBits {
		if int(m.settings["miniScreens"].(float64))&one.bit != 0 && !slices.Contains(m.lacks, one.name) {
			all = append(all, one.name)
		}
	}
	return all
}

// screen gives the screen of this moment.
func (m *model) screen() string {
	if m.alert == "active" {
		return "alert"
	}
	turn := time.Duration(m.settings["miniRotateSec"].(float64) * (1 + m.slow) * float64(time.Second))
	passed := int(time.Since(m.since) / turn)
	m.since = m.since.Add(time.Duration(passed) * turn)
	m.shown += passed
	all := m.screens()
	return all[m.shown%len(all)]
}

// with does something with a panel while the Hub works too.
func (m *model) with(do func()) {
	m.Lock()
	defer m.Unlock()
	do()
}

// home is a number of panels by name. It fails the test when a panel gets a
// request while it is still busy with another one.
type home struct {
	t      *testing.T
	panels map[string]*model
}

// use gives a panel after the time that a real one needs for an answer.
func (h *home) use(target config.Panel, do func(m *model) error) error {
	m := h.panels[target.Name]
	if m.busy.Swap(true) {
		h.t.Errorf("%s got two requests at a time", target.Name)
	}
	defer m.busy.Store(false)
	m.Lock()
	wait := 50 * time.Millisecond
	if m.silent {
		wait = 4 * time.Second
	}
	if m.late {
		wait = 7 * time.Second
	}
	m.Unlock()
	time.Sleep(wait) // without the lock: the test must not stop the time
	m.Lock()
	defer m.Unlock()
	if m.silent {
		return panel.ErrNoAnswer
	}
	return do(m)
}

func (h *home) Read(_ context.Context, target config.Panel) (status panel.Status, err error) {
	err = h.use(target, func(m *model) error {
		status = panel.Status{Alert: m.alert, Screen: m.screen(), Version: "0.6.2", Uptime: int64(time.Since(m.booted).Seconds())}
		return nil
	})
	return status, err
}

func (h *home) Settings(_ context.Context, target config.Panel) (export []byte, err error) {
	time.Sleep(h.panels[target.Name].reading)
	err = h.use(target, func(m *model) error {
		all := exported(h.t)
		all["clock"], all["hostname"] = m.settings, target.Name
		if m.secret {
			all["auth"].(map[string]any)["pass"] = "1234"
		}
		export, err = json.Marshal(all)
		return err
	})
	return export, err
}

func (h *home) Change(_ context.Context, target config.Panel, body []byte) error {
	return h.use(target, func(m *model) error {
		var all map[string]map[string]any
		if err := json.Unmarshal(body, &all); err != nil || len(all) != 1 || all["clock"] == nil {
			h.t.Errorf("%s got wrong settings: %s", target.Name, body)
		}
		m.changes++
		for name, value := range all["clock"] {
			if !slices.Contains(m.unknown, name) {
				m.settings[name] = value
			}
		}
		return nil
	})
}

func (h *home) View(context.Context, config.Panel) (*panel.View, error) {
	return nil, panel.ErrRefused
}

func (h *home) Notify(context.Context, config.Panel, string) error { return nil }

func (h *home) Turn(_ context.Context, target config.Panel, screen string) error {
	return h.use(target, func(m *model) error {
		m.turns++
		if place := slices.Index(m.screens(), screen); place >= 0 && m.alert != "active" {
			m.shown, m.since = place, time.Now()
		}
		return nil // the firmware says "ok" also for a screen that is off
	})
}

func (*home) Show(context.Context, config.Panel, []byte) error { return nil }

func (*home) SendEvents(context.Context, config.Panel, string) error { return nil }

// exported is a real settings copy.
func exported(t *testing.T) map[string]any {
	t.Helper()
	raw, err := os.ReadFile("../copies/testdata/export.json")
	if err != nil {
		t.Fatal(err)
	}
	var all map[string]any
	if err := json.Unmarshal(raw, &all); err != nil {
		t.Fatal(err)
	}
	return all
}

// sevenPanels makes panels of all supported boards, each with other settings,
// another speed of its clock and another moment of its last screen change.
func sevenPanels(t *testing.T) (*home, []config.Panel, config.Group) {
	names := []string{"Ultra white", "Ultra green", "SDC2", "C2", "NMTV", "Pro", "Pro touch"}
	at := &home{t: t, panels: map[string]*model{}}
	var list []config.Panel
	for i, name := range names {
		clock := exported(t)["clock"].(map[string]any)
		clock["miniScreens"], clock["miniRotateSec"] = float64(1+2*(i%2)), float64(10+i)
		began := time.Now().Add(-time.Duration(i) * 3 * time.Second)
		at.panels[name] = &model{settings: clock, alert: "clear", slow: float64(i) / 5000, booted: began, since: began}
		list = append(list, config.Panel{Name: name, Host: name})
	}
	main := at.panels[names[0]].settings
	main["miniScreens"], main["miniRotateSec"], main["miniTheme"] = float64(1+2+32), float64(15), float64(2)
	return at, list, config.Group{Main: names[0], Others: names[1:], Screens: true}
}

// pass lets the time go by and waits until the Hub has nothing to do.
func pass(d time.Duration) {
	time.Sleep(d)
	synctest.Wait()
}

// startGroup runs the Hub for these panels until the test ends.
func startGroup(t *testing.T, at *home, list []config.Panel, groups ...config.Group) *Fleet {
	f := New(list, at, turns{}, nothing{}, &noHistory{}, nil)
	f.Join(groups)
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { f.Run(ctx); close(done) }()
	t.Cleanup(func() { stop(); <-done })
	return f
}

// together counts in how many of 600 seconds all these panels show one screen.
func (h *home) together(names []string) int {
	count := 0
	for range 600 {
		pass(time.Second)
		seen := map[string]bool{}
		for _, name := range names {
			h.panels[name].Lock()
			seen[h.panels[name].screen()] = true
			h.panels[name].Unlock()
		}
		if len(seen) == 1 {
			count++
		}
	}
	return count
}

// nothing gives no values and no events.
type nothing struct{}

func (nothing) List(string, time.Time) string { return "" }

func TestSevenPanelsOfAllModelsWorkTogether(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		at, list, wanted := sevenPanels(t)
		names := append([]string{wanted.Main}, wanted.Others...)
		at.panels["C2"].unknown = []string{"miniTheme"} // another firmware
		startGroup(t, at, list, wanted)
		pass(6 * time.Minute)
		if got := at.together(names); got < 540 {
			t.Errorf("one screen on all panels only in %d of 600 seconds", got)
		}
		pass(24 * time.Hour)
		if got := at.together(names); got < 540 {
			t.Errorf("a day later: in %d of 600 seconds", got)
		}
		main := at.panels[wanted.Main]
		for name, one := range at.panels {
			want := maps.Clone(main.settings)
			if name == "C2" {
				want["miniTheme"] = one.settings["miniTheme"]
			}
			if !reflect.DeepEqual(one.settings, want) {
				t.Errorf("%s has other settings", name)
			}
			// The flash memory wears out: settings are written once.
			if name != wanted.Main && one.changes != 1 || name == wanted.Main && one.changes != 0 {
				t.Errorf("%s got settings %d times", name, one.changes)
			}
			if one.turns > 24*60 {
				t.Errorf("%s was asked for a screen %d times", name, one.turns)
			}
		}
	})
}

func TestOneBadPanelDoesNotStopTheOthers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		at, list, wanted := sevenPanels(t)
		at.panels["Pro"].silent, at.panels["SDC2"].alert = true, "active"
		f := startGroup(t, at, list, wanted)
		pass(6 * time.Minute)
		if got := at.together([]string{"Ultra white", "Ultra green", "C2", "NMTV", "Pro touch"}); got < 540 {
			t.Errorf("one screen only in %d of 600 seconds", got)
		}
		if one := at.panels["SDC2"]; one.changes+one.turns != 0 {
			t.Errorf("a panel with an alert got %d settings and %d screens", one.changes, one.turns)
		}
		entries, _ := f.Snapshot(time.Now())
		if got := entries[5].Together.Reason; entries[5].State != Offline || got != waitingForMain {
			t.Errorf("the silent panel: %s, %q", entries[5].State, got)
		}
		at.panels["Pro"].with(func() { at.panels["Pro"].silent = false })
		at.panels["SDC2"].with(func() { at.panels["SDC2"].alert = "clear" })
		pass(6 * time.Minute)
		if got := at.together(append(wanted.Others, wanted.Main)); got < 540 {
			t.Errorf("all are back, one screen only in %d of 600 seconds", got)
		}
	})
}

func TestNewSettingsStartTheScreensTogether(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		at, list, wanted := sevenPanels(t)
		startGroup(t, at, list, wanted)
		pass(12 * time.Minute)
		main, last := at.panels[wanted.Main], at.panels["Pro touch"]
		main.with(func() { main.settings["miniScreens"], main.settings["miniRotateSec"] = float64(1+32), float64(23) })
		for isNew := false; !isNew; pass(time.Second) {
			last.with(func() { isNew = last.changes == 2 })
		}
		pass(3 * time.Second)
		for second := range 45 { // less than until the next request
			seen := map[string]bool{}
			for _, one := range at.panels {
				one.with(func() { seen[one.screen()] = true })
			}
			if len(seen) != 1 {
				t.Fatalf("%d seconds after the settings: %v", second, seen)
			}
			pass(time.Second)
		}
	})
}

func TestAlertOnTheMainPanelStopsTheWork(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		at, list, wanted := sevenPanels(t)
		at.panels[wanted.Main].alert = "active"
		startGroup(t, at, list, wanted)
		pass(time.Hour)
		for name, one := range at.panels {
			if one.changes+one.turns != 0 {
				t.Errorf("%s got settings or a screen", name)
			}
		}
	})
}

// Slow panels delay the last one of their group. An alert that began there
// meanwhile is not known yet, so the old "no alert" must not count.
func TestOldCalmIsNotBelieved(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		at, list, wanted := sevenPanels(t)
		for _, name := range wanted.Others[:5] {
			at.panels[name].late = true
		}
		last := at.panels[wanted.Others[5]]
		startGroup(t, at, list, wanted)
		pass(calmFor)
		last.with(func() { last.alert = "active" })
		before := last.changes + last.turns
		pass(10 * time.Minute)
		if last.changes+last.turns != before {
			t.Error("a panel with an alert was changed")
		}
		last.with(func() { last.alert = "clear" })
		pass(10 * time.Minute)
		if last.changes == 0 {
			t.Error("the panel never got the settings")
		}
	})
}

// "No alert" can also become old while the settings of a panel are read.
func TestCalmEndsWhileSettingsAreRead(t *testing.T) {
	for old, fresh := range []int{1, 0} { // places of the main and the other panel
		t.Run([]string{"main", "other"}[old], func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				at, list, wanted := sevenPanels(t)
				list, wanted.Others = list[:2], wanted.Others[:1]
				other, late := at.panels[list[1].Name], at.panels[list[old].Name]
				other.reading = 2 * time.Second
				f := New(list, at, turns{}, nothing{}, &noHistory{}, nil)
				f.Join([]config.Group{wanted})
				share := func(panels ...int) {
					for _, index := range panels {
						f.poll(t.Context(), index)
					}
					f.shareSettings(t.Context(), f.groups[0])
				}
				f.poll(t.Context(), old)
				pass(calmFor - time.Second)
				late.alert = "active"
				share(fresh)
				if other.changes != 0 {
					t.Errorf("%s has an alert, but settings were sent", list[old].Name)
				}
				late.alert = "clear"
				share(0, 1)
				if other.changes != 1 {
					t.Errorf("after a new answer of %s: %d changes", list[old].Name, other.changes)
				}
			})
		})
	}
}

func TestOldSettingsOfTheMainPanelAreNotSent(t *testing.T) {
	for name, spoil := range map[string]func(main *model, isBad bool){
		"alert": func(main *model, isBad bool) {
			main.alert = map[bool]string{true: "active", false: "clear"}[isBad]
		},
		"alert not known": func(main *model, isBad bool) {
			main.alert = map[bool]string{true: "unknown", false: "clear"}[isBad]
		},
		"no answer":         func(main *model, isBad bool) { main.silent = isBad },
		"settings rejected": func(main *model, isBad bool) { main.secret = isBad },
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				at, list, wanted := sevenPanels(t)
				startGroup(t, at, list, wanted)
				pass(10 * time.Minute) // the Hub knows the settings now
				main, other := at.panels[wanted.Main], at.panels["Pro"]
				other.with(func() { other.settings["miniRotateSec"] = float64(99) })
				main.with(func() { spoil(main, true) })
				pass(3 * time.Hour) // the other panel is compared every hour
				if other.changes != 1 || other.settings["miniRotateSec"] != float64(99) {
					t.Errorf("the panel got old settings, %d changes", other.changes)
				}
				main.with(func() { spoil(main, false) })
				pass(10 * time.Minute)
				if other.changes != 2 || other.settings["miniRotateSec"] != float64(15) {
					t.Errorf("no settings after the main panel is back, %d changes", other.changes)
				}
			})
		})
	}
}

func TestScreenThatOneModelDoesNotHave(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		at, list, wanted := sevenPanels(t)
		at.panels[wanted.Main].settings["miniScreens"] = float64(1 + 2 + 16)
		at.panels["C2"].lacks = []string{"voltage"}
		f := startGroup(t, at, list, wanted)
		pass(3 * time.Hour)
		entries, _ := f.Snapshot(time.Now())
		for _, entry := range entries {
			want := []string(nil)
			if entry.Name == "C2" {
				want = []string{"voltage"}
			}
			if !reflect.DeepEqual(entry.Together.Absent, want) {
				t.Errorf("%s: absent screens %v", entry.Name, entry.Together.Absent)
			}
		}
		// The owner turns that screen off on the main panel: the note goes away.
		main := at.panels[wanted.Main]
		main.with(func() { main.settings["miniScreens"] = float64(1 + 2) })
		pass(12 * time.Minute)
		if entries, _ = f.Snapshot(time.Now()); entries[3].Together.Absent != nil {
			t.Error("the note about the screen is still there")
		}
		if got := at.together(append(wanted.Others, wanted.Main)); got < 540 {
			t.Errorf("one screen only in %d of 600 seconds", got)
		}
	})
}

func TestChangesComeFromTheMainPanelOnly(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		at, list, wanted := sevenPanels(t)
		wanted.Others, wanted.Screens = []string{"Pro"}, false
		alone := maps.Clone(at.panels["C2"].settings)
		startGroup(t, at, list, wanted)
		pass(10 * time.Minute)
		set := func(name string, value float64) {
			at.panels[name].with(func() { at.panels[name].settings["miniRotateSec"] = value })
		}
		set("Pro", 99) // changed on the page of the other panel
		pass(62 * time.Minute)
		if got := at.panels["Pro"].settings["miniRotateSec"]; got != float64(15) {
			t.Errorf("an hour later the panel has its own setting: %v", got)
		}
		set(wanted.Main, 30)
		pass(7 * time.Minute)
		if got := at.panels["Pro"].settings["miniRotateSec"]; got != float64(30) {
			t.Errorf("the change of the main panel did not arrive: %v", got)
		}
		if at.panels["Pro"].turns != 0 {
			t.Error("the screens must stay independent")
		}
		if !reflect.DeepEqual(at.panels["C2"].settings, alone) || at.panels["C2"].changes+at.panels["C2"].turns != 0 {
			t.Error("a panel outside the group was changed")
		}
	})
}
