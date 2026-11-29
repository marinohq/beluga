package system

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
	zalando "github.com/zalando/go-keyring"

	"github.com/marinohq/beluga/beluga-go/internal/keyring"
)

// The Secret Service API (freedesktop.org).
const (
	busCall        = "org.freedesktop.DBus."
	ssName         = "org.freedesktop.secrets"
	ssPath         = dbus.ObjectPath("/org/freedesktop/secrets")
	ssService      = "org.freedesktop.Secret.Service."
	ssCollection   = "org.freedesktop.Secret.Collection."
	ssItem         = "org.freedesktop.Secret.Item."
	ssPrompt       = "org.freedesktop.Secret.Prompt."
	ssSession      = "org.freedesktop.Secret.Session."
	collectionBase = "/org/freedesktop/secrets/collection/"
	loginPath      = dbus.ObjectPath(collectionBase + "login")
	sessionPath    = dbus.ObjectPath(collectionBase + "session") // kept in memory only, gone at logout
	noPath         = dbus.ObjectPath("/")                        // "none" in this API
)

const (
	opTimeout     = 10 * time.Second // one operation that asks nobody
	promptTimeout = time.Minute      // one that may wait for the user
)

// Keyring implements keyring.Keyring with the Secret Service of the session bus.
type Keyring struct {
	// Tests: the bus to use instead of the session's, and who is behind it.
	address  string
	identify func(ctx context.Context, conn *dbus.Conn, owner string) (string, error)
}

// secrets is a connection to the Secret Service of one owner of its name. Calls go to that owner, so a program that
// takes the name over later isn't talked to.
type secrets struct {
	conn  *dbus.Conn
	owner string
}

// secret is the API's Secret struct.
type secret struct {
	Session     dbus.ObjectPath
	Parameters  []byte
	Value       []byte
	ContentType string
}

// dial connects to the Secret Service. It starts the service if the bus knows how to, and never a bus.
func (k Keyring) dial(ctx context.Context) (*secrets, error) {
	addr := k.address
	if addr == "" {
		addr = busAddress()
	}
	if addr == "" {
		return nil, unavailable("no session bus", nil)
	}
	conn, err := dbus.Connect(addr)
	if err != nil {
		return nil, unavailable("no session bus", err)
	}
	c := &secrets{conn: conn}
	bus := conn.BusObject()
	if err = bus.CallWithContext(ctx, busCall+"GetNameOwner", 0, ssName).Store(&c.owner); err != nil {
		if err = bus.CallWithContext(ctx, busCall+"StartServiceByName", 0, ssName, uint32(0)).Err; err == nil {
			err = bus.CallWithContext(ctx, busCall+"GetNameOwner", 0, ssName).Store(&c.owner)
		}
	}
	if err != nil {
		_ = conn.Close()
		return nil, unavailable("no Secret Service", err)
	}
	return c, nil
}

// busAddress is the session bus, "" if there is none. godbus would start one with dbus-launch.
func busAddress() string {
	if a := os.Getenv("DBUS_SESSION_BUS_ADDRESS"); a != "" && a != "autolaunch:" {
		return a
	}
	if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" {
		sock := filepath.Join(dir, "bus")
		if _, err := os.Stat(sock); err == nil { //nolint:gosec // the session bus, where the user's own environment says it is
			return "unix:path=" + dbus.EscapeBusAddressValue(sock)
		}
	}
	return ""
}

func (c *secrets) Close() error { return c.conn.Close() }

func (c *secrets) call(ctx context.Context, path dbus.ObjectPath, method string, args ...any) *dbus.Call {
	return c.conn.Object(c.owner, path).CallWithContext(ctx, method, 0, args...)
}

func property[T any](ctx context.Context, c *secrets, path dbus.ObjectPath, iface, name string) (T, error) {
	var v dbus.Variant
	var out T
	err := c.call(ctx, path, busCall+"Properties.Get", strings.TrimSuffix(iface, "."), name).Store(&v)
	if err == nil {
		err = v.Store(&out)
	}
	return out, err
}

func (c *secrets) collections(ctx context.Context) ([]dbus.ObjectPath, error) {
	return property[[]dbus.ObjectPath](ctx, c, ssPath, ssService, "Collections")
}

