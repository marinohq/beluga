// Command beluga-tui is the Beluga terminal app. It talks to a running node (belugad, or the Python node) over the
// node's local API socket, like the beluga CLI.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"

	"github.com/marinohq/beluga/beluga-go/internal/config"
	"github.com/marinohq/beluga/beluga-go/internal/tui"
	"github.com/marinohq/beluga/beluga-go/internal/version"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "beluga-tui:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	fs := flag.NewFlagSet("beluga-tui", flag.ContinueOnError)
	data := fs.String("data", config.DefaultDataDir(), "the node's data directory (where belugad runs)")
	theme := fs.String("theme", "", "colour theme: a built-in name (see --list-themes) or a file in "+tui.ThemesDir())
	listThemes := fs.Bool("list-themes", false, "list the built-in themes and exit")
	paths := fs.Bool("print-paths", false, "print the config, themes and socket paths and exit")
	noMouse := fs.Bool("no-mouse", false, "don't use the mouse (lets the terminal select text normally)")
	plainMode := fs.Bool("plain", false, "plain mode for screen readers: one line per event, commands start with /")
	showVersion := fs.Bool("version", false, "print the version and exit")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	switch {
	case *showVersion:
		fmt.Println(version.Version)
		return nil
	case *listThemes:
		for _, n := range tui.ThemeNames() {
			fmt.Println(n)
		}
		return nil
	case *paths:
		fmt.Printf("config: %s\nthemes: %s\nsocket: %s\n", tui.ConfigPath(), tui.ThemesDir(), config.SocketPath(*data))
		return nil
	}
	cfg, err := tui.LoadConfig(tui.ConfigPath())
	if err != nil {
		return err
	}
	th, warnings, err := tui.ResolveTheme(*theme, cfg)
	if err != nil {
		return err
	}
	for _, w := range warnings {
		fmt.Fprintf(os.Stderr, "beluga-tui: theme %s: %s\n", th.Name, w)
	}
	calls, events, closeAll, err := tui.Connect(config.SocketPath(*data))
	if err != nil {
		return fmt.Errorf("no node running for %s (start it with: belugad --data %s)", *data, *data)
	}
	defer closeAll()
	if *plainMode || cfg.Accessible {
		return tui.RunPlain(calls, events, os.Stdin, os.Stdout)
	}
	km, err := tui.NewKeymap(cfg.Keymap, cfg.Keys)
	if err != nil {
		return err
	}
	opt := tui.Options{Theme: th, Keymap: km, KeyOverrides: cfg.Keys, Sidebar: cfg.Sidebar, Clock12: cfg.Clock == "12h", NoMouse: *noMouse || (cfg.Mouse != nil && !*cfg.Mouse), ConfigPath: tui.ConfigPath(), Notify: cfg.Notify, NotifyText: cfg.NotifyText}
	_, err = tea.NewProgram(tui.New(calls, events, opt)).Run()
	return err
}
