package panel

import (
	"encoding/json"
	"fmt"
	"time"
)

// Network is what a panel says about its losses of the network since its start.
// Times without a unit are its uptime in seconds.
type Network struct {
	Drops Drops // ESP32 boards
	Link  Link
	Skip  *Skip
	// Journal has the last Wi-Fi events of an Ultra, such as "b3 +12s disc 4".
	// nil: it could not be read.
	Journal []string
}

// Drops are the times without Wi-Fi of an ESP32 board.
type Drops struct {
	Count *int // nil: it could not be read
	Last  []struct{ At, Ms, Reason int64 }
}

// Link tells of the time when Wi-Fi was there, but alert checks got no answer.
type Link struct {
	State string
	Last  struct{ At, Ms, Internet, Home int64 }
}

// Skip is an alert check that had no memory.
type Skip struct{ At, GoodAfterMs int64 }

// NoLosses is what a panel says that has just started: all counters are zero.
func NoLosses() Network { return Network{Drops: Drops{Count: new(int)}, Journal: []string{}} }

// UnmarshalJSON takes over every part on its own, so a strange one does not
// cost the others. A panel leaves out a counter that is zero.
func (n *Network) UnmarshalJSON(raw []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return err
	}
	*n = NoLosses()
	if value, isThere := fields["miniWifiDrops"]; isThere {
		n.Drops = readAddition[Drops](value)
		if count := n.Drops.Count; count == nil || *count < 0 {
			n.Drops = Drops{}
		}
	}
	if value, isThere := fields["wifiLog"]; isThere {
		n.Journal = readAddition[[]string](value)
	}
	n.Link = readAddition[Link](fields["miniLink"])
	n.Skip = readAddition[*Skip](fields["miniAlertSkip"])
	return nil
}

// readAddition reads a value that the Hub can do without. One that is missing
// or has another form gives the empty value.
func readAddition[T any](raw json.RawMessage) T {
	var value, empty T
	if json.Unmarshal(raw, &value) != nil {
		return empty
	}
	return value
}

// KeepKnown takes the counters that could not be read from an older answer, so
// that the next answer is compared with the last known ones.
func (n *Network) KeepKnown(old *Network) {
	if n.Drops.Count == nil {
		n.Drops = old.Drops
	}
	if n.Journal == nil {
		n.Journal = old.Journal
	}
}

// NewDrops gives how many losses the counter has more than in the older
// answer, 0 when one of them is not known.
func (n *Network) NewDrops(old *Network) int {
	if n.Drops.Count == nil || old.Drops.Count == nil {
		return 0
	}
	return *n.Drops.Count - *old.Drops.Count
}

// Loss is one time without Wi-Fi that is over.
type Loss struct {
	At     int64 // the uptime when it began, or -1: not known
	Length time.Duration
	Reason int64 // why the connection ended, 0: not known
	line   int   // of the journal, where it ended
}

const (
	maxLosses = 40    // the firmware sends 4, and a journal has 31 lines
	lastTime  = 65535 // the clock of the journal stops here, after about 18 hours
)

// Losses lists the times without Wi-Fi that the panel remembers, the oldest first.
func (n *Network) Losses() []Loss {
	if len(n.Drops.Last) == 0 {
		return journalLosses(n.Journal)
	}
	var all []Loss
	for _, one := range n.Drops.Last[:min(len(n.Drops.Last), maxLosses)] {
		all = append(all, Loss{At: one.At, Length: time.Duration(one.Ms) * time.Millisecond, Reason: one.Reason})
	}
	return all
}

// journalLosses finds the losses since the last start. One begins with the
// first line after "ip" that speaks of a connection, and ends with the next "ip".
func journalLosses(journal []string) []Loss {
	var all []Loss
	var open *Loss
	isOnline := false
	for i, line := range journal[:min(len(journal), maxLosses)] {
		var boot, at, value int64
		var what string
		if _, err := fmt.Sscanf(line, "b%d +%ds %s %d", &boot, &at, &what, &value); err != nil {
			continue
		}
		switch what {
		case "boot":
			all, open, isOnline = nil, nil, false
		case "disc", "join", "fail", "radio":
			if isOnline {
				open, isOnline = &Loss{At: at}, false
			}
			if open != nil && what == "disc" && open.Reason == 0 {
				open.Reason = value
			}
		case "ip":
			if open != nil {
				open.line = i
				open.Length = time.Duration(at-open.At) * time.Second
				if at >= lastTime {
					open.At, open.Length = -1, 0
				}
				all = append(all, *open)
			}
			open, isOnline = nil, true
		}
	}
	return all
}

// NewUntimed counts the losses without a known time that are not in the older
// answer yet: those that ended after the lines that both journals have.
func (n *Network) NewUntimed(old *Network) int {
	if n.Journal == nil || old.Journal == nil {
		return 0 // one of them could not be read
	}
	same := min(len(old.Journal), len(n.Journal))
	for same > 0 && !endsWith(old.Journal, n.Journal[:same]) {
		same--
	}
	count := 0
	for _, one := range journalLosses(n.Journal) {
		if one.At < 0 && one.line >= same {
			count++
		}
	}
	return count
}

// endsWith says whether the last lines of a journal are these.
func endsWith(journal, lines []string) bool {
	tail := journal[len(journal)-len(lines):]
	for i, line := range lines {
		if tail[i] != line {
			return false
		}
	}
	return true
}
