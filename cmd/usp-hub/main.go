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
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // time zones for systems without them, such as routers

	"github.com/iSentinel/ukraine-status-panel-hub/internal/find"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/fleet"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/panel"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/restore"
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

With -data and USP_HUB_PASSWORD the page can change the setup. It is kept in
setup.json in the data folder and then used in place of -panels.

Options:
`

const helpEnd = `
Passwords are read from the environment, never from the file:
  USP_PANEL_PASSWORD  the web password of the panels, when they have one
  USP_HUB_PASSWORD    the password of the Hub page. Needed when
                      USP_PANEL_PASSWORD is set and for copies of the
                      settings; the login name can be anything
  PROXMOX_TOKEN       user@realm!name=secret, for a source of the type proxmox
  USP_HUB_HA_TOKEN    a long-lived access token of Home Assistant, for a source
                      of the type homeassistant
  USP_HUB_VALUES_KEY  the key for programs that send values to the Hub, at
                      least 16 characters; for sources of the type values
  USP_HUB_CALENDAR_NAME  the secret link of the calendar "name" (ICS)
  USP_HUB_TELEGRAM_TOKEN  the token of the Telegram bot that writes to you
  USP_HUB_NTFY        the address of your ntfy topic, https://ntfy.sh/topic
  USP_HUB_ALERT_KEY   32 letters and digits, the same as on the panels, for the
                      alert server. The page of the Hub makes one by itself
  USP_HUB_ALERTS_IN_UA_TOKEN  your token of alerts.in.ua, not needed

More: docs/INSTALL_EN.md
`

// options are the values from the command line and the environment.
type options struct {
	panels, listen, data       string
	debug, showVersion         bool
	panelPassword, hubPassword string
	proxmoxToken, valuesKey    string
	telegramToken, ntfy        string
	homeToken                  string
	alertListen                string
	alertKey, alertsToken      string
}

// readOptions reads the command line and the environment.
func readOptions() options {
	var o options
	flag.StringVar(&o.panels, "panels", "panels.json", "the file with the panels and the sources of values")
	flag.StringVar(&o.listen, "listen", ":8080", "address and port of the page")
	flag.StringVar(&o.alertListen, "alerts", ":8642", "address and port of the alert server, when the setup has one")
	flag.StringVar(&o.data, "data", "", "folder for the history, the setup of the page and the copies of settings; without it the history ends with the Hub")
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
	o.homeToken = os.Getenv("USP_HUB_HA_TOKEN")
	o.valuesKey = os.Getenv("USP_HUB_VALUES_KEY")
	o.telegramToken = os.Getenv("USP_HUB_TELEGRAM_TOKEN")
	o.ntfy = os.Getenv("USP_HUB_NTFY")
	o.alertKey = os.Getenv("USP_HUB_ALERT_KEY")
	o.alertsToken = os.Getenv("USP_HUB_ALERTS_IN_UA_TOKEN")
	return o
}

// canEdit says whether the page may change the setup: only with a password and
// a folder to keep it.
func (o options) canEdit() bool { return o.hubPassword != "" && o.data != "" }

// errChanged ends a run when the page has saved a new setup.
var errChanged = errors.New("the setup was changed")

// stopTime is how long the last requests may take when the Hub stops.
const stopTime = 3 * time.Second

// run keeps the Hub running until it is told to stop. After a change of the
// setup it begins again.
func run(ctx context.Context, o options) error {
	for {
		once, restart := context.WithCancelCause(ctx)
		err := runOnce(once, o, func() { restart(errChanged) })
		isAgain := err == nil && errors.Is(context.Cause(once), errChanged)
		restart(nil)
		if !isAgain {
			return err
		}
	}
}

// runOnce runs the Hub with the setup of now until ctx ends.
func runOnce(ctx context.Context, o options, restart func()) error {
	edit, err := loadSetup(o)
	if err != nil {
		return err
	}
	edit.restart = restart
	ready, err := prepare(edit.file, edit.saved.Or(edit.given), o)
	if err != nil {
		return err
	}
	past, err := ready.listen(o.data)
	if err != nil {
		return err
	}
	defer past.Close()
	ctx, stop := context.WithCancel(ctx)
	settings := web.Options{Version: version, Password: o.hubPassword, Key: ready.key, Senders: ready.senders, Statistics: past.stats}
	var toCopies fleet.Copies // stays nil when no copies are wanted
	client := panel.NewClient(o.panelPassword)
	if ready.copies != nil {
		toCopies, settings.Copies = ready.copies, ready.copies
		settings.Restorer = restore.New(ready.file.Panels, client, ready.copies)
	}
	if o.canEdit() {
		settings.Editor, settings.Finder, settings.Phone = edit, find.New(client), ready.phone
	}
	board, calendars := ready.start(ctx)
	all := fleet.New(ready.file.Panels, client, board, calendars, past, toCopies)
	all.Join(ready.file.Groups)
	ready.serveOwn(&settings, all)
	loops := ready.startLoops(ctx, all, board)
	defer loops.Wait() // before the history is closed
	defer stop()
	slog.Info("USP Hub started", "version", version, "panels", len(ready.file.Panels), "sources", len(ready.file.Sources), "listen", o.listen)
	return serve(ctx, newServer(o.listen, web.Handler(all, board, calendars, past, settings)), stopTime)
}

// serve answers requests until ctx ends. It returns after the last answer, or
// after the limit when an answer takes longer.
func serve(ctx context.Context, server *http.Server, limit time.Duration) error {
	ended := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		shutdown(server, limit)
		close(ended)
	})
	err := server.ListenAndServe()
	if !errors.Is(err, http.ErrServerClosed) {
		stop()
		return err
	}
	<-ended
	return nil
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
func shutdown(server *http.Server, limit time.Duration) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	if err := server.Shutdown(ctx); err != nil {
		_ = server.Close() // a request that takes too long ends here
	}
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
