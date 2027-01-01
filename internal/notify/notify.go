// Package notify sends messages to a phone, through a Telegram bot or ntfy:
// a panel does not answer, a UPS runs on battery, the mains are gone.
//
// It never sends air alerts. The Hub sees them up to a minute late, and a
// message can take longer still; there are other programs for that.
package notify

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/config"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/fleet"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/panel"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/values"
)

const (
	gather   = 20 * time.Second // news of this time go into one message
	look     = 10 * time.Second // between two looks at the values
	planned  = 30 * time.Minute // before an outage of the schedule
	maxLines = 20               // in one message
	maxHour  = 20               // messages in an hour
	maxWait  = 100              // lines that wait while the internet is away
)

// pauses are the waits before the next attempts to send a message.
var pauses = []time.Duration{10 * time.Second, time.Minute, 5 * time.Minute, 15 * time.Minute, 30 * time.Minute}

// Secrets are what the senders need.
type Secrets struct {
	Token   string // of the Telegram bot
	Address string // of the ntfy topic
}

// Notifier turns what happens into messages.
type Notifier struct {
	about  []string
	words  texts
	zone   *time.Location
	token  string
	server string // of Telegram
	boxes  []*box
	home   string          // what is known about the mains; "" before the first answer
	urgent map[string]bool // sources: whether they are urgent
	outage time.Time       // the last one of the schedule that was told
}

// New prepares the senders. Without any the notifier does nothing.
func New(settings config.Notify, language string, zone *time.Location, secrets Secrets) (*Notifier, error) {
	n := &Notifier{about: settings.About, words: words[language], zone: zone, token: secrets.Token,
		server: telegramServer, urgent: map[string]bool{}}
	if settings.TelegramChat != "" {
		if err := checkToken(secrets.Token); err != nil {
			return nil, fmt.Errorf("USP_HUB_TELEGRAM_TOKEN: %w", err)
		}
		n.add(telegram{n.server, secrets.Token, settings.TelegramChat})
	}
	if settings.Ntfy {
		if err := checkAddress(secrets.Address); err != nil {
			return nil, fmt.Errorf("USP_HUB_NTFY: %w", err)
		}
		n.add(ntfy{secrets.Address})
	}
	return n, nil
}

func (n *Notifier) add(to sender) {
	n.boxes = append(n.boxes, &box{to: to, words: n.words, lines: make(chan string, maxWait)})
}

// Event takes what happened to a panel. It never waits.
func (n *Notifier) Event(event fleet.Event) {
	switch event.Kind {
	case fleet.WentOffline:
		why, isKnown := n.words.lost[event.Detail]
		if !isKnown {
			why = n.words.lost["no-answer"]
		}
		n.tell(config.AboutOffline, event.Panel+": "+why)
	case fleet.CameBack:
		n.tell(config.AboutOffline, fmt.Sprintf(n.words.online, event.Panel))
	case fleet.Restarted:
		if why, isFault := n.words.faults[event.Detail]; isFault {
			n.tell(config.AboutRestart, fmt.Sprintf(n.words.restart, event.Panel, why))
		}
	}
}

// tell sends a line when the owner wants to know about this.
func (n *Notifier) tell(about, line string) {
	if slices.Contains(n.about, about) {
		n.Tell(line)
	}
}

// Tell puts a line into all boxes. It never waits. The line begins with the
// time: the message may come much later, when the internet was away.
func (n *Notifier) Tell(line string) {
	line = n.clock(time.Now()) + " " + line
	for _, one := range n.boxes {
		select {
		case one.lines <- line:
		default:
			slog.Warn("a message was dropped: too many are waiting", "to", one.to.name())
		}
	}
}

// Run watches the panels and the sources and delivers until ctx ends.
func (n *Notifier) Run(ctx context.Context, panels func(time.Time) ([]fleet.Entry, []fleet.Event), sources func(time.Time) []values.Source) {
	if len(n.boxes) == 0 {
		return
	}
	var all sync.WaitGroup
	for _, one := range n.boxes {
		all.Go(func() { one.deliver(ctx) })
	}
	ticker := time.NewTicker(look)
	defer ticker.Stop()
	for ctx.Err() == nil {
		entries, _ := panels(time.Now())
		n.lookAtMains(entries)
		n.lookAtPlan(entries, time.Now())
		n.lookAtSources(sources(time.Now()))
		select {
		case <-ctx.Done():
		case <-ticker.C:
		}
	}
	all.Wait()
}

