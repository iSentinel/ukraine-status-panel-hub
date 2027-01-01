// Package web serves the page of the Hub and the data behind it.
//
// The panels read public data under /load/ (package share). Two addresses take
// something: /api/values/NAME, where a program with the
// right key can send values, and /api/setup, where the owner changes the setup
// of the Hub (setup.go).
package web

import (
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/alerts"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/calendar"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/copies"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/fleet"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/health"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/history"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/share"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/stats"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/values"
)

//go:embed static
var files embed.FS

// homeSuffixes are the endings that home routers give to network names.
var homeSuffixes = []string{
	".local", ".lan", ".home", ".home.arpa", ".internal", ".localdomain", ".fritz.box",
}

// Fleet is the source of the data. fleet.Fleet is the real one.
type Fleet interface {
	Snapshot(now time.Time) ([]fleet.Entry, []fleet.Event)
}

// Board is the source and the place of the values. values.Board is the real one.
type Board interface {
	Snapshot(now time.Time) []values.Source
	Put(name string, screen values.Screen, now time.Time) error
}

// Calendars is the source of the calendars. calendar.Board is the real one.
type Calendars interface {
	Snapshot(now time.Time) []calendar.Calendar
}

// History is the source of the graphs. history.Store is the real one.
type History interface {
	Read(panel string, days int, now time.Time) ([]history.Point, int64)
	Incidents(since time.Time) []health.Incident
}

// Statistics is the source of the days. stats.Store is the real one.
type Statistics interface {
	Read(panel string, now time.Time) ([]stats.Day, string)
}

// Copies is the source of the saved settings. copies.Store is the real one.
type Copies interface {
	List(panel string) ([]copies.Copy, error)
	Read(panel, id string) ([]byte, error)
}

// Options are the settings of the web part.
type Options struct {
	Version  string
	Password string          // of the page; empty: open to the home network
	Key      string          // for /api/values; empty: nobody can send
	Senders  map[string]bool // sources whose values come over /api/values
	Copies   Copies          // nil: the Hub keeps no copies of the settings
	Editor   Editor          // nil: the page cannot change the setup
	Finder   Finder          // together with Editor
	Phone    Phone           // together with Editor

	Statistics Statistics
	Restorer   Restorer // together with Copies
	Alerts     Alerts   // nil: the Hub has no alert server
	Connect    Connect  // together with Editor
	Shared     Shared   // nil: the Hub loads nothing for the panels
}

// answer is the reply of /api/panels.
type answer struct {
	Version   string              `json:"version"` // of the Hub
	Now       time.Time           `json:"now"`     // the clock of the Hub
	Panels    []fleet.Entry       `json:"panels"`
	Events    []fleet.Event       `json:"events"` // the oldest first
	Sources   []values.Source     `json:"sources"`
	Calendars []calendar.Calendar `json:"calendars"`
	Copies    bool                `json:"copies"` // whether /api/settings is there
	Setup     bool                `json:"setup"`  // whether /api/setup is there
	Alerts    *alerts.State       `json:"alerts"` // the alert server, or nothing
	Shared    []share.State       `json:"shared"` // the data for the panels, or nothing
}

// Handler returns the whole web part. The password protects the page (any
// login name), the key protects the address for values.
func Handler(source Fleet, board Board, calendars Calendars, past History, options Options) http.Handler {
	static, err := fs.Sub(files, "static")
	if err != nil {
		panic(err) // the folder is a part of the program
	}
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(static))
	mux.HandleFunc("GET /api/panels", func(w http.ResponseWriter, _ *http.Request) {
		now := time.Now()
		panels, events := source.Snapshot(now)
		send(w, answer{options.Version, now, panels, events, board.Snapshot(now), calendars.Snapshot(now), options.Copies != nil, options.Editor != nil, alertState(options.Alerts, now), sharedState(options.Shared, now)})
	})
	mux.HandleFunc("GET /api/history", graphs(past))
	mux.HandleFunc("GET /api/network", incidents(past))
	mux.HandleFunc("GET /api/statistics", days(options.Statistics))
	if options.Copies != nil {
		mux.HandleFunc("GET /api/settings", listCopies(options.Copies))
		mux.HandleFunc("GET /api/settings/{id}", giveCopy(options.Copies))
		mux.Handle("POST /api/settings/{id}/restore", http.NewCrossOriginProtection().Handler(restoreCopy(options.Restorer)))
	}
	if options.Editor != nil {
		addSetup(mux, options.Editor, options.Finder)
		addPhone(mux, options.Phone)
		mux.Handle("POST /api/connect", http.NewCrossOriginProtection().Handler(connectPanels(options.Connect)))
	}
	all := http.NewServeMux()
	all.Handle("/", guard(mux, options.Password))
	all.Handle("POST /api/values/{name}", receive(board, options))
	if options.Shared != nil {
		// Public data without the password: a panel does not know it.
		all.Handle("GET "+share.Path, options.Shared)
	}
	return withHeaders(all)
}

