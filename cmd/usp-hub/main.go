// USP Hub: one page with the state of all your USP Mini panels.
//
// The Hub runs on a computer at home, asks every panel for its state once a
// minute and shows the answers on a web page. When its file says so, it also
// reads a UPS or a Proxmox server and shows their values on the panels, and
// sends them the next events of your calendars. The panels work the same
// without it.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"syscall"
	"time"
	_ "time/tzdata" // time zones for systems without them, such as routers

	"github.com/iSentinel/ukraine-status-panel-hub/internal/calendar"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/config"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/copies"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/fleet"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/history"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/panel"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/source"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/values"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/web"
)

// version is set by the build: -ldflags "-X main.version=1.2.3".
var version = "dev"

const help = `USP Hub shows the state of all your USP Mini panels on one page.

It asks every panel once a minute. It can also show values of a UPS, of a
Proxmox server or of your own programs on the panels and send them the next
events of your calendars, and keep copies of their settings. It changes
settings only on panels that you let work together ("groups" in the file).

Usage:
  usp-hub [options]

Example:
  usp-hub -panels panels.json -listen :8080
  Then open http://ADDRESS-OF-THIS-COMPUTER:8080

Options:
`

const helpEnd = `
Passwords are read from the environment, never from the file:
  USP_PANEL_PASSWORD  the web password of the panels, when they have one
  USP_HUB_PASSWORD    the password of the Hub page. Needed when
                      USP_PANEL_PASSWORD is set and for copies of the
                      settings; the login name can be anything
  PROXMOX_TOKEN       user@realm!name=secret, for a source of the type proxmox
  USP_HUB_VALUES_KEY  the key for programs that send values to the Hub, at
                      least 16 characters; for sources of the type values
  USP_HUB_CALENDAR_NAME  the secret link of the calendar "name" (ICS)

More: docs/INSTALL_EN.md
`

// options are the values from the command line and the environment.
type options struct {
	panels, listen, data       string
	debug, showVersion         bool
	panelPassword, hubPassword string
	proxmoxToken, valuesKey    string
}

// minKey is the shortest key for sending values, in characters.
const minKey = 16

// readOptions reads the command line and the environment.
func readOptions() options {
	var o options
	flag.StringVar(&o.panels, "panels", "panels.json", "the file with the panels and the sources of values")
	flag.StringVar(&o.listen, "listen", ":8080", "address and port of the page")
	flag.StringVar(&o.data, "data", "", "folder for the history and the copies of settings; without it the history ends with the Hub")
	flag.BoolVar(&o.debug, "debug", false, "write every failed request to the log")
	flag.BoolVar(&o.showVersion, "version", false, "print the version and stop")
	flag.Usage = func() {
		out := flag.CommandLine.Output()
		fmt.Fprint(out, help)
		flag.PrintDefaults()
		fmt.Fprint(out, helpEnd)
	}
	flag.Parse()
	o.panelPassword = os.Getenv("USP_PANEL_PASSWORD")
	o.hubPassword = os.Getenv("USP_HUB_PASSWORD")
	o.proxmoxToken = os.Getenv("PROXMOX_TOKEN")
	o.valuesKey = os.Getenv("USP_HUB_VALUES_KEY")
	return o
}

// startSources makes the board with all sources of the file and starts to
// read them. It also returns the names of those that send by themselves.
func startSources(ctx context.Context, file *config.File, o options) (*values.Board, map[string]bool, error) {
	names := slices.Sorted(maps.Keys(file.Sources))
	board, senders := values.NewBoard(names, file.Show), map[string]bool{}
	readers := map[string]source.Reader{}
	for _, name := range names {
		reader, err := source.New(file.Sources[name], file.Language, o.proxmoxToken)
		if err != nil {
			return nil, nil, fmt.Errorf("source %q: %w", name, err)
		}
		if reader == nil {
			senders[name] = true
		} else {
			readers[name] = reader
		}
	}
	if len(senders) > 0 && len(o.valuesKey) < minKey {
		return nil, nil, fmt.Errorf("a source of the type values needs USP_HUB_VALUES_KEY with at least %d characters", minKey)
	}
	for name, reader := range readers {
		go source.Watch(ctx, name, reader, board)
	}
	return board, senders, nil
}