// preferred lists the collections a key belongs in, best first: login, then the default. The paths are the collections'
// own: the default alias can point elsewhere tomorrow.
func (c *secrets) preferred(ctx context.Context) ([]dbus.ObjectPath, error) {
	all, err := c.collections(ctx)
	if err != nil {
		return nil, err
	}
	var def dbus.ObjectPath
	_ = c.call(ctx, ssPath, ssService+"ReadAlias", "default").Store(&def)
	var out []dbus.ObjectPath
	for _, p := range []dbus.ObjectPath{loginPath, def} {
		if slices.Contains(all, p) && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out, nil
}

func (c *secrets) session(ctx context.Context) (dbus.ObjectPath, error) {
	var ignored dbus.Variant
	var path dbus.ObjectPath
	err := c.call(ctx, ssPath, ssService+"OpenSession", "plain", dbus.MakeVariant("")).Store(&ignored, &path)
	return path, err
}

// read gets the value of an item that isn't locked.
func (c *secrets) read(ctx context.Context, item dbus.ObjectPath) (string, error) {
	session, err := c.session(ctx)
	if err != nil {
		return "", err
	}
	defer func() { _ = c.call(ctx, session, ssSession+"Close").Err }()
	var s secret
	if err := c.call(ctx, item, ssItem+"GetSecret", session).Store(&s); err != nil {
		return "", err
	}
	return string(s.Value), nil
}

// prompt lets the user answer what the keyring wants to ask.
func (c *secrets) prompt(ctx context.Context, path dbus.ObjectPath) error {
	if path == noPath {
		return nil
	}
	if err := c.conn.AddMatchSignalContext(ctx, dbus.WithMatchObjectPath(path)); err != nil {
		return err
	}
	ch := make(chan *dbus.Signal, 8)
	c.conn.Signal(ch)
	defer c.conn.RemoveSignal(ch)
	if err := c.call(ctx, path, ssPrompt+"Prompt", "").Err; err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case s := <-ch:
			if s == nil {
				return dbus.ErrClosed
			}
			if s.Path != path || s.Name != ssPrompt+"Completed" || len(s.Body) == 0 {
				continue
			}
			if dismissed, ok := s.Body[0].(bool); !ok || dismissed {
				return errors.New("keyring: not unlocked")
			}
			return nil
		}
	}
}

func (c *secrets) unlock(ctx context.Context, path dbus.ObjectPath) error {
	var done []dbus.ObjectPath
	var prompt dbus.ObjectPath
	if err := c.call(ctx, ssPath, ssService+"Unlock", []dbus.ObjectPath{path}).Store(&done, &prompt); err != nil {
		return err
	}
	return c.prompt(ctx, prompt)
}

// attributes are go-keyring's, so every version of Beluga finds every entry.
func attributes(account string) map[string]string {
	return map[string]string{"username": account, "service": service}
}

// search finds the entries of account in every collection, those in the preferred ones first.
func (c *secrets) search(ctx context.Context, account string) (unlocked, locked []dbus.ObjectPath, err error) {
	if err := c.call(ctx, ssPath, ssService+"SearchItems", attributes(account)).Store(&unlocked, &locked); err != nil {
		return nil, nil, err
	}
	pref, _ := c.preferred(ctx)
	rank := func(p dbus.ObjectPath) int {
		for i, col := range pref {
			if inside(p, col) {
				return i
			}
		}
		return len(pref)
	}
	byRank := func(a, b dbus.ObjectPath) int { return rank(a) - rank(b) }
	slices.SortStableFunc(unlocked, byRank)
	slices.SortStableFunc(locked, byRank)
	return unlocked, locked, nil
}

func inside(item, collection dbus.ObjectPath) bool {
	return strings.HasPrefix(string(item), string(collection)+"/")
}

// Get implements keyring.Keyring. It finds an entry wherever it is, trusted or not, and the user may be asked to
// unlock it: without it the data of an encrypted install can't be opened. An entry that can be read without a question is
// read without one.
func (k Keyring) Get(account string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), promptTimeout)
	defer cancel()
	c, err := k.dial(ctx)
	if err != nil {
		return "", err
	}
	defer func() { _ = c.Close() }()
	v, err := c.find(ctx, account)
	if !errors.Is(err, keyring.ErrNotFound) {
		return v, err
	}
	// Some keyrings don't look into a locked collection.
	cols, err := c.preferred(ctx)
	if err != nil {
		return "", err
	}
	for _, col := range cols {
		if locked, lerr := property[bool](ctx, c, col, ssCollection, "Locked"); lerr != nil || !locked {
			continue
		}
		if uerr := c.unlock(ctx, col); uerr != nil {
			return "", uerr // no, or no answer: not the next question
		}
		if v, ferr := c.find(ctx, account); !errors.Is(ferr, keyring.ErrNotFound) {
			return v, ferr
		}
	}
	return "", keyring.ErrNotFound
}

func (c *secrets) find(ctx context.Context, account string) (string, error) {
	unlocked, locked, err := c.search(ctx, account)
	if err != nil {
		return "", err
	}
	err = keyring.ErrNotFound
	for _, item := range unlocked {
		v, rerr := c.read(ctx, item)
		if rerr == nil {
			return v, nil
		}
		err = rerr
	}
	for _, item := range locked {
		if uerr := c.unlock(ctx, item); uerr != nil {
			return "", uerr // no, or no answer: not the next question
		}
		v, rerr := c.read(ctx, item)
		if rerr == nil {
			return v, nil
		}
		err = rerr
	}
	return "", err
}