// lookAtMains tells when the mains go or come back. All panels that watch them
// must say the same: they learn of it some seconds apart.
func (n *Notifier) lookAtMains(entries []fleet.Entry) {
	var now string
	for _, entry := range entries {
		if entry.State != fleet.Online || entry.Reason != "" {
			continue
		}
		seen := entry.Status.Mains
		if seen != panel.MainsOn && seen != panel.MainsOff {
			continue
		}
		if now != "" && now != seen {
			return
		}
		now = seen
	}
	if now == "" || now == n.home {
		return
	}
	if n.home != "" { // the first answer after a start is no news
		n.tell(config.AboutMains, map[string]string{panel.MainsOn: n.words.mainsOn, panel.MainsOff: n.words.mainsOff}[now])
	}
	n.home = now
}

// lookAtPlan tells of an outage that the schedule has soon. The first panel
// with a schedule that is not too old speaks for the home.
func (n *Notifier) lookAtPlan(entries []fleet.Entry, now time.Time) {
	for _, entry := range entries {
		if entry.State != fleet.Online || !entry.Status.HasPlan() || entry.View == nil || !entry.View.HasPlan(now) {
			continue
		}
		start, end, isKnown := entry.View.NextOutage(now)
		if isKnown && start.Sub(now) <= planned && !now.Before(n.outage) {
			n.outage = start
			n.tell(config.AboutPlan, fmt.Sprintf(n.words.plan, n.clock(start), n.clock(end)))
		}
		return
	}
}

// clock writes a time of the day at home.
func (n *Notifier) clock(at time.Time) string {
	return at.In(n.zone).Format("15:04")
}

// lookAtSources tells when a source becomes urgent, such as a UPS on battery,
// and when that is over. Old values say nothing about now.
func (n *Notifier) lookAtSources(all []values.Source) {
	for _, source := range all {
		if source.Screen == nil || !source.Fresh {
			continue
		}
		before, isKnown := n.urgent[source.Name]
		n.urgent[source.Name] = source.Screen.Urgent
		if isKnown && before != source.Screen.Urgent {
			n.tell(config.AboutUrgent, source.Screen.Title+": "+source.Screen.Status)
		}
	}
}

// Test sends one message now and says whether it has arrived everywhere.
func (n *Notifier) Test(ctx context.Context) error {
	if len(n.boxes) == 0 {
		return errors.New("nothing is set up yet")
	}
	failures := make([]error, len(n.boxes))
	var all sync.WaitGroup
	for i, one := range n.boxes {
		all.Go(func() {
			if err := one.to.send(ctx, "USP Hub: "+n.words.test); err != nil {
				failures[i] = fmt.Errorf("%s: %w", one.to.name(), err)
			}
		})
	}
	all.Wait()
	return errors.Join(failures...)
}

// Chats lists who has written to the bot. An empty token means the saved one.
func (n *Notifier) Chats(ctx context.Context, token string) ([]Chat, error) {
	if token == "" {
		token = n.token
	}
	if err := checkToken(token); err != nil {
		return nil, err
	}
	return chats(ctx, n.server, token)
}

// box delivers the lines for one sender.
type box struct {
	to    sender
	words texts
	lines chan string
	sent  []time.Time // messages of the last hour
}

// deliver joins the lines of some seconds and sends them, one message at a time.
func (b *box) deliver(ctx context.Context) {
	for {
		var lines []string
		select {
		case <-ctx.Done():
			return
		case first := <-b.lines:
			lines = append(lines, first)
		}
		if !wait(ctx, gather) {
			return
		}
		for len(b.lines) > 0 {
			lines = append(lines, <-b.lines)
		}
		if text := b.text(lines, time.Now()); text != "" {
			b.send(ctx, text)
		}
	}
}

// text makes a message, or nothing when there were too many in this hour.
func (b *box) text(lines []string, now time.Time) string {
	b.sent = slices.DeleteFunc(b.sent, func(at time.Time) bool { return now.Sub(at) >= time.Hour })
	if len(b.sent) >= maxHour {
		return ""
	}
	b.sent = append(b.sent, now)
	if more := len(lines) - maxLines; more > 0 {
		lines = append(lines[:maxLines:maxLines], fmt.Sprintf(b.words.more, more))
	}
	if len(b.sent) == maxHour {
		lines = append(lines, b.words.tooMany)
	}
	return strings.Join(lines, "\n")
}

// send tries again after longer and longer pauses, for example until the
// router is back. A refusal, such as a wrong token, is final.
func (b *box) send(ctx context.Context, text string) {
	for attempt := 0; ; attempt++ {
		err := b.to.send(ctx, text)
		if err == nil || ctx.Err() != nil {
			return
		}
		slog.Warn("a message was not sent", "to", b.to.name(), "error", err)
		if errors.Is(err, errRefused) || attempt == len(pauses) || !wait(ctx, pauses[attempt]) {
			return
		}
	}
}

// wait says false when ctx ends first.
func wait(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}
