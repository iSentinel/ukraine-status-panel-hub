package alerts

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// A community next to the front can have an alert for months. Such an alert
// does not make the whole district red, but the district is never called clear
// either: its level is Unknown.
const longAlert = 24 * time.Hour

// reader turns the answer of a service into the levels of the places in it. A
// place or a value that is missing makes the whole answer wrong: it must never
// look like an all-clear.
type reader func(raw []byte, where *places, now time.Time) (map[area]Level, error)

// service is one alert service.
type service struct {
	name, url string
	every     time.Duration // between two requests
	read      reader
	token     string
}

// allServices gives the services to ask. alerts.in.ua needs a personal token.
func allServices(token string) []service {
	all := []service{
		{"siren.pp.ua", "https://siren.pp.ua/api/v3/alerts", 5 * time.Second, readOfficial, ""},
		{"dan.org.ua", "https://alerts-api.dan.org.ua/alerts/active", 10 * time.Second, readOfficial, ""},
	}
	if token != "" {
		// Its limit is 8 to 10 requests a minute for one internet address.
		all = append(all, service{"alerts.in.ua", "https://api.alerts.in.ua/v1/alerts/active.json", 12 * time.Second, readAlertsInUA, token})
	}
	return all
}

// officialPlace is one place in a list of the official UkraineAlarm service.
type officialPlace struct {
	ID     string           `json:"regionId"`
	Type   string           `json:"regionType"`
	Alerts *[]officialAlert `json:"activeAlerts"`
}

type officialAlert struct {
	Type   string                        `json:"type"`
	Since  time.Time                     `json:"lastUpdate"`
	Levels []struct{ AlertLevel string } `json:"activeAlertLevels"`
}

// level gives the highest level of an alert. One without a level counts as red.
func (a officialAlert) level() Level {
	if len(a.Levels) == 0 {
		return Red
	}
	level := Yellow
	for _, one := range a.Levels {
		level = worse(level, levelOf(one.AlertLevel))
	}
	return level
}

// readOfficial reads a list in the form of the official service: the list
// itself, or an object with the list in "regions".
func readOfficial(raw []byte, where *places, now time.Time) (map[area]Level, error) {
	var list []officialPlace
	if err := json.Unmarshal(raw, &list); err != nil {
		var wrapped struct{ Regions []officialPlace }
		if err := json.Unmarshal(raw, &wrapped); err != nil {
			return nil, err
		}
		list = wrapped.Regions
	}
	if list == nil {
		return nil, missing("list")
	}
	levels := map[area]Level{}
	for _, item := range list {
		if item.Alerts == nil || item.Type == "" {
			return nil, missing("activeAlerts or regionType")
		}
		for _, alert := range *item.Alerts {
			if alert.Type == "" {
				return nil, missing("type")
			}
			if alert.Type != "AIR" {
				continue
			}
			place, isKnown := where.byID[item.ID]
			if !isKnown {
				return nil, fmt.Errorf("unknown place %q", item.ID)
			}
			levels[place] = worse(levels[place], shorten(alert.level(), item.Type, alert.Since, now))
		}
	}
	return levels, nil
}

// inUAAlert is one alert in the list of alerts.in.ua.
type inUAAlert struct {
	Kind     string      `json:"alert_type"`
	Type     string      `json:"location_type"`
	Title    string      `json:"location_title"`
	District string      `json:"location_raion"`
	Region   json.Number `json:"location_oblast_uid"` // also as a text
	Level    string      `json:"alert_level"`
	Since    time.Time   `json:"started_at"`
	Finished string      `json:"finished_at"`
}

// readAlertsInUA reads the list of alerts.in.ua: regions by number, districts
// by name. A place whose district is not known counts as the whole region:
// better one alert too many.
func readAlertsInUA(raw []byte, where *places, now time.Time) (map[area]Level, error) {
	var list struct{ Alerts []inUAAlert }
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, err
	}
	if list.Alerts == nil {
		return nil, missing("alerts")
	}
	levels := map[area]Level{}
	for _, alert := range list.Alerts {
		if alert.Kind == "" || alert.Type == "" {
			return nil, missing("alert_type or location_type")
		}
		if alert.Kind != "air_raid" || alert.Finished != "" {
			continue
		}
		place, isKnown := where.byID[crimea(alert.Region.String())]
		if !isKnown {
			return nil, fmt.Errorf("unknown region %q", alert.Region)
		}
		place.district = alert.district()
		if !where.known[place] {
			place.district = ""
		}
		levels[place] = worse(levels[place], shorten(levelOf(alert.Level), alert.Type, alert.Since, now))
	}
	return levels, nil
}

// district gives the district of an alert, or "" for a whole region.
func (a inUAAlert) district() string {
	switch a.Type {
	case "oblast":
		return ""
	case "raion":
		return districtKey(a.Title)
	}
	return districtKey(a.District)
}

// crimea: alerts.in.ua has other numbers for Crimea and Sevastopol.
func crimea(number string) string {
	if number == "29" || number == "30" {
		return "9999"
	}
	return number
}

// levelOf reads the name of a level. An unknown name counts as red.
func levelOf(name string) Level {
	if strings.EqualFold(name, "yellow") {
		return Yellow
	}
	return Red
}

// shorten takes the level from an alert of one community that lasts too long.
// An alert without a time may be new, so it counts in full.
func shorten(level Level, kind string, since, now time.Time) Level {
	isCommunity := strings.EqualFold(kind, "community") || strings.EqualFold(kind, "hromada")
	if isCommunity && !since.IsZero() && now.Sub(since) > longAlert {
		return Unknown
	}
	return level
}

func missing(name string) error { return fmt.Errorf("the answer has no %s", name) }
