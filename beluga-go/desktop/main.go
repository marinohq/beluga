// Command beluga-desktop is the Beluga desktop app (Wails v3). Like the TUI it is a client of a node's local API
// (spec/local-api.md): it attaches to the node running for the data directory, or starts the node as a child and
// stops it on exit. The node is in this binary ("beluga-desktop node", internal/daemon), so a desktop install is one
// program; it still runs as its own process, so a window that crashes doesn't take transfers with it. The logic lives
// in internal/desktop; this file only wires it into Wails.
package main

import (
	"context"
	"embed"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/marinohq/beluga/beluga-go/internal/client"
	"github.com/marinohq/beluga/beluga-go/internal/config"
	"github.com/marinohq/beluga/beluga-go/internal/daemon"
	"github.com/marinohq/beluga/beluga-go/internal/desktop"
	"github.com/marinohq/beluga/beluga-go/internal/linkclean"
	"github.com/marinohq/beluga/beluga-go/internal/theme"
	"github.com/marinohq/beluga/beluga-go/internal/update"
)

//go:embed all:frontend/dist
var assets embed.FS

// trayIcon is the app icon (assets/brand/app-icon.svg).
//
//go:embed build/appicon.png
var trayIcon []byte

// csp allows only the bundled frontend: no remote content, no inline scripts, no eval.
const csp = "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; " +
	"connect-src 'self'; object-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

func init() { application.RegisterEvent[desktop.Event](desktop.EventName) }

func main() {
	if code, ok := nodeMode(os.Args[1:]); ok {
		os.Exit(code)
	}
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "beluga-desktop:", err)
		os.Exit(1)
	}
}

// nodeMode runs the node when the app started itself for one (client.NodeCommand first): no window, no Wails, the
// same flags and exit codes as belugad. ok is false for a normal start.
func nodeMode(args []string) (code int, ok bool) {
	if len(args) == 0 || args[0] != client.NodeCommand {
		return 0, false
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := daemon.Run(ctx, args[1:]); err != nil {
		slog.Error("node exited", "err", err)
		return daemon.ExitCode(err), true
	}
	return 0, true
}

func run(args []string) error {
	fs := flag.NewFlagSet("beluga-desktop", flag.ContinueOnError)
	data := fs.String("data", config.DefaultDataDir(), "the node's data directory")
	belugad := fs.String("belugad", "", "a belugad binary to start when no node runs (default: the node in this program)")
	settings := fs.String("settings", desktop.SettingsPath(), "the app's settings file (appearance, first-run screens)")
	var nodeArgs listFlag
	fs.Var(&nodeArgs, "node-arg", "extra flag for the node the app starts (repeatable)")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	b := &Beluga{
		svc:  &desktop.Service{API: &client.Gate{}, SettingsPath: *settings, SentDir: filepath.Join(*data, "sent")},
		node: client.NodeOptions{DataDir: *data, Belugad: *belugad, Self: true, Args: nodeArgs},
	}
	defer b.close()
	// A node that can't open its data (the key is gone from the keyring) is no reason to show nothing: the window says
	// so and offers the way back (Info "key_missing", Unlock).
	if err := b.connect(""); err != nil && !errors.Is(err, client.ErrKey) {
		return err
	}
	app := application.New(application.Options{
		Name:        "Beluga",
		Description: "Private chat and file exchange, no server",
		Icon:        trayIcon,
		Services:    []application.Service{application.NewService(b)},
		Assets: application.AssetOptions{
			Handler:    withMedia(b.svc, application.AssetFileServerFS(assets)),
			Middleware: securityHeaders,
		},
		Mac: application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
	})
	b.app = app
	b.svc.Emit = func(name string, data any) { app.Event.Emit(name, data) }
	b.svc.OpenFolder = func(path string) error { return app.Env.OpenFileManager(path, true) }
	win := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "Beluga",
		Width:            1000,
		Height:           680,
		MinWidth:         360, // one of contacts and conversation at a time (app.css)
		MinHeight:        400,
		BackgroundColour: windowColour(b.svc.Settings(), app.Env.IsDarkMode),
		URL:              "/",
		EnableFileDrop:   true, // onto elements with data-file-drop-target (the conversation)
	})
	b.win = win
	b.svc.Focused = win.IsFocused
	// Dropped files: the paths come from the OS; the drop target names the contact (data-contact, checked again).
	win.OnWindowEvent(events.Common.WindowFilesDropped, func(e *application.WindowEvent) {
		short := ""
		if d := e.Context().DropTargetDetails(); d != nil {
			short = d.Attributes["data-contact"]
		}
		if err := b.svc.SendFiles(short, e.Context().DroppedFiles()); err != nil {
			app.Event.Emit(desktop.EventName, desktop.Event{Type: "file.error", Short: short, Error: err.Error()})
		}
	})
	b.tray = newTray(app, win)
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