// Set implements keyring.Keyring, for a passphrase the user knows (--remember-passphrase): any keyring will do.
func (k Keyring) Set(account, value string) error { return zalando.Set(service, account, value) }

// Delete implements keyring.Keyring.
func (k Keyring) Delete(account string) error {
	ctx, cancel := context.WithTimeout(context.Background(), promptTimeout)
	defer cancel()
	c, err := k.dial(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()
	unlocked, locked, err := c.search(ctx, account)
	if err != nil {
		return err
	}
	for _, item := range locked {
		if err := c.unlock(ctx, item); err != nil {
			return err
		}
	}
	for _, item := range append(unlocked, locked...) {
		var prompt dbus.ObjectPath
		if err := c.call(ctx, item, ssItem+"Delete").Store(&prompt); err != nil {
			return err
		}
		if err := c.prompt(ctx, prompt); err != nil {
			return err
		}
	}
	return nil
}

// Durable implements keyring.Keyring: the login collection, or else the default one, of a known program (provider), if
// it is unlocked. Nothing here makes the keyring ask anything: properties are read, and Unlock is never called.
func (k Keyring) Durable() (_ keyring.Store, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), opTimeout)
	defer cancel()
	c, err := k.dial(ctx)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			_ = c.Close()
		}
	}()
	identify := k.identify
	if identify == nil {
		identify = func(ctx context.Context, conn *dbus.Conn, owner string) (string, error) {
			return provider(ctx, conn, owner, "/proc")
		}
	}
	if _, err := identify(ctx, c.conn, c.owner); err != nil {
		return nil, err
	}
	cols, err := c.preferred(ctx)
	if err != nil {
		return nil, unavailable("no collections", err)
	}
	for _, col := range cols {
		name := strings.TrimPrefix(string(col), collectionBase)
		if col == sessionPath || name == string(col) || strings.Contains(name, "/") {
			continue
		}
		if locked, lerr := property[bool](ctx, c, col, ssCollection, "Locked"); lerr == nil && !locked {
			return &store{secrets: c, collection: col}, nil
		}
	}
	return nil, unavailable("no permanent, unlocked collection", nil)
}

// store implements keyring.Store: one collection of one owner of the service, by its own path and not by an alias.
type store struct {
	*secrets
	collection dbus.ObjectPath
}

// Set implements keyring.Store.
func (s *store) Set(account, value string) error {
	ctx, cancel := context.WithTimeout(context.Background(), opTimeout)
	defer cancel()
	session, err := s.session(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = s.call(ctx, session, ssSession+"Close").Err }()
	properties := map[string]dbus.Variant{
		ssItem + "Label":      dbus.MakeVariant("Beluga: key that opens your contacts and messages"),
		ssItem + "Attributes": dbus.MakeVariant(attributes(account)),
	}
	v := secret{Session: session, Parameters: []byte{}, Value: []byte(value), ContentType: "text/plain; charset=utf8"}
	var item, prompt dbus.ObjectPath
	if err := s.call(ctx, s.collection, ssCollection+"CreateItem", properties, v, true).Store(&item, &prompt); err != nil {
		return err
	}
	if prompt != noPath { // it was locked meanwhile; the question is never shown
		_ = s.call(ctx, prompt, ssPrompt+"Dismiss").Err
		return unavailable("locked", nil)
	}
	if !inside(item, s.collection) {
		_ = s.call(ctx, item, ssItem+"Delete").Err
		return unavailable("kept elsewhere", nil)
	}
	return nil
}

// items are the collection's own entries of account.
func (s *store) items(ctx context.Context, account string) ([]dbus.ObjectPath, error) {
	var found []dbus.ObjectPath
	err := s.call(ctx, s.collection, ssCollection+"SearchItems", attributes(account)).Store(&found)
	return slices.DeleteFunc(found, func(p dbus.ObjectPath) bool { return !inside(p, s.collection) }), err
}

// Get implements keyring.Store.
func (s *store) Get(account string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), opTimeout)
	defer cancel()
	found, err := s.items(ctx, account)
	if err != nil {
		return "", err
	}
	if len(found) == 0 {
		return "", keyring.ErrNotFound
	}
	if locked, err := property[bool](ctx, s.secrets, found[0], ssItem, "Locked"); err != nil || locked {
		return "", unavailable("locked", err)
	}
	return s.read(ctx, found[0])
}

// Delete implements keyring.Store.
func (s *store) Delete(account string) error {
	ctx, cancel := context.WithTimeout(context.Background(), opTimeout)
	defer cancel()
	found, err := s.items(ctx, account)
	if err != nil {
		return err
	}
	for _, item := range found {
		var prompt dbus.ObjectPath
		if err := s.call(ctx, item, ssItem+"Delete").Store(&prompt); err != nil {
			return err
		}
		if prompt != noPath {
			_ = s.call(ctx, prompt, ssPrompt+"Dismiss").Err
			return unavailable("locked", nil)
		}
	}
	return nil
}
