package config

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

const (
	maxCalendars  = 8
	usualRemind   = 30          // minutes before an event
	maxRemind     = 7 * 24 * 60 // the longest that a panel takes: a week
	usualTimezone = "Europe/Kyiv"
)

// Calendar is one calendar. Its link is a secret, so it stands in the
// environment and not in the file.
type Calendar struct {
	Panels []string `json:"panels"` // names of the panels that show it
	Remind *int     `json:"remind"` // minutes before an event; -1: no reminder
}

// LinkVariable is the name of the environment variable with the link of a
// calendar: USP_HUB_CALENDAR_MY_WORK for "my-work".
func LinkVariable(name string) string {
	return "USP_HUB_CALENDAR_" + strings.ToUpper(strings.ReplaceAll(name, "-", "_"))
}

// checkCalendars checks the calendars and fills in the usual values.
func checkCalendars(file *File) error {
	if file.Timezone == "" {
		file.Timezone = usualTimezone
	}
	if _, err := time.LoadLocation(file.Timezone); err != nil || file.Timezone == "Local" {
		return errors.New(`"timezone" must be a name such as Europe/Kyiv`)
	}
	if len(file.Calendars) > maxCalendars {
		return fmt.Errorf("more than %d calendars", maxCalendars)
	}
	for name, calendar := range file.Calendars {
		if !sourceName.MatchString(name) {
			return fmt.Errorf("calendar %q: use only small letters, digits and -", name)
		}
		if calendar.Remind == nil {
			calendar.Remind = new(usualRemind)
		}
		if *calendar.Remind < -1 || *calendar.Remind > maxRemind {
			return fmt.Errorf(`calendar %q: "remind" must be -1 to %d minutes`, name, maxRemind)
		}
		if len(calendar.Panels) == 0 {
			return fmt.Errorf(`calendar %q: "panels" must name at least one panel`, name)
		}
		for _, panel := range calendar.Panels {
			if !file.hasPanel(panel) {
				return fmt.Errorf("calendar %q: there is no panel %q", name, panel)
			}
		}
		file.Calendars[name] = calendar
	}
	return nil
}

// hasPanel says whether the file has a panel with this name.
func (f *File) hasPanel(name string) bool {
	return slices.ContainsFunc(f.Panels, func(panel Panel) bool { return panel.Name == name })
}