// withMedia serves file items' pictures (desktop.Service.Media, which checks every request) next to the bundled
// frontend.
func withMedia(svc *desktop.Service, assets http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, desktop.PicturePrefix) {
			svc.Picture(w, r)
			return
		}
		if strings.HasPrefix(r.URL.Path, desktop.MediaPrefix) {
			svc.Media(w, r)
			return
		}
		assets.ServeHTTP(w, r)
	})
}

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

// newTray adds the tray icon: click or "Open Beluga" brings the window back; "Quit" ends the app (and the node it
// started). The tooltip carries the unread count (SetUnread).
func newTray(app *application.App, win *application.WebviewWindow) *application.SystemTray {
	open := func() { show(win) }
	menu := app.NewMenu()
	menu.Add("Open Beluga").OnClick(func(*application.Context) { open() })
	menu.AddSeparator()
	menu.Add("Quit").OnClick(func(*application.Context) { app.Quit() })
	tray := app.SystemTray.New()
	tray.SetIcon(trayIcon).SetMenu(menu).OnClick(open)
	tray.SetTooltip("Beluga")
	return tray
}

// Beluga is the whole surface the frontend can call (small IPC surface, no generic API passthrough).
// Notifications are started here, not registered with Wails, so the page can't send them itself.
type Beluga struct {
	svc    *desktop.Service
	node   client.NodeOptions
	mu     sync.Mutex
	events client.Events // guarded by mu; nil until connected
	stop   func()        // guarded by mu; ends the connections and a node the app started
	up     bool          // guarded by mu; the app runs, so events can be relayed
	notes  *notifier
	app    *application.App
	win    *application.WebviewWindow
	tray   *application.SystemTray
}

// ServiceStartup starts the notification service and relays node events once the app runs.
func (b *Beluga) ServiceStartup(context.Context, application.ServiceOptions) error {
	if n, err := newNotifier(b.openNote); err != nil {
		slog.Debug("notifications unavailable", "err", err)
	} else {
		b.notes, b.svc.Notify = n, n.show
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.up = true
	if b.events != nil {
		go b.svc.Forward(b.events)
	}
	return nil
}

// openNote answers a click on a notification: the window comes to the front with that conversation.
func (b *Beluga) openNote(id string) {
	if b.win != nil {
		show(b.win)
	}
	b.svc.OpenNote(id)
}

// show brings the window back from the tray, the taskbar or behind other windows.
func show(win *application.WebviewWindow) {
	win.Show()
	win.Focus()
}

// connect starts or finds the node and opens the gate to it.
func (b *Beluga) connect(passphrase string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.events != nil {
		return nil
	}
	opt := b.node
	opt.Passphrase = passphrase
	node, err := client.EnsureNode(context.Background(), opt)
	if err != nil {
		return err
	}
	calls, stream, closeAll, err := client.Connect(node.Socket)
	if err != nil {
		node.Stop()
		return err
	}
	b.stop = func() { closeAll(); node.Stop() }
	b.events = stream
	b.svc.API.(*client.Gate).Open(calls) //nolint:errcheck // set in run
	if node.Started {
		go func() { <-node.Done(); slog.Warn("node exited") }()
	}
	if b.up {
		go b.svc.Forward(stream)
	}
	return nil
}

func (b *Beluga) close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.stop != nil {
		b.stop()
		b.stop = nil
	}
}

// Unlock starts the node with the user's passphrase after Info said "key_missing". Nothing changes when it fails;
// Locked says the passphrase was wrong.
func (b *Beluga) Unlock(passphrase string) desktop.UnlockResult {
	return desktop.Unlocked(b.connect(passphrase))
}

