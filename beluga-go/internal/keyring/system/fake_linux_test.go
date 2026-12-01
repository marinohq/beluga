package system

import (
	"bufio"
	"context"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/marinohq/beluga/beluga-go/internal/keyring"
)

// realHome is for the go command only (its caches).
var realHome string

// No test here may reach the session bus of whoever runs it, whatever the environment says.
func TestMain(m *testing.M) {
	if os.Getenv(helperEnv) != "" {
		helper()
		return
	}
	dir, err := os.MkdirTemp("", "bgk")
	if err != nil {
		panic(err)
	}
	realHome = os.Getenv("HOME")
	for k, v := range map[string]string{
		"DBUS_SESSION_BUS_ADDRESS": "unix:path=" + filepath.Join(dir, "no-bus"),
		"XDG_RUNTIME_DIR":          dir, "HOME": dir,
	} {
		if err := os.Setenv(k, v); err != nil {
			panic(err)
		}
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

// startBus runs a dbus-daemon of the test's own: its own socket, and no service files, so it can't start a keyring.
func startBus(t *testing.T) string {
	t.Helper()
	daemon, err := exec.LookPath("dbus-daemon")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("CI must have dbus-daemon")
		}
		t.Skip("needs dbus-daemon")
	}
	dir, err := os.MkdirTemp("", "bgb") // short: the socket path is limited
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	conf := filepath.Join(dir, "conf")
	if err := os.WriteFile(conf, []byte(`<busconfig><type>session</type><listen>unix:path=`+dir+`/bus</listen><auth>EXTERNAL</auth>
<policy context="default"><allow send_destination="*" eavesdrop="true"/><allow eavesdrop="true"/><allow own="*"/></policy></busconfig>`), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(context.Background(), daemon, "--config-file="+conf, "--nofork", "--print-address=1") //nolint:gosec // the system's
	cmd.Env = []string{"HOME=" + dir, "XDG_RUNTIME_DIR=" + dir}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(line)
}

type fakeItem struct {
	col   dbus.ObjectPath
	attrs map[string]string
	value string
}

// fakeService is a Secret Service. Its fields say what it holds and how it behaves.
type fakeService struct {
	conn *dbus.Conn

	mu        sync.Mutex // guards everything below
	locked    map[dbus.ObjectPath]bool
	def       dbus.ObjectPath
	items     map[dbus.ObjectPath]*fakeItem
	next      int
	unlisted  dbus.ObjectPath // a collection that answers but isn't in Collections
	hides     bool            // a locked collection isn't searched
	dismiss   bool            // the user says no to every question
	silent    bool            // the user doesn't answer
	misplaces dbus.ObjectPath // new items land here
	asks      dbus.ObjectPath // CreateItem in this collection wants a question answered
	unlocks   int             // Unlock calls
	shown     int             // questions the user saw
	dismissed int             // questions taken back unseen
	prompts   map[dbus.ObjectPath][]dbus.ObjectPath
}

func col(name string) dbus.ObjectPath { return dbus.ObjectPath(collectionBase + name) }

// startFake serves the collections, all unlocked, with def as the default one.
func startFake(t *testing.T, addr string, def string, names ...string) *fakeService {
	t.Helper()
	conn, err := dbus.Connect(addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	f := &fakeService{
		conn: conn, locked: map[dbus.ObjectPath]bool{}, def: noPath,
		items: map[dbus.ObjectPath]*fakeItem{}, prompts: map[dbus.ObjectPath][]dbus.ObjectPath{},
	}
	if def != "" {
		f.def = col(def)
	}
	for _, n := range names {
		f.locked[col(n)] = false
	}
	for iface, v := range map[string]any{
		ssService: (*fakeServiceAPI)(f), ssCollection: (*fakeCollectionAPI)(f), ssItem: (*fakeItemAPI)(f),
		ssPrompt: (*fakePromptAPI)(f), ssSession: fakeSessionAPI{}, busCall + "Properties.": (*fakePropertiesAPI)(f),
	} {
		if err := conn.ExportSubtree(v, ssPath, strings.TrimSuffix(iface, ".")); err != nil {
			t.Fatal(err)
		}
	}
	f.own(t)
	return f
}

func (f *fakeService) own(t *testing.T) {
	t.Helper()
	if r, err := f.conn.RequestName(ssName, dbus.NameFlagDoNotQueue); err != nil || r != dbus.RequestNameReplyPrimaryOwner {
		t.Fatalf("%v %v", r, err)
	}
}

func (f *fakeService) set(fn func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn()
}

// put adds an entry of account.
func (f *fakeService) put(collection, account, value string) {
	f.set(func() { f.add(col(collection), attributes(account), value) })
}

func (f *fakeService) add(c dbus.ObjectPath, attrs map[string]string, value string) dbus.ObjectPath {
	f.next++
	p := dbus.ObjectPath(fmt.Sprintf("%s/i%d", c, f.next))
	f.items[p] = &fakeItem{col: c, attrs: attrs, value: value}
	return p
}

// where lists the collections that hold account.
func (f *fakeService) where(account string) (out []string) {
	f.set(func() {
		for _, it := range f.items {
			if it.attrs["username"] == account {
				out = append(out, strings.TrimPrefix(string(it.col), collectionBase))
			}
		}
	})
	return out
}

func (f *fakeService) count() (n int) { f.set(func() { n = len(f.items) }); return n }

// quiet fails the test if the user was asked something, or could have been.
func (f *fakeService) quiet(t *testing.T) {
	t.Helper()
	f.set(func() {
		if f.unlocks != 0 || f.shown != 0 {
			t.Errorf("%d unlocks, %d questions", f.unlocks, f.shown)
		}
	})
}

func (f *fakeService) ask(paths ...dbus.ObjectPath) dbus.ObjectPath {
	f.next++
	p := dbus.ObjectPath(fmt.Sprintf("%s/prompt/p%d", ssPath, f.next))
	f.prompts[p] = paths
	return p
}

// search returns the matching items, optionally of one collection.
func (f *fakeService) search(attrs map[string]string, only dbus.ObjectPath) (unlocked, locked []dbus.ObjectPath) {
	unlocked, locked = []dbus.ObjectPath{}, []dbus.ObjectPath{}
	for _, p := range slices.Sorted(maps.Keys(f.items)) {
		it := f.items[p]
		match := only == "" || it.col == only
		for k, v := range attrs {
			match = match && it.attrs[k] == v
		}
		switch {
		case !match || (f.locked[it.col] && f.hides):
		case f.locked[it.col]:
			locked = append(locked, p)
		default:
			unlocked = append(unlocked, p)
		}
	}
	return unlocked, locked
}

func dbusErr(name string) *dbus.Error {
	return dbus.NewError("org.freedesktop.Secret.Error."+name, nil)
}

type fakeServiceAPI fakeService

func (a *fakeServiceAPI) OpenSession(algorithm string, _ dbus.Variant) (dbus.Variant, dbus.ObjectPath, *dbus.Error) {
	if algorithm != "plain" {
		return dbus.Variant{}, noPath, dbusErr("NotSupported")
	}
	return dbus.MakeVariant(""), ssPath + "/session/s1", nil
}

func (a *fakeServiceAPI) SearchItems(attrs map[string]string) (unlocked, locked []dbus.ObjectPath, _ *dbus.Error) {
	f := (*fakeService)(a)
	f.set(func() { unlocked, locked = f.search(attrs, "") })
	return unlocked, locked, nil
}

func (a *fakeServiceAPI) ReadAlias(name string) (p dbus.ObjectPath, _ *dbus.Error) {
	f := (*fakeService)(a)
	p = noPath
	if name == "default" {
		f.set(func() { p = f.def })
	}
	return p, nil
}

func (a *fakeServiceAPI) Unlock(paths []dbus.ObjectPath) (done []dbus.ObjectPath, prompt dbus.ObjectPath, _ *dbus.Error) {
	f := (*fakeService)(a)
	done, prompt = []dbus.ObjectPath{}, noPath
	f.set(func() {
		f.unlocks++
		var todo []dbus.ObjectPath
		for _, p := range paths {
			c := p
			if it := f.items[p]; it != nil {
				c = it.col
			}
			if f.locked[c] {
				todo = append(todo, c)
			} else {
				done = append(done, p)
			}
		}
		if len(todo) > 0 {
			prompt = f.ask(todo...)
		}
	})
	return done, prompt, nil
}

type fakeCollectionAPI fakeService

func (a *fakeCollectionAPI) SearchItems(m dbus.Message, attrs map[string]string) (out []dbus.ObjectPath, _ *dbus.Error) {
	f := (*fakeService)(a)
	f.set(func() {
		unlocked, locked := f.search(attrs, m.Headers[dbus.FieldPath].Value().(dbus.ObjectPath))
		out = append(unlocked, locked...)
	})
	return out, nil
}

func (a *fakeCollectionAPI) CreateItem(m dbus.Message, props map[string]dbus.Variant, s secret, _ bool) (item, prompt dbus.ObjectPath, derr *dbus.Error) {
	f := (*fakeService)(a)
	c := m.Headers[dbus.FieldPath].Value().(dbus.ObjectPath)
	item, prompt = noPath, noPath
	f.set(func() {
		if f.locked[c] {
			derr = dbusErr("IsLocked")
			return
		}
		if f.asks == c {
			prompt = f.ask()
			return
		}
		if f.misplaces != "" {
			c = f.misplaces
		}
		attrs, _ := props[ssItem+"Attributes"].Value().(map[string]string)
		item = f.add(c, attrs, string(s.Value))
	})
	return item, prompt, derr
}

type fakeItemAPI fakeService

func (a *fakeItemAPI) GetSecret(m dbus.Message, session dbus.ObjectPath) (s secret, derr *dbus.Error) {
	f := (*fakeService)(a)
	f.set(func() {
		it := f.items[m.Headers[dbus.FieldPath].Value().(dbus.ObjectPath)]
		switch {
		case it == nil:
			derr = dbusErr("NoSuchObject")
		case f.locked[it.col]:
			derr = dbusErr("IsLocked")
		default:
			s = secret{Session: session, Parameters: []byte{}, Value: []byte(it.value), ContentType: "text/plain"}
		}
	})
	return s, derr
}

func (a *fakeItemAPI) Delete(m dbus.Message) (dbus.ObjectPath, *dbus.Error) {
	f := (*fakeService)(a)
	f.set(func() { delete(f.items, m.Headers[dbus.FieldPath].Value().(dbus.ObjectPath)) })
	return noPath, nil
}

type fakePromptAPI fakeService

func (a *fakePromptAPI) Prompt(m dbus.Message, _ string) *dbus.Error {
	f := (*fakeService)(a)
	p := m.Headers[dbus.FieldPath].Value().(dbus.ObjectPath)
	var no, silent bool
	f.set(func() {
		f.shown++
		if silent = f.silent; silent {
			return
		}
		if no = f.dismiss; !no {
			for _, c := range f.prompts[p] {
				f.locked[c] = false
			}
		}
	})
	if silent {
		return nil
	}
	go func() {
		time.Sleep(20 * time.Millisecond) // the user answers later
		_ = f.conn.Emit(p, ssPrompt+"Completed", no, dbus.MakeVariant([]dbus.ObjectPath{}))
	}()
	return nil
}

func (a *fakePromptAPI) Dismiss() *dbus.Error {
	f := (*fakeService)(a)
	f.set(func() { f.dismissed++ })
	return nil
}

type fakeSessionAPI struct{}

func (fakeSessionAPI) Close() *dbus.Error { return nil }

type fakePropertiesAPI fakeService

func (a *fakePropertiesAPI) Get(m dbus.Message, iface, name string) (v dbus.Variant, derr *dbus.Error) {
	f := (*fakeService)(a)
	p := m.Headers[dbus.FieldPath].Value().(dbus.ObjectPath)
	f.set(func() {
		switch it := f.items[p]; {
		case name == "Collections":
			all := slices.Sorted(maps.Keys(f.locked))
			v = dbus.MakeVariant(slices.DeleteFunc(all, func(c dbus.ObjectPath) bool { return c == f.unlisted }))
		case name == "Locked" && it != nil && iface+"." == ssItem:
			v = dbus.MakeVariant(f.locked[it.col])
		case name == "Locked" && iface+"." == ssCollection && slices.Contains(slices.Collect(maps.Keys(f.locked)), p):
			v = dbus.MakeVariant(f.locked[p])
		default:
			derr = dbusErr("NoSuchObject")
		}
	})
	return v, derr
}

// known is a keyring on the bus at addr whose program is on the list.
func known(addr string) Keyring {
	return Keyring{address: addr, identify: func(context.Context, *dbus.Conn, string) (string, error) { return "KWallet", nil }}
}

// unknown is one whose program isn't.
func unknown(addr string) Keyring {
	return Keyring{address: addr, identify: func(context.Context, *dbus.Conn, string) (string, error) {
		return "", keyring.ErrUnavailable
	}}
}
