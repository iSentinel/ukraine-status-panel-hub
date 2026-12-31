// USP Hub: one page with the state of all your USP Mini panels.
//
// The Hub runs on a computer at home, asks every panel for its state once a
// minute and shows the answers on a web page. It only reads. The panels work
// the same without it.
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

	"github.com/iSentinel/ukraine-status-panel-hub/internal/config"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/fleet"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/panel"
	"github.com/iSentinel/ukraine-status-panel-hub/internal/web"
)

// version is set by the build: -ldflags "-X main.version=1.2.3".
var version = "dev"

const help = `USP Hub shows the state of all your USP Mini panels on one page.

It asks every panel once a minute and changes nothing on them.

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
                      USP_PANEL_PASSWORD is set; the login name can be anything

More: docs/INSTALL_EN.md
`

// options are the values from the command line and the environment.
type options struct {
	panels, listen             string
	debug, showVersion         bool
	panelPassword, hubPassword string
}

// readOptions reads the command line and the environment.
func readOptions() options {
	var o options
	flag.StringVar(&o.panels, "panels", "panels.json", "the file with the list of panels")
	flag.StringVar(&o.listen, "listen", ":8080", "address and port of the page")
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
	return o
}

// run starts the Hub and returns when it is told to stop.
func run(ctx context.Context, o options) error {
	// Panels with a password must not become readable to everyone at home.
	if o.panelPassword != "" && o.hubPassword == "" {
		return errors.New("USP_PANEL_PASSWORD is set, so set USP_HUB_PASSWORD too")
	}
	panels, err := config.Load(o.panels)
	if err != nil {
		return fmt.Errorf("the list of panels %s: %w", o.panels, err)
	}
	all := fleet.New(panels, panel.NewClient(o.panelPassword))
	server := &http.Server{
		Addr:              o.listen,
		Handler:           web.Handler(all, version, o.hubPassword),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       time.Minute,
		MaxHeaderBytes:    16 * 1024,
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	go all.Run(ctx)
	context.AfterFunc(ctx, func() {
		limit, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = server.Shutdown(limit)
	})
	slog.Info("USP Hub started", "version", version, "panels", len(panels), "listen", o.listen)
	if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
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
