package health

import (
	"slices"
	"time"
)

// Explained is an incident with its likely cause: a guess from the facts of
// all panels, "" when they point to nothing.
type Explained struct {
	Incident
	Cause string `json:"cause,omitempty"`
}

const (
	// nearby is how far apart things may be that belong together.
	nearby = time.Minute
	// weakSignal is the limit that the panel's own screen has too, in dBm.
	weakSignal = -80
)

// wifiCauses are the codes of Wi-Fi that say something to an owner.
var wifiCauses = map[int64]string{
	201: "not-found",
	2:   "login", 15: "login", 202: "login", 204: "login",
	4: "router", 200: "router", 203: "router",
}

// Explain sorts the incidents, the newest first, and adds the likely causes.
func Explain(all []Incident) []Explained {
	all = slices.Clone(all)
	slices.SortStableFunc(all, func(a, b Incident) int { return b.Time.Compare(a.Time) })
	explained := make([]Explained, len(all))
	for i, one := range all {
		explained[i] = Explained{one, causeOf(&one, all)}
	}
	return explained
}

// causeOf gives the likely cause of one incident.
func causeOf(one *Incident, all []Incident) string {
	isAlone := !slices.ContainsFunc(all, func(other Incident) bool {
		return other.Panel != one.Panel && isLost(&other) && overlap(one, &other)
	})
	switch {
	case one.Kind == Checks:
		return one.Detail
	case !isLost(one):
		return ""
	case !isAlone:
		return "many"
	case one.Kind == Silent:
		for _, kind := range []Kind{Restart, Wifi} {
			if slices.ContainsFunc(all, func(other Incident) bool {
				return other.Panel == one.Panel && other.Kind == kind && overlap(one, &other)
			}) {
				return string(kind)
			}
		}
		return ""
	case wifiCauses[one.Reason] != "":
		return wifiCauses[one.Reason]
	case one.Signal < weakSignal:
		return "weak"
	}
	return ""
}

// isLost says whether the panel was not in the network, at a known time. A
// panel that answers with an error was there.
func isLost(one *Incident) bool {
	return one.Count == 0 && (one.Kind == Wifi || one.Kind == Silent && one.Detail == "no-answer")
}

// overlap says whether two incidents were at about the same time.
func overlap(a, b *Incident) bool {
	return b.Count == 0 && a.Time.Add(-nearby).Before(b.end()) && b.Time.Add(-nearby).Before(a.end())
}