// send writes a reply as JSON.
func send(w http.ResponseWriter, reply any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(reply); err != nil {
		slog.Debug("the reply was not sent", "error", err)
	}
}

// days answers /api/statistics?panel=NAME with every day that is kept.
func days(all Statistics) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		days, today := all.Read(r.FormValue("panel"), time.Now())
		send(w, map[string]any{"today": today, "days": days})
	}
}

// daysOf reads "days", from 1 to 30. It answers itself when that is wrong.
func daysOf(w http.ResponseWriter, r *http.Request) (int, bool) {
	days, err := strconv.Atoi(r.FormValue("days"))
	if err != nil || days < 1 || days > 30 {
		http.Error(w, `"days" must be 1 to 30.`, http.StatusBadRequest)
		return 0, false
	}
	return days, true
}

// incidents answers /api/network?days=1: what went wrong with the network of
// all panels, the newest first.
func incidents(past History) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if days, isGood := daysOf(w, r); isGood {
			send(w, map[string]any{"incidents": health.Explain(past.Incidents(time.Now().AddDate(0, 0, -days)))})
		}
	}
}

// graphs answers /api/history?panel=NAME&days=1, for 1 to 30 days.
func graphs(past History) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		days, isGood := daysOf(w, r)
		if !isGood {
			return
		}
		points, step := past.Read(r.FormValue("panel"), days, time.Now())
		send(w, map[string]any{"step": step, "points": points})
	}
}

// listCopies answers /api/settings?panel=NAME, the newest copy first.
func listCopies(saved Copies) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		all, err := saved.List(r.FormValue("panel"))
		if err != nil {
			slog.Error("the copies of the settings were not read", "error", err)
			http.Error(w, "The copies cannot be read.", http.StatusInternalServerError)
			return
		}
		send(w, all)
	}
}

// giveCopy answers /api/settings/ID?panel=NAME with a file that the page of a
// panel can import.
func giveCopy(saved Copies) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		text, err := saved.Read(r.FormValue("panel"), id)
		if errors.Is(err, os.ErrNotExist) {
			http.Error(w, "There is no such copy.", http.StatusNotFound)
			return
		}
		if err != nil {
			slog.Error("a copy of the settings was not read", "error", err)
			http.Error(w, "The copy cannot be read.", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Disposition", "attachment; filename=usp-mini-settings-"+id+".json")
		if _, err := w.Write(text); err != nil {
			slog.Debug("the copy was not sent", "error", err)
		}
	}
}

// receive takes values from a program: the same text as for /api/widgets of
// a panel, with the header "Authorization: Bearer KEY".
func receive(board Board, options Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key, isKey := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if options.Key == "" || !isKey || !samePassword(key, options.Key) {
			http.Error(w, "The key is missing or wrong.", http.StatusUnauthorized)
			return
		}
		name := r.PathValue("name")
		if !options.Senders[name] {
			http.Error(w, "There is no source of the type values with this name.", http.StatusNotFound)
			return
		}
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, values.MaxBytes))
		if err != nil {
			http.Error(w, fmt.Sprintf("At most %d bytes.", values.MaxBytes), http.StatusRequestEntityTooLarge)
			return
		}
		screen, err := values.Parse(raw)
		if err == nil {
			err = board.Put(name, screen, time.Now())
		}
		if err != nil {
			http.Error(w, "Wrong values: "+err.Error(), http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// withHeaders forbids the browser to load anything from other addresses, to
// show the page inside another one, and to keep old data.
func withHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'")
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("Referrer-Policy", "no-referrer")
		header.Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// guard lets a request pass with the right password. Without a password it
// checks the address instead: a foreign web page can point its own name at
// the Hub and read the answers through the browser of a visitor, but it
// cannot use a home address for that.
func guard(next http.Handler, password string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if password == "" {
			if !homeAddress(r.Host) {
				http.Error(w, "Open the Hub by its IP address or home network name.", http.StatusForbidden)
				return
			}
		} else if _, given, _ := r.BasicAuth(); !samePassword(given, password) {
			w.Header().Set("WWW-Authenticate", `Basic realm="USP Hub", charset="UTF-8"`)
			http.Error(w, "The password of the Hub is needed.", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// samePassword compares in a time that does not depend on the texts.
func samePassword(given, want string) bool {
	a, b := sha256.Sum256([]byte(given)), sha256.Sum256([]byte(want))
	return subtle.ConstantTimeCompare(a[:], b[:]) == 1
}

// homeAddress tells whether the address in the browser is an IP address or a
// name that exists only in a home network.
func homeAddress(host string) bool {
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	host = strings.ToLower(strings.Trim(host, "[]"))
	if _, err := netip.ParseAddr(host); err == nil {
		return true
	}
	if host != "" && !strings.Contains(host, ".") {
		return true // a name without dots is never on the internet
	}
	for _, suffix := range homeSuffixes {
		if strings.HasSuffix(host, suffix) {
			return true
		}
	}
	return false
}
