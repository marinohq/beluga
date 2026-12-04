// Command belugad runs a Beluga peer node and serves the local API (spec/local-api.md).
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/marinohq/beluga/beluga-go/internal/api"
	"github.com/marinohq/beluga/beluga-go/internal/client"
	"github.com/marinohq/beluga/beluga-go/internal/config"
	"github.com/marinohq/beluga/beluga-go/internal/identity"
	"github.com/marinohq/beluga/beluga-go/internal/keyring"
	"github.com/marinohq/beluga/beluga-go/internal/keyring/system"
	"github.com/marinohq/beluga/beluga-go/internal/nearby"
	"github.com/marinohq/beluga/beluga-go/internal/node"
	"github.com/marinohq/beluga/beluga-go/internal/onion"
	"github.com/marinohq/beluga/beluga-go/internal/p2p"
	"github.com/marinohq/beluga/beluga-go/internal/version"
)

type listFlag []string

func (l *listFlag) String() string     { return strings.Join(*l, ",") }
func (l *listFlag) Set(v string) error { *l = append(*l, v); return nil }

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		slog.Error("belugad exited", "err", err)
		os.Exit(exitCode(err))
	}
}

// exitCode tells a client that started belugad why it stopped: client.ExitKey when the data can't be opened.
func exitCode(err error) int {
	if errors.Is(err, keyring.ErrKeyMissing) || errors.Is(err, identity.ErrPassphrase) {
		return client.ExitKey
	}
	return 1
}

func run(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("belugad", flag.ContinueOnError)
	data := fs.String("data", config.DefaultDataDir(), "data directory")
	downloads := fs.String("downloads", "", "where received files go (default <data>/downloads)")
	passFile := fs.String("passphrase-file", "", "file with the passphrase that encrypts the identity (else $BELUGA_PASSPHRASE, else the OS keyring)")
	remember := fs.Bool("remember-passphrase", false, "save the passphrase in the OS keyring, so later starts need neither the file nor the variable")
	forget := fs.Bool("forget-passphrase", false, "remove this node's passphrase from the OS keyring")
	restore := fs.String("restore", "", "restore a backup (beluga backup) into an empty data directory, then start; asks for the recovery code (or $BELUGA_RECOVERY_CODE)")
	// User-facing options (design rules 1 and 6: few switches, safe defaults).
	useNearby := fs.Bool("nearby", false, "Bluetooth nearby mode: chat with contacts in radio range, no network needed")
	// Expert options, documented in the user guide's reference section.
	lan := fs.Bool("lan", true, "find contacts on the local network (blinded beacons only your contacts recognise)")
	useDHT := fs.Bool("dht", true, "find contacts whose addresses changed via Beluga's private DHT (seeded from contacts)")
	useOnion := fs.Bool("onion", true, "reach and be reached through Tor onion services when nothing faster works (needs the tor program shipped with Beluga)")
	relay := fs.String("relay", p2p.RelayContacts, `help others connect: "contacts" (default), "any" or "off" (ADR 0005)`)
	btChannel := fs.Uint("bt-channel", 7, "RFCOMM channel for --nearby (1-30)")
	verbose := fs.Bool("v", false, "debug logging")
	// Evaluation knobs (testbed only, design rule 6): parsed, but left out of --help.
	upnp := fs.Bool("upnp", true, "")
	behindNAT := fs.Bool("behind-nat", false, "")
	holePunch := fs.Bool("holepunch", true, "")
	nearbyTCP := fs.String("nearby-tcp", "", "")
	nearbyAdv := fs.String("nearby-advertise", "", "")
	autoAccept := fs.Uint64("auto-accept", node.DefaultAutoAccept, "") // bytes; the bench sends 64 MiB files with nobody to accept
	fs.Usage = func() { usage(fs) }
	var listen listFlag
	fs.Var(&listen, "listen", "libp2p listen multiaddr (repeatable; default TCP+QUIC on port 7401)")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if *verbose {
		slog.SetLogLoggerLevel(slog.LevelDebug)
	}
	if *relay == "off" {
		*relay = p2p.RelayOff
	}
	if len(listen) == 0 {
		listen = p2p.DefaultListen
	}
	if *btChannel < 1 || *btChannel > 30 {
		return errors.New("--bt-channel must be 1-30")
	}
	// newNearby builds the transport when the user turns nearby mode on (flag at start, nearby.set later).
	var newNearby func() nearby.Transport
	switch {
	case *nearbyTCP != "":
		newNearby = func() nearby.Transport { return &nearby.TCP{Addr: *nearbyTCP, Advertise: *nearbyAdv} }
	case nearby.Supported:
		newNearby = func() nearby.Transport { return &nearby.RFCOMM{Channel: uint8(*btChannel)} } //nolint:gosec // checked above
	}
	var near nearby.Transport
	if (*useNearby || *nearbyTCP != "") && newNearby != nil {
		near = newNearby()
	} else if *useNearby {
		return nearby.ErrUnsupported
	}
	pass, err := passphrase(*passFile)
	if err != nil {
		return err
	}
	// First of all: two nodes starting at once must not both make a key here, and the second must not touch the socket.
	lock, err := node.LockDataDir(*data)
	if err != nil {
		return err
	}
	defer func() { _ = lock.Close() }()
	kr := osKeyring()
	key, err := resolveKey(ctx, kr, *data, pass, *remember, *forget)
	if ctx.Err() != nil {
		return nil // told to stop while the keyring was asking the user
	}
	if err != nil {
		return err
	}
	if *restore != "" {
		if err := restoreBackup(ctx, *data, *restore, key.Passphrase); err != nil {
			return err
		}
	}
	tor := ""
	if *useOnion {
		if p, err := onion.Locate(); err == nil {
			tor = p
		} else {
			slog.Debug("no onion route: tor isn't shipped with this build")
		}
	}
	n, err := node.New(node.Config{ //nolint:contextcheck // the node has its own lifetime, ended by Close
		DataDir: *data, Listen: listen, Downloads: *downloads, Passphrase: key.Passphrase, LAN: *lan, DHT: *useDHT,
		PortMap: *upnp, RelayService: *relay, BehindNAT: *behindNAT, NoHolePunch: !*holePunch, Nearby: near,
		NewNearby: newNearby, Tor: tor,
		Lock:       lock,
		Protection: key.Source, Keyring: kr, KeyringAvailable: key.Available,
		AutoAccept: *autoAccept,
	})
	if err != nil {
		return err
	}
	defer func() { _ = n.Close() }()
	sock := config.SocketPath(*data)
	srv, err := api.Listen(ctx, api.Adapt(n), sock)
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(sock) }()
	slog.Info("belugad up", "version", version.Version, "node", n.Info()["short"])
	fmt.Fprintf(os.Stderr, "API at %s\n", sock)
	return srv.Serve(ctx)
}

