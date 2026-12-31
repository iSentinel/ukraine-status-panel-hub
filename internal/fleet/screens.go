package fleet

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/panel"
)

const (
	// maxPause is the longest time between two attempts to bring panels to one
	// screen that differ again and again.
	maxPause = 10 * time.Minute
	// lookAfter is when a panel is asked whether it shows the wanted screen. A
	// panel shows every screen for at least five seconds.
	lookAfter = 2 * time.Second
)

// isCommon says whether a screen can be shown on all panels: an alert or a
// timer belongs to one of them.
func isCommon(screen string) bool { return screen != "" && screen != "alert" && screen != "timer" }

// turnTogether makes all panels of a group begin the same screen now when
// their answers of this minute differ. After that they change the screens by
// themselves: they have the same settings, and only their clocks drift apart.
func (f *Fleet) turnTogether(ctx context.Context, g *group) {
	main, isCalm := f.calm(g.members[0])
	if !g.screens || !isCalm || !isCommon(main.Screen) {
		return
	}
	ready, isSame := f.readyFor(g, main.Screen)
	now := time.Now()
	if isSame && !g.turnNow {
		g.attempts, g.nextTurn = 0, time.Time{}
		return
	}
	if len(ready) < 2 || !g.turnNow && now.Before(g.nextTurn) {
		return
	}
	g.turnNow = false
	g.nextTurn = now.Add(min(time.Duration(g.attempts)*Interval, maxPause))
	g.attempts++
	each(ready, func(index int) { f.turn(ctx, index, main.Screen) })
}

// readyFor lists the panels that can show a screen now and says whether all of
// them show it already.
func (f *Fleet) readyFor(g *group, screen string) (ready []int, isSame bool) {
	isSame = true
	for _, index := range g.members {
		status, isCalm := f.calm(index)
		if !isCalm || !isCommon(status.Screen) || slices.Contains(f.absentScreens(index), screen) {
			continue
		}
		ready = append(ready, index)
		isSame = isSame && status.Screen == screen
	}
	return ready, isSame
}

// turn shows a screen on one panel and looks whether it has appeared. Panels of
// different models do not have the same screens, and a panel says "ok" also
// when the wanted one is not in its firmware.
func (f *Fleet) turn(ctx context.Context, index int, screen string) {
	target := f.panels[index]
	err := f.client.Turn(ctx, target, screen)
	if errors.Is(err, panel.ErrRefused) {
		f.addAbsent(index, screen)
		return
	}
	if err != nil {
		slog.Debug("the screen was not changed", "panel", target.Name, "error", err)
		return
	}
	select {
	case <-ctx.Done():
		return
	case <-time.After(lookAfter):
	}
	status, err := f.client.Read(ctx, target)
	if err == nil && status.Alert == "clear" && isCommon(status.Screen) && status.Screen != screen {
		f.addAbsent(index, screen)
	}
}

// absentScreens lists the screens that a panel of a group could not show.
func (f *Fleet) absentScreens(index int) []string {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.entries[index].Together.Absent
}

// addAbsent notes for the page that a panel could not show a screen.
func (f *Fleet) addAbsent(index int, screen string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	next := *f.entries[index].Together
	// A new list: the page may be reading the old one.
	next.Absent = append(slices.Clone(next.Absent), screen)
	f.entries[index].Together = &next
}

// clearAbsent forgets those screens, because the settings or the firmware of
// the panel may be different now.
func (f *Fleet) clearAbsent(index int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	next := *f.entries[index].Together
	next.Absent = nil
	f.entries[index].Together = &next
}