// startCalendars makes the board with all calendars of the file and starts to
// read them. Their links come from the environment.
func startCalendars(ctx context.Context, file *config.File) (*calendar.Board, error) {
	zone, err := time.LoadLocation(file.Timezone)
	if err != nil {
		return nil, err
	}
	links := map[string]string{}
	for name := range file.Calendars {
		variable := config.LinkVariable(name)
		if links[name], err = calendar.CheckLink(os.Getenv(variable)); err != nil {
			return nil, fmt.Errorf("calendar %q, the variable %s: %w", name, variable, err)
		}
	}
	board := calendar.NewBoard(file.Calendars, zone)
	for name, link := range links {
		go calendar.Watch(ctx, name, link, board)
	}
	return board, nil
}

// run starts the Hub and returns when it is told to stop.
func run(ctx context.Context, o options) error {
	file, err := loadFile(o)
	if err != nil {
		return err
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	board, senders, err := startSources(ctx, file, o)
	if err != nil {
		return err
	}
	calendars, err := startCalendars(ctx, file)
	if err != nil {
		return err
	}
	past, err := history.Open(o.data, time.Now())
	if err != nil {
		return fmt.Errorf("the folder for the history: %w", err)
	}
	defer past.Close()
	settings := web.Options{Version: version, Password: o.hubPassword, Key: o.valuesKey, Senders: senders}
	var toCopies fleet.Copies // stays nil when no copies are wanted
	if file.SettingsCopies {
		store, err := openCopies(o)
		if err != nil {
			return err
		}
		toCopies, settings.Copies = store, store
	}
	all := fleet.New(file.Panels, panel.NewClient(o.panelPassword), board, calendars, past, toCopies)
	all.Join(file.Groups)
	server := newServer(o.listen, web.Handler(all, board, calendars, past, settings))
	go all.Run(ctx)
	slog.Info("USP Hub started", "version", version, "panels", len(file.Panels), "sources", len(file.Sources), "listen", o.listen)
	return serve(ctx, server)
}

// serve answers requests until ctx ends.
func serve(ctx context.Context, server *http.Server) error {
	context.AfterFunc(ctx, func() { shutdown(server) })
	if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// loadFile reads the list of panels.
func loadFile(o options) (*config.File, error) {
	// Panels with a password must not become readable to everyone at home.
	if o.panelPassword != "" && o.hubPassword == "" {
		return nil, errors.New("USP_PANEL_PASSWORD is set, so set USP_HUB_PASSWORD too")
	}
	file, err := config.Load(o.panels)
	if err != nil {
		return nil, fmt.Errorf("the file %s: %w", o.panels, err)
	}
	return file, nil
}

// openCopies prepares the folder for the copies of the settings. They hold the
// names of the Wi-Fi networks and the place of the home, so not everyone at
// home may download them.
func openCopies(o options) (*copies.Store, error) {
	if o.data == "" {
		return nil, errors.New(`"settingsCopies" needs the option -data with a folder`)
	}
	if o.hubPassword == "" {
		return nil, errors.New(`"settingsCopies" needs the password of the page, USP_HUB_PASSWORD`)
	}
	store, err := copies.Open(filepath.Join(o.data, "settings"))
	if err != nil {
		return nil, fmt.Errorf("the folder for the copies of the settings: %w", err)
	}
	return store, nil
}

// newServer makes the web server with limits for slow or large requests.
func newServer(address string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              address,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       time.Minute,
		MaxHeaderBytes:    16 * 1024,
	}
}

// shutdown lets the requests that are being answered come to their end.
func shutdown(server *http.Server) {
	limit, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = server.Shutdown(limit)
}

func main() {
	o := readOptions()
	if o.showVersion {
		fmt.Println(version)
		return
	}
	if o.debug {
		slog.SetLogLoggerLevel(slog.LevelDebug)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, o); err != nil {
		slog.Error("USP Hub stopped", "error", err)
		os.Exit(1)
	}
}