// usage prints the user-facing flags only: evaluation knobs have empty help text (testbed/README.md lists them).
func usage(fs *flag.FlagSet) {
	_, _ = fmt.Fprintf(fs.Output(), "usage: belugad [flags]\n\nflags:\n")
	fs.VisitAll(func(f *flag.Flag) {
		if f.Usage == "" {
			return
		}
		_, _ = fmt.Fprintf(fs.Output(), "  --%s (default %q)\n        %s\n", f.Name, f.DefValue, f.Usage)
	})
}

// resolveKey applies --remember-passphrase and --forget-passphrase and finds the key for the data directory. A new
// install gets a random key in the OS keyring; a missing keyring is not an error then (keyring.Resolve).
func resolveKey(ctx context.Context, kr keyring.Keyring, data string, pass []byte, remember, forget bool) (keyring.Key, error) {
	ctx, cancel := keyring.Budget(ctx) // for all of it: the app that started belugad doesn't wait for ever
	defer cancel()
	if forget {
		if err := keyring.Forget(ctx, kr, data); err != nil {
			return keyring.Key{}, err
		}
		slog.Info("passphrase removed from the OS keyring")
	}
	if remember {
		if len(pass) == 0 {
			return keyring.Key{}, errors.New("--remember-passphrase needs a passphrase (--passphrase-file or BELUGA_PASSPHRASE)")
		}
		if err := keyring.Remember(ctx, kr, data, pass); err != nil {
			return keyring.Key{}, fmt.Errorf("keyring: %w", err)
		}
		slog.Info("passphrase saved in the OS keyring")
	}
	key, err := keyring.Resolve(ctx, kr, data, pass)
	if err == nil && key.Source == keyring.None {
		slog.Warn("the identity, contacts and history are not encrypted (beluga protect encrypts them)", "keyring", key.Available)
	}
	return key, err
}

// osKeyring is the keyring to use: none with BELUGA_KEYRING=off (tests and containers that must not touch the
// user's).
func osKeyring() keyring.Keyring {
	if os.Getenv("BELUGA_KEYRING") == "off" {
		return nil
	}
	return system.Keyring{}
}

// passphrase returns the identity passphrase: the first line of a file wins over $BELUGA_PASSPHRASE. Never logged.
func passphrase(path string) ([]byte, error) {
	if path != "" {
		data, err := os.ReadFile(path) //nolint:gosec // the user names this file on the command line
		if err != nil {
			return nil, fmt.Errorf("passphrase file: %w", err)
		}
		line, _, _ := strings.Cut(string(data), "\n")
		line = strings.TrimSuffix(line, "\r")
		if line == "" {
			return nil, nil
		}
		return []byte(line), nil
	}
	if v := os.Getenv("BELUGA_PASSPHRASE"); v != "" {
		return []byte(v), nil
	}
	return nil, nil
}

// restoreBackup fills an empty data directory from a backup file. The recovery code comes from
// $BELUGA_RECOVERY_CODE or one line on stdin, never from a flag (flags show up in ps and shell history).
func restoreBackup(ctx context.Context, dir, file string, pass []byte) error {
	data, err := os.ReadFile(file) //nolint:gosec // the user named the file
	if err != nil {
		return fmt.Errorf("restore: %w", err)
	}
	code := os.Getenv("BELUGA_RECOVERY_CODE")
	if code == "" {
		fmt.Fprint(os.Stderr, "recovery code: ")
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && line == "" {
			return errors.New("restore: no recovery code given")
		}
		code = line
	}
	contacts, messages, err := node.Restore(ctx, dir, pass, data, code)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "restored %d contacts and %d messages. Stop the node on your old device: one identity, one node.\n", contacts, messages)
	return nil
}
