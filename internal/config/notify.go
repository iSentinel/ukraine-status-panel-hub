package config

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
)

// What a message to a phone can be about.
const (
	AboutOffline = "offline" // a panel stops answering or is back
	AboutRestart = "restart" // a panel starts again because of a fault
	AboutUrgent  = "urgent"  // a UPS runs on battery, or is back on mains
	AboutMains   = "mains"   // the panels see the mains go or come back
	AboutPlan    = "plan"    // the schedule has an outage soon
)

// Abouts are all of them; the page and the file use these names.
var Abouts = []string{AboutOffline, AboutRestart, AboutUrgent, AboutMains, AboutPlan}

// chatID is the number of a Telegram chat, or the name of a public channel.
var chatID = regexp.MustCompile(`^(-?[0-9]{1,20}|@[A-Za-z0-9_]{5,32})$`)

// Notify says where messages to the phone go and what they are about. The
// token of the Telegram bot and the ntfy address are secrets, so they stand
// in the environment.
type Notify struct {
	TelegramChat string   `json:"telegramChat,omitempty"` // empty: no Telegram
	Ntfy         bool     `json:"ntfy,omitempty"`
	About        []string `json:"about"` // left out: everything
}

// isUsed says whether a message can reach a phone.
func (n *Notify) isUsed() bool { return n != nil && (n.TelegramChat != "" || n.Ntfy) }

// check looks at the values.
func (n *Notify) check() error {
	if n.TelegramChat != "" && !chatID.MatchString(n.TelegramChat) {
		return errors.New(`"notify": "telegramChat" must be the number of the chat`)
	}
	if n.About == nil {
		n.About = slices.Clone(Abouts)
	}
	for _, about := range n.About {
		if !slices.Contains(Abouts, about) {
			return fmt.Errorf(`"notify": "about" has an unknown word %q`, about)
		}
	}
	return nil
}
