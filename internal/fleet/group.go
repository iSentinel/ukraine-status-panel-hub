package fleet

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/config"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/panel"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/together"
)

const (
	readMain   = 5 * time.Minute // between two looks at the settings of the main panel
	readOther  = time.Hour       // of a panel that has them already
	retryOther = 5 * time.Minute // after a failure
)

// Together says how a panel of a group follows its main panel.
type Together struct {
	Main    string   `json:"main"`    // name of the main panel, also for itself
	Reason  string   `json:"reason"`  // why the settings are not the same, or ""
	Refused []string `json:"refused"` // settings that its firmware does not know
	Absent  []string `json:"absent"`  // screens that it could not show with the others
}

// waitingForMain is the reason before the first comparison.
const waitingForMain = "waiting"

// group is one loop: its panels are asked at the same time. A panel without a
// group has a loop of its own.
type group struct {
	members  []int // places in the list of panels, the main panel first
	isShared bool  // whether the others take the settings of the main panel
	screens  bool  // whether all show the same screen

	settings together.Settings // of the main panel, or nothing yet
	isUsable bool              // whether the last request for them went well
	nextMain time.Time         // when they are read again
	others   map[int]*follower

	turnNow  bool      // the screens must begin together, whatever they show
	nextTurn time.Time // no attempt before
	attempts int       // in a row that did not last
}

// follower is what the Hub remembers about a panel that follows.
type follower struct {
	next    time.Time // when its settings are compared again
	sent    bool      // it has just got settings: see what it did not take
	refused []string  // those settings; they are not sent again
	uptime  int64
}

// Join makes groups of panels that work together. Call it before Run.
func (f *Fleet) Join(groups []config.Group) {
	places := map[string]int{}
	for index, target := range f.panels {
		places[target.Name] = index
	}
	for _, wanted := range groups {
		main := places[wanted.Main]
		made := &group{members: []int{main}, isShared: true, screens: wanted.Screens, turnNow: true, others: map[int]*follower{}}
		f.entries[main].Together = &Together{Main: wanted.Main}
		for _, name := range wanted.Others {
			made.members = append(made.members, places[name])
			made.others[places[name]] = &follower{}
			f.entries[places[name]].Together = &Together{Main: wanted.Main, Reason: waitingForMain}
		}
		f.groups = append(f.groups, made)
	}
}

// allLoops gives the groups and a loop for every other panel.
func (f *Fleet) allLoops() []*group {
	loops := f.groups
	for index := range f.panels {
		if f.entries[index].Together == nil {
			loops = append(loops, &group{members: []int{index}})
		}
	}
	return loops
}

// each does something with several panels at the same time and waits.
func each(panels []int, do func(index int)) {
	var all sync.WaitGroup
	for _, index := range panels {
		all.Go(func() { do(index) })
	}
	all.Wait()
}

// calm gives the last answer of a panel when it is new and says that there is
// no alert. During an alert a panel gets no requests that can wait.
func (f *Fleet) calm(index int) (panel.Status, bool) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	entry := f.entries[index]
	if entry.State != Online || entry.Reason != "" || entry.Status.Alert != "clear" || time.Since(*entry.Seen) > calmFor {
		return panel.Status{}, false
	}
	return *entry.Status, true
}

// shareSettings gives the settings of the main panel to the others. It is the
// last step of the loop. While the main panel has an alert, does not answer or
// gives no good settings, the others get nothing, also not what it had before.
func (f *Fleet) shareSettings(ctx context.Context, g *group) {
	if !g.isShared {
		return
	}
	main, now := g.members[0], time.Now()
	if _, isCalm := f.calm(main); !isCalm {
		return
	}
	if !now.Before(g.nextMain) {
		g.nextMain = now.Add(readMain)
		settings, err := f.commonSettings(ctx, main)
		f.setTogether(main, err, nil)
		g.isUsable = err == nil
		if err == nil && !settings.Same(g.settings) {
			g.settings = settings
			f.forget(g)
		}
	}
	if !g.isUsable {
		return
	}
	for _, index := range g.members[1:] {
		f.follow(ctx, g, index)
	}
}

// forget makes the Hub compare all panels of a group again.
func (f *Fleet) forget(g *group) {
	f.clearAbsent(g.members[0])
	for index, other := range g.others {
		*other = follower{uptime: other.uptime}
		f.clearAbsent(index)
	}
}

// follow compares one panel with the main panel and sends what differs.
func (f *Fleet) follow(ctx context.Context, g *group, index int) {
	other, now := g.others[index], time.Now()
	status, isCalm := f.calm(index)
	if !isCalm {
		return
	}
	if status.Uptime < other.uptime { // maybe it has another firmware now
		*other = follower{}
		f.clearAbsent(index)
	}
	other.uptime = status.Uptime
	if now.Before(other.next) {
		return
	}
	other.next = now.Add(retryOther)
	have, err := f.commonSettings(ctx, index)
	if err != nil {
		f.setTogether(index, err, other.refused)
		return
	}
	missing := g.settings.Missing(have, other.refused)
	if other.sent {
		other.sent, other.refused, missing = false, append(other.refused, missing.Names()...), nil
	}
	if len(missing) == 0 {
		other.next = now.Add(readOther)
		f.setTogether(index, nil, other.refused)
		return
	}
	f.sendMissing(ctx, g, index, missing)
}

// sendMissing changes the settings of a panel that follows. Reading them took
// time, so an alert may have begun there or on the main panel: when one of the
// two answers is old by now, the settings wait for the next poll.
func (f *Fleet) sendMissing(ctx context.Context, g *group, index int, missing together.Settings) {
	other := g.others[index]
	_, isMainCalm := f.calm(g.members[0])
	_, isCalm := f.calm(index)
	if !isMainCalm || !isCalm {
		other.next = time.Time{}
		return
	}
	body, err := missing.Body()
	if err == nil {
		err = f.client.Change(ctx, f.panels[index], body)
	}
	if err != nil {
		f.setTogether(index, err, other.refused)
		return
	}
	slog.Info("settings sent", "panel", f.panels[index].Name, "settings", missing.Names())
	other.sent, other.next, g.turnNow = true, time.Time{}, true
}

// commonSettings reads the settings that the panels of a group share.
func (f *Fleet) commonSettings(ctx context.Context, index int) (together.Settings, error) {
	export, err := f.client.Settings(ctx, f.panels[index])
	if err != nil {
		return nil, err
	}
	return together.Read(export)
}

// setTogether notes for the page how the comparison went.
func (f *Fleet) setTogether(index int, err error, refused []string) {
	reason := ""
	if err != nil {
		reason = settingsReason(err)
		slog.Debug("settings not shared", "panel", f.panels[index].Name, "error", err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	next := *f.entries[index].Together
	next.Reason, next.Refused = reason, refused
	f.entries[index].Together = &next
}
