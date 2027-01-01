package panel

import (
	"fmt"
	"time"
)

// Network is what a panel says about its losses of the network since its start.
// Times without a unit are its uptime in seconds.
type Network struct {
	Drops struct { // ESP32 boards
		Count int
		Last  []struct{ At, Ms, Reason int64 }
	} `json:"miniWifiDrops"`
	Link struct { // Wi-Fi was there, but alert checks got no answer
		State string
		Last  struct{ At, Ms, Internet, Home int64 }
	} `json:"miniLink"`
	Skip *struct{ At, GoodAfterMs int64 } `json:"miniAlertSkip"` // no memory for an alert check
	// Journal has the last Wi-Fi events of an Ultra, such as "b3 +12s disc 4".
	Journal []string `json:"wifiLog"`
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
