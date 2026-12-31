// Package web serves the page of the Hub and the data behind it.
//
// Everything here only reads: there is no address that changes something.
package web

import (
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/fleet"
)

//go:embed static
var files embed.FS

// homeSuffixes are the endings that home routers give to network names.
var homeSuffixes = []string{
	".local", ".lan", ".home", ".home.arpa", ".internal", ".localdomain", ".fritz.box",
}

// Fleet is the source of the data. fleet.Fleet is the real one.
type Fleet interface {
	Snapshot() ([]fleet.Entry, []fleet.Event)
}

// answer is the reply of /api/panels.
type answer struct {
	Version string        `json:"version"` // of the Hub
	Now     time.Time     `json:"now"`     // the clock of the Hub
	Panels  []fleet.Entry `json:"panels"`
	Events  []fleet.Event `json:"events"` // the oldest first
}

// Handler returns the whole web part. password protects the page (any login
// name); when it is empty, the page is open to the home network.
func Handler(source Fleet, version, password string) http.Handler {
	static, err := fs.Sub(files, "static")
	if err != nil {
		panic(err) // the folder is a part of the program
	}
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(static))
	mux.HandleFunc("GET /api/panels", func(w http.ResponseWriter, _ *http.Request) {
		panels, events := source.Snapshot()
		w.Header().Set("Content-Type", "application/json")
		reply := answer{version, time.Now(), panels, events}
		if err := json.NewEncoder(w).Encode(reply); err != nil {
			slog.Debug("the reply was not sent", "error", err)
		}
	})
	return withHeaders(guard(mux, password))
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
