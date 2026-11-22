// Command beluga-desktop is the Beluga desktop app (Wails v3). Like the TUI it is a client of a node's local API
// (spec/local-api.md): it attaches to the node running for the data directory, or starts belugad as a child and
// stops it on exit. The logic lives in internal/desktop; this file only wires it into Wails.
package main

import (
	"context"
	"embed"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/marino/beluga/beluga-go/internal/client"
	"github.com/marino/beluga/beluga-go/internal/config"
	"github.com/marino/beluga/beluga-go/internal/desktop"
)

//go:embed all:frontend/dist
var assets embed.FS

// csp allows only the bundled frontend (plan §4): no remote content, no inline scripts, no eval.
const csp = "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; " +
	"connect-src 'self'; object-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

func init() { application.RegisterEvent[desktop.Event](desktop.EventName) }

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "beluga-desktop:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	fs := flag.NewFlagSet("beluga-desktop", flag.ContinueOnError)
	data := fs.String("data", config.DefaultDataDir(), "the node's data directory")
	belugad := fs.String("belugad", "", "the belugad binary to start when no node runs (default: next to this program, then PATH)")
	var nodeArgs listFlag
	fs.Var(&nodeArgs, "node-arg", "extra flag for a belugad the app starts (repeatable)")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	node, err := client.EnsureNode(context.Background(), client.NodeOptions{DataDir: *data, Belugad: *belugad, Args: nodeArgs})
	if err != nil {
		return err
	}
	defer node.Stop()
	calls, events, closeAll, err := client.Connect(node.Socket)
	if err != nil {
		return err
	}
	defer closeAll()

	b := &Beluga{svc: &desktop.Service{API: calls}, events: events}
	app := application.New(application.Options{
		Name:        "Beluga",
		Description: "Private chat and file exchange, no server",
		Services:    []application.Service{application.NewService(b)},
		Assets: application.AssetOptions{
			Handler:    application.AssetFileServerFS(assets),
			Middleware: securityHeaders,
		},
		Mac: application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
	})
	b.svc.Emit = func(name string, data any) { app.Event.Emit(name, data) }
	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "Beluga",
		Width:            1000,
		Height:           680,
		MinWidth:         560,
		MinHeight:        400,
		BackgroundColour: application.NewRGB(0xf6, 0xf8, 0xfb),
		URL:              "/",
	})
	if node.Started {
		go func() { <-node.Done(); slog.Warn("belugad exited") }()
	}
	// Wails installs no signal handler in GUI mode: quit cleanly so the deferred Stop ends the node we started.
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sig)
	go func() {
		if _, ok := <-sig; ok {
			app.Quit()
		}
	}()
	return app.Run()
}

type listFlag []string

func (l *listFlag) String() string     { return strings.Join(*l, " ") }
func (l *listFlag) Set(v string) error { *l = append(*l, v); return nil }

// securityHeaders adds the CSP to everything the webview loads. `wails3 dev` serves Vite's dev server, whose
// hot reload needs inline scripts and a websocket, so the header applies to built apps only.
func securityHeaders(next http.Handler) http.Handler {
	if os.Getenv("FRONTEND_DEVSERVER_URL") != "" {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

// Beluga is the whole surface the frontend can call (plan §4: small IPC surface, no generic API passthrough).
type Beluga struct {
	svc    *desktop.Service
	events client.Events
}

// ServiceStartup starts relaying node events once the app runs.
func (b *Beluga) ServiceStartup(context.Context, application.ServiceOptions) error {
	go b.svc.Forward(b.events)
	return nil
}

func (b *Beluga) Info() (desktop.Info, error)                    { return b.svc.Info() }
func (b *Beluga) Contacts() ([]client.Contact, error)            { return b.svc.Contacts() }
func (b *Beluga) History(short string) ([]client.Message, error) { return b.svc.History(short) }
func (b *Beluga) Send(short, text string) (client.Message, error) {
	return b.svc.Send(short, text)
}

// G2: first contact without a terminal.
func (b *Beluga) CreateInvite() (desktop.Invite, error) { return b.svc.CreateInvite() }
func (b *Beluga) AddContact(uri, name string) (client.Contact, error) {
	return b.svc.AddContact(uri, name)
}
func (b *Beluga) Safety(short string) (desktop.Safety, error) { return b.svc.Safety(short) }
func (b *Beluga) SetVerified(short string, verified bool) (client.Contact, error) {
	return b.svc.SetVerified(short, verified)
}
func (b *Beluga) RemoveContact(short string) error { return b.svc.RemoveContact(short) }
