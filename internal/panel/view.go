package panel

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/config"
)

const (
	dayMinutes = 24 * 60
	outage     = 2 // the kind of a slot: 1 no outage, 2 outage, 3 maybe one

	// planFor is how long a schedule counts after the panel said it: a new one
	// may be in force since. screen.js has the same limit for the page.
	planFor = time.Hour
)

// Slot is a part of the outage schedule: start and end in minutes of the day
// and the kind.
type Slot [3]int

// Weather is the weather now and the forecast.
type Weather struct {
	Place    string  `json:"place"`
	Fresh    bool    `json:"fresh"`
	Temp     int     `json:"temp"` // degrees
	Feels    int     `json:"feels"`
	Humidity int     `json:"humidity"`       // percent
	Wind     *int    `json:"wind,omitempty"` // m/s
	Code     int     `json:"code"`           // the WMO number of the weather
	Days     [][]any `json:"days"`           // date, highest, lowest
}

// View is what a panel knows of the schedule and the weather. The firmware has
// it after 0.6.2. A part without data is left out.
type View struct {
	Read     time.Time `json:"read"`   // when the panel said it
	Minute   int       `json:"minute"` // of the day then; -1: no time yet
	Group    string    `json:"group,omitempty"`
	Today    []Slot    `json:"today,omitempty"`
	Tomorrow []Slot    `json:"tomorrow,omitempty"`
	Weather  *Weather  `json:"weather,omitempty"`
}

// View asks one panel for the schedule and the weather. The panel answers from
// its memory and asks no service for it.
func (c *Client) View(ctx context.Context, target config.Panel) (*View, error) {
	raw, err := c.get(ctx, target, viewPath)
	if err != nil {
		return nil, err
	}
	view := View{Minute: -1}
	if err := json.Unmarshal(raw, &view); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadAnswer, err)
	}
	if view.Minute >= dayMinutes {
		return nil, fmt.Errorf("%w: a wrong minute", ErrBadAnswer)
	}
	for _, slot := range append(view.Today[:len(view.Today):len(view.Today)], view.Tomorrow...) {
		if slot[0] < 0 || slot[0] >= slot[1] || slot[1] > dayMinutes {
			return nil, fmt.Errorf("%w: a wrong schedule", ErrBadAnswer)
		}
	}
	view.Read = time.Now()
	return &view, nil
}

// HasPlan says whether the schedule can be used now: it is not too old and is
// about this day, also when midnight has passed since.
func (v *View) HasPlan(now time.Time) bool {
	age := now.Sub(v.Read)
	if v.Minute < 0 || age > planFor {
		return false
	}
	if v.Minute+int(age/time.Minute) < dayMinutes {
		return v.Today != nil
	}
	return v.Tomorrow != nil
}

// NextOutage gives the next outage of the schedule that begins after now.
func (v *View) NextOutage(now time.Time) (start, end time.Time, isKnown bool) {
	if !v.HasPlan(now) {
		return start, end, false
	}
	// Rounded: the two clocks differ a little, and a minute has sixty seconds.
	midnight := v.Read.Add(-time.Duration(v.Minute) * time.Minute).Round(time.Hour)
	for _, slot := range v.outages() {
		start = midnight.Add(time.Duration(slot[0]) * time.Minute)
		if start.After(now) {
			return start, midnight.Add(time.Duration(slot[1]) * time.Minute), true
		}
	}
	return start, end, false
}

// outages lists the outages of both days in minutes since the midnight of
// today. Parts that follow each other, also over midnight, are one outage.
func (v *View) outages() (all []Slot) {
	for day, slots := range [][]Slot{v.Today, v.Tomorrow} {
		for _, slot := range slots {
			from, to := slot[0]+day*dayMinutes, slot[1]+day*dayMinutes
			switch last := len(all) - 1; {
			case slot[2] != outage:
			case last >= 0 && all[last][1] == from:
				all[last][1] = to
			default:
				all = append(all, Slot{from, to, outage})
			}
		}
	}
	return all
}
