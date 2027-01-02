package share

import (
	"net/url"
	"strings"
	"time"
)

// source is one public address whose answers the Hub shares.
type source struct {
	host, path string        // path: how the paths begin
	fresh      time.Duration // how long an answer may be given to the panels
	// first is the path that a panel reads before the others. They belong
	// together, so none may be older than this one. Such answers are not
	// renewed in advance. "": every answer stands alone.
	first string
}

// sources is the whole list. Alerts must never be on it: a panel asks for them
// itself. To share one more source, add a line here; the firmware decides what
// it asks the Hub for.
var sources = []source{
	{"api.open-meteo.com", "/v1/forecast", 10 * time.Minute, ""},
	{"air-quality-api.open-meteo.com", "/v1/air-quality", 30 * time.Minute, ""},
	{"api.privatbank.ua", "/p24api/pubinfo", 10 * time.Minute, ""},
	{"api.monobank.ua", "/bank/currency", 10 * time.Minute, ""},
	{"bank.gov.ua", "/NBUStatService/v1/statdirectory/exchange", 30 * time.Minute, ""},
	{"raw.githubusercontent.com", "/iSentinel/ukraine-status-panel-mini/rates-data/", 10 * time.Minute, ""},
	// A new schedule comes every 30 s. A panel reads the summary, then its group
	// up to 15 s later, and takes a group that is at most two schedules newer.
	{"svitlopulse.andrewboyko.name", "/api/v1/", 30 * time.Second, "/api/v1/summary"},
	{"raw.githubusercontent.com", "/uapowerguardkit/outage-data-ua/main/data/", 10 * time.Minute, ""},
}

// maxAddress is longer than any address that a panel asks for.
const maxAddress = 512

// find gives the source of an address. The path must be written plainly: one
// with "..", "//" or "%" could lead out of the allowed part.
func find(address *url.URL) (source, bool) {
	plain := address.Path
	if address.User != nil || address.RawPath != "" || strings.Contains(plain, "..") || strings.Contains(plain, "//") || len(address.String()) > maxAddress {
		return source{}, false
	}
	for _, one := range sources {
		isPart := strings.HasSuffix(one.path, "/") && strings.HasPrefix(plain, one.path)
		if address.Host == one.host && (plain == one.path || isPart) {
			return one, true
		}
	}
	return source{}, false
}
