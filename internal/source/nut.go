package source

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"math"
	"net"
	"strconv"
	"strings"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/config"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/values"
)

const (
	maxNUTAnswer = 64 * 1024 // bytes; a UPS reports far less
	lowCharge    = 30.0      // percent: below it the charge is yellow
	highLoad     = 80.0      // percent: above it the load is yellow
)

// nut reads a UPS from the server program of NUT (Network UPS Tools).
type nut struct {
	config.Source
	words texts
}

// Read asks for all values of the UPS once.
func (n nut) Read(ctx context.Context) (values.Screen, error) {
	var dialer net.Dialer
	connection, err := dialer.DialContext(ctx, "tcp", n.Address)
	if err != nil {
		return values.Screen{}, err
	}
	defer connection.Close()
	if end, ok := ctx.Deadline(); ok {
		if err := connection.SetDeadline(end); err != nil {
			return values.Screen{}, err
		}
	}
	if _, err := fmt.Fprintf(connection, "LIST VAR %s\n", n.UPS); err != nil {
		return values.Screen{}, err
	}
	found, err := parseNUT(io.LimitReader(connection, maxNUTAnswer))
	if err != nil {
		return values.Screen{}, err
	}
	return n.screen(found), nil
}

// parseNUT reads the lines `VAR ups name "value"` up to the line `END ...`.
func parseNUT(answer io.Reader) (map[string]string, error) {
	found := map[string]string{}
	lines := bufio.NewScanner(answer)
	for lines.Scan() {
		line := lines.Text()
		switch {
		case strings.HasPrefix(line, "ERR "):
			return nil, fmt.Errorf("the UPS server answered %.80q", line)
		case strings.HasPrefix(line, "END LIST VAR "):
			return found, nil
		case strings.HasPrefix(line, "VAR "):
			if parts := strings.SplitN(line, " ", 4); len(parts) == 4 {
				found[parts[2]] = strings.Trim(parts[3], `"`)
			}
		}
	}
	if err := lines.Err(); err != nil {
		return nil, err
	}
	return nil, io.ErrUnexpectedEOF // cut off: do not show a part as the whole
}

// screen draws the UPS as a battery.
func (n nut) screen(found map[string]string) values.Screen {
	charge := percentItem(n.words.charge, number(found, "battery.charge", 100))
	charge.Low = new(lowCharge)
	load := percentItem(n.words.load, number(found, "ups.load", 999))
	load.High = new(highLoad)
	left := values.Item{Name: n.words.left, Unit: n.words.hours}
	if seconds := number(found, "battery.runtime", 1e7); seconds != nil {
		minutes := int(*seconds) / 60
		left.Value = fmt.Sprintf("%d:%02d", minutes/60, minutes%60)
	}
	screen := values.Screen{Title: n.Title, TTL: freshFor, Keep: keepFor,
		Layout: "battery", Items: []values.Item{charge, load, left}}
	for _, flag := range strings.Fields(found["ups.status"]) {
		switch flag {
		case "OB":
			screen.Status, screen.Urgent = n.words.onBattery, true
		case "OL":
			screen.Status = n.words.onMains
		}
	}
	return screen
}

// number returns a value from 0 to high, or nil when it is missing or wrong.
func number(found map[string]string, name string, high float64) *float64 {
	value, err := strconv.ParseFloat(found[name], 64)
	if err != nil || math.IsNaN(value) || value < 0 || value > high {
		return nil
	}
	return &value
}