// Protect encrypts this computer's data: with a key in the system keyring, or with a passphrase.
func (b *Beluga) Protect(passphrase string) desktop.ProtectResult { return b.svc.Protect(passphrase) }

// SaveRecovery asks where to save a recovery file and saves it; null if the user cancels.
func (b *Beluga) SaveRecovery() (*desktop.Recovery, error) {
	path, err := b.app.Dialog.SaveFile().SetFilename("beluga-recovery").SetMessage("Save a recovery file").PromptForSingleSelection()
	if err != nil || path == "" {
		return nil, nil //nolint:nilerr,nilnil // a cancelled dialog is not an error; null tells the page
	}
	r, err := b.svc.SaveRecovery(path)
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// windowColour is what the window shows before the page draws: the background role of the chosen light or dark theme
// (built-in or custom), so a dark or coloured window doesn't flash the wrong shade.
func windowColour(s desktop.Settings, systemDark func() bool) application.RGBA {
	dark := s.Theme == "dark" || (s.Theme != "light" && systemDark())
	id := s.LightTheme
	if dark {
		id = s.DarkTheme
	}
	if bg := themeBG(s, id, dark); bg != "" {
		if c, ok := parseHexRGB(bg); ok {
			return c
		}
	}
	if dark {
		return application.NewRGB(0x14, 0x1b, 0x27)
	}
	return application.NewRGB(0xf6, 0xf8, 0xfb)
}

func themeBG(s desktop.Settings, id string, dark bool) string {
	if t, ok := theme.Lookup(id); ok && t.Dark == dark {
		return t.Roles.Bg
	}
	for _, c := range s.Custom {
		if c.ID == id && c.Dark == dark {
			return c.Roles["bg"]
		}
	}
	return ""
}

func parseHexRGB(hexColor string) (application.RGBA, bool) {
	if len(hexColor) != 7 || hexColor[0] != '#' {
		return application.RGBA{}, false
	}
	b, err := hex.DecodeString(hexColor[1:])
	if err != nil || len(b) != 3 {
		return application.RGBA{}, false
	}
	return application.NewRGB(b[0], b[1], b[2]), true
}

// ServiceShutdown stops the notification service.
func (b *Beluga) ServiceShutdown() error {
	if b.notes == nil {
		return nil
	}
	return b.notes.close()
}

func (b *Beluga) Info() (desktop.Info, error)                    { return b.svc.Info() }
func (b *Beluga) Contacts() ([]client.Contact, error)            { return b.svc.Contacts() }
func (b *Beluga) History(short string) ([]client.Message, error) { return b.svc.History(short) }
func (b *Beluga) HistoryBefore(short, before string) (desktop.Page, error) {
	return b.svc.HistoryBefore(short, before)
}
func (b *Beluga) Search(short, query string) (desktop.Page, error) { return b.svc.Search(short, query) }
func (b *Beluga) MarkRead(short string) error                      { return b.svc.MarkRead(short) }
func (b *Beluga) DeleteMessage(short, id string) error             { return b.svc.DeleteMessage(short, id) }
func (b *Beluga) Send(short, text string) (client.Message, error) {
	return b.svc.Send(short, text)
}
func (b *Beluga) Reply(short, text, replyTo string) (client.Message, error) {
	return b.svc.Reply(short, text, replyTo)
}
func (b *Beluga) React(short, id, emoji string) (client.Message, error) {
	return b.svc.React(short, id, emoji)
}
func (b *Beluga) Edit(short, id, text string) (client.Message, error) {
	return b.svc.Edit(short, id, text)
}
func (b *Beluga) DeleteForBoth(short, id string) (client.Message, error) {
	return b.svc.DeleteForBoth(short, id)
}

// CheckUpdate says whether a newer Beluga is out, with what changed (update.check).
func (b *Beluga) CheckUpdate() (update.Result, error) { return b.svc.CheckUpdate() }

// OpenRelease opens one of this project's release pages or files in the browser; any other address is refused.
func (b *Beluga) OpenRelease(url string) error {
	u := desktop.ReleaseURL(url)
	if u == "" {
		return errors.New("not a Beluga release")
	}
	return b.app.Browser.OpenURL(u)
}

// CleanLink takes the known tracking parameters out of a link that is about to be opened. It asks nobody.
func (b *Beluga) CleanLink(url string) string {
	clean, _ := linkclean.Clean(url)
	return clean
}

func (b *Beluga) Receipts() (desktop.Receipts, error)           { return b.svc.Receipts() }
func (b *Beluga) SetReceipts(on bool) (desktop.Receipts, error) { return b.svc.SetReceipts(on) }

// G2: first contact without a terminal.
func (b *Beluga) CreateInvite() (desktop.Invite, error) { return b.svc.CreateInvite() }
func (b *Beluga) AddContact(uri, name string) (desktop.Added, error) {
	return b.svc.AddContact(uri, name)
}
func (b *Beluga) Pending() ([]client.Pending, error)          { return b.svc.Pending() }
func (b *Beluga) CancelPending(short string) error            { return b.svc.CancelPending(short) }
func (b *Beluga) Safety(short string) (desktop.Safety, error) { return b.svc.Safety(short) }
func (b *Beluga) SetVerified(short string, verified bool) (client.Contact, error) {
	return b.svc.SetVerified(short, verified)
}
func (b *Beluga) RemoveContact(short string) error { return b.svc.RemoveContact(short) }

// G4: first run, the Nearby switch, local names, appearance.
func (b *Beluga) SetName(name string) (desktop.Info, error) { return b.svc.SetName(name) }
func (b *Beluga) RenameContact(short, name string) (client.Contact, error) {
	return b.svc.RenameContact(short, name)
}
func (b *Beluga) Nearby() (desktop.Nearby, error)           { return b.svc.Nearby() }
func (b *Beluga) SetNearby(on bool) (desktop.Nearby, error) { return b.svc.SetNearby(on) }
func (b *Beluga) Settings() desktop.Settings                { return b.svc.Settings() }
func (b *Beluga) SaveSettings(s desktop.Settings) (desktop.Settings, error) {
	return b.svc.SaveSettings(s)
}

// G3: files, notifications, tray.

// PickAndSend opens the system file dialog and sends what the user picked (nothing if they cancel).
func (b *Beluga) PickAndSend(short string) error {
	paths, err := b.app.Dialog.OpenFile().CanChooseFiles(true).SetTitle("Send files").PromptForMultipleSelection()
	if err != nil || len(paths) == 0 {
		return nil //nolint:nilerr // a cancelled dialog is not an error
	}
	return b.svc.SendFiles(short, paths)
}

// SetPortrait makes a drawn Balu the user's picture ("" for the one drawn from their ID).
func (b *Beluga) SetPortrait(portrait string) (desktop.Info, error) {
	return b.svc.SetPortrait(portrait)
}

// PickPicture opens the system file dialog for a photo and makes it the user's picture (nothing if they cancel).
func (b *Beluga) PickPicture() (desktop.Info, error) {
	path, err := b.app.Dialog.OpenFile().CanChooseFiles(true).SetTitle("Choose a picture").
		AddFilter("Pictures", "*.jpg;*.jpeg;*.png;*.gif").PromptForSingleSelection()
	if err != nil || path == "" {
		return b.svc.Info() //nolint:nilerr // a cancelled dialog is not an error
	}
	return b.svc.SetPicture(path)
}
func (b *Beluga) AcceptFile(transfer string, accept bool) error {
	return b.svc.AcceptFile(transfer, accept)
}
func (b *Beluga) ShowDownload(transfer string) error { return b.svc.ShowDownload(transfer) }
func (b *Beluga) ShowFile(short, id string) error    { return b.svc.ShowFile(short, id) }
func (b *Beluga) RetryFile(short, id string) error   { return b.svc.RetryFile(short, id) }

// SetUnread shows the unread count in the tray tooltip.
func (b *Beluga) SetUnread(n int) {
	switch {
	case n <= 0:
		b.tray.SetTooltip("Beluga")
	case n == 1:
		b.tray.SetTooltip("Beluga · 1 unread message")
	default:
		b.tray.SetTooltip(fmt.Sprintf("Beluga · %d unread messages", min(n, 999)))
	}
}
