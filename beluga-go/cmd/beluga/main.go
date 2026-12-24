// Command beluga is the CLI client for a running node (belugad or `beluga run` in beluga-py).
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/marinohq/beluga/beluga-go/internal/api"
	"github.com/marinohq/beluga/beluga-go/internal/client"
	"github.com/marinohq/beluga/beluga-go/internal/config"
	"github.com/marinohq/beluga/beluga-go/internal/version"
)

const usage = `usage: beluga [--data DIR] [--json] <command> [args]

commands:
  version                 print version
  update                  check whether a newer Beluga is out, and show what changed in it
  info [--verbose]        show your name and Beluga ID (--verbose: keys and addresses)
  name [NAME]             show or set the name your new contacts see ("" clears it)
  invite [--ttl SECONDS]  create a one-time invite link
  add URI [--name NAME]   add a contact from an invite link (default name: the one they chose)
  contacts                list contacts
  backup FILE             save an encrypted backup (identity, contacts, history); prints its recovery code once
  protect [--passphrase-file FILE]
                          encrypt this computer's identity and history: with a key in the system keyring, or your own
                          passphrase (you then need it at every start)
  remove CONTACT          remove a contact and your conversation with them (they need a new invite to return)
  verify CONTACT [--yes|--undo]
                          show the safety number to compare with a contact; --yes once it matches
  send CONTACT TEXT       send a chat message (it waits if the contact is offline)
  history CONTACT         show messages with a contact ("waiting" until they're delivered)
  file CONTACT PATH [--original]  send a file (a photo or video without where and when it was taken; --original keeps that)
  accept|decline ID       answer a contact's offer of a large file (see events)
  share set DIR           share a folder, read-only (off for everyone until you allow someone)
  share off               stop sharing
  share allow|deny CONTACT
                          let a contact browse your shared folder, or stop it
  share status            show the shared folder and who may browse it
  share ls CONTACT [PATH] list a folder in a contact's share
  share get CONTACT PATH  download a file from a contact's share
  events                  follow live events (Ctrl-C to stop)
  call METHOD [PARAMS]    call a local API method (spec/local-api.md) with a JSON object; prints the JSON answer
  bench chat|file CONTACT [--count N] [--concurrency C] [--size BYTES]
                          time many API calls on open connections; prints one JSON line (testbed/bench.sh)
`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	fs := flag.NewFlagSet("beluga", flag.ContinueOnError)
	fs.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	data := fs.String("data", config.DefaultDataDir(), "data directory")
	asJSON := fs.Bool("json", false, "print raw JSON results")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	rest := fs.Args()
	if len(rest) == 0 {
		fs.Usage()
		os.Exit(2)
	}
	cmd, rest := rest[0], rest[1:]
	if cmd == "version" {
		fmt.Println(version.Version)
		return nil
	}
	if cmd == "bench" {
		return runBench(*data, rest)
	}
	method, params, show, err := parse(cmd, rest)
	if err != nil {
		return err
	}
	c, err := api.Dial(config.SocketPath(*data))
	if err != nil {
		return errors.New("no node running for this data directory (start belugad)")
	}
	defer func() { _ = c.Close() }()
	names := newNames(*data)
	if cmd == "events" {
		if err := c.Subscribe(); err != nil {
			return err
		}
		for {
			ev, err := c.Next()
			if err != nil {
				return err
			}
			if *asJSON {
				printJSON(ev)
			} else {
				printEvent(ev, names)
			}
		}
	}
	var result map[string]any
	if method == "chat.history" { // in as many answers as it takes
		who, _ := params["contact"].(string)
		ms, err := client.Pages(c, who, func(m map[string]any) string { id, _ := m["id"].(string); return id })
		if err != nil {
			return plain(err, params)
		}
		all := make([]any, len(ms))
		for i, m := range ms {
			all[i] = m
		}
		result = map[string]any{"messages": all}
	} else if err := c.Call(method, params, &result); err != nil {
		return plain(err, params)
	}
	if *asJSON {
		printJSON(result)
	} else {
		show(result, names)
	}
	return nil
}

// plain turns a node error into words for people: no "peer" and no protocol terms (design rule 2).
func plain(err error, params map[string]any) error {
	who, _ := params["contact"].(string)
	if who == "" {
		who = "Your contact"
	}
	switch msg := err.Error(); {
	case strings.Contains(msg, "peer unreachable"):
		return fmt.Errorf("%s isn't reachable right now. Try again when they are online", who)
	case strings.Contains(msg, "message not delivered"):
		return fmt.Errorf("the message didn't reach %s; try again", who)
	case strings.Contains(msg, "peer declined the file"):
		return fmt.Errorf("%s declined the file", who)
	}
	return err
}

// names maps short IDs to contact names, read once from the node (and refreshed when a contact is added).
type names struct {
	data string
	m    map[string]string
}

func newNames(data string) *names {
	n := &names{data: data}
	n.refresh()
	return n
}

func (n *names) refresh() {
	n.m = map[string]string{}
	c, err := api.Dial(config.SocketPath(n.data))
	if err != nil {
		return
	}
	defer func() { _ = c.Close() }()
	var r struct {
		Contacts []map[string]any `json:"contacts"`
	}
	if c.Call("contact.list", nil, &r) != nil {
		return
	}
	for _, x := range r.Contacts {
		short, _ := x["short"].(string)
		name, _ := x["name"].(string)
		n.m[short] = name
	}
}

// of returns the name for a short ID, or the ID itself for someone unknown.
func (n *names) of(short any) string {
	s, _ := short.(string)
	if name := n.m[s]; name != "" {
		return name
	}
	return s
}

type shower func(map[string]any, *names)

func parse(cmd string, args []string) (string, map[string]any, shower, error) {
	need := func(n int) error {
		if len(args) < n {
			return fmt.Errorf("%s: missing arguments (see beluga --help)", cmd)
		}
		return nil
	}
	switch cmd {
	case "call":
		if err := need(1); err != nil {
			return "", nil, nil, err
		}
		var params map[string]any
		if len(args) > 1 {
			if err := json.Unmarshal([]byte(args[1]), &params); err != nil || params == nil {
				return "", nil, nil, errors.New("call: PARAMS must be a JSON object")
			}
		}
		return args[0], params, func(r map[string]any, _ *names) { printJSON(r) }, nil
	case "update":
		return "update.check", nil, func(r map[string]any, _ *names) {
			cur, _ := r["current"].(string)
			latest, _ := r["latest"].(string)
			newer, _ := r["newer"].(bool)
			switch {
			case latest == "":
				fmt.Println("no release found")
			case newer:
				fmt.Printf("Beluga %s is out (you have %s)\n", latest, cur)
				if notes, _ := r["notes"].(string); notes != "" {
					fmt.Printf("\n%s\n\n", notes)
				}
				url, _ := r["url"].(string)
				fmt.Println("get it:", url)
			case cur == "dev" || cur == "":
				fmt.Printf("this is a development build; the latest release is %s\n", latest)
			default:
				fmt.Printf("Beluga %s is the latest\n", cur)
			}
		}, nil
	case "info":
		fs := flag.NewFlagSet("info", flag.ContinueOnError)
		verbose := fs.Bool("verbose", false, "also show keys and addresses")
		if err := fs.Parse(args); err != nil {
			return "", nil, nil, err
		}
		return "node.info", nil, func(r map[string]any, _ *names) {
			name, _ := r["name"].(string)
			if name == "" {
				name = "(not set: beluga name \"Your Name\")"
			}
			fmt.Printf("name: %s\nBeluga ID: %v\ncontacts: %v\n", name, r["short"], r["contacts"])
			if *verbose {
				for _, k := range []string{"impl", "node_id", "public_key", "listen", "links"} {
					fmt.Printf("%s: %v\n", k, r[k])
				}
			}
		}, nil
	case "name":
		if len(args) == 0 {
			return "node.info", nil, func(r map[string]any, _ *names) { fmt.Println(r["name"]) }, nil
		}
		return "profile.set", map[string]any{"name": args[0]}, func(r map[string]any, _ *names) {
			if r["name"] == "" {
				fmt.Println("name cleared")
			} else {
				fmt.Printf("new contacts will see you as %v\n", r["name"])
			}
		}, nil
	case "accept", "decline":
		if err := need(1); err != nil {
			return "", nil, nil, err
		}
		yes := cmd == "accept"
		return "file.accept", map[string]any{"transfer": args[0], "accept": yes}, func(map[string]any, *names) {
			if yes {
				fmt.Println("accepted: the file is on its way (see events)")
			} else {
				fmt.Println("declined")
			}
		}, nil
	case "invite":
		fs := flag.NewFlagSet("invite", flag.ContinueOnError)
		ttl := fs.Int("ttl", 86400, "lifetime in seconds")
		if err := fs.Parse(args); err != nil {
			return "", nil, nil, err
		}
		return "invite.create", map[string]any{"ttl_s": *ttl}, func(r map[string]any, _ *names) { fmt.Println(r["uri"]) }, nil
	case "add":
		fs := flag.NewFlagSet("add", flag.ContinueOnError)
		name := fs.String("name", "", "local name for the contact")
		if err := need(1); err != nil {
			return "", nil, nil, err
		}
		if err := fs.Parse(args[1:]); err != nil {
			return "", nil, nil, err
		}
		return "contact.add", map[string]any{"uri": args[0], "name": *name}, func(r map[string]any, _ *names) {
			fmt.Printf("added %v. To be sure it's really them: beluga verify %q\n", r["name"], r["name"])
		}, nil
	case "backup":
		if err := need(1); err != nil {
			return "", nil, nil, err
		}
		abs, err := filepath.Abs(args[0])
		if err != nil {
			return "", nil, nil, err
		}
		return "backup.export", map[string]any{"path": abs}, func(r map[string]any, _ *names) {
			fmt.Printf("saved %v (%v contacts, %v messages)\n\n", r["path"], r["contacts"], r["messages"])
			fmt.Printf("Recovery code:\n\n  %v\n\n", r["recovery_code"])
			fmt.Println("Write it down and keep it apart from the file: it is the only way to open this backup,")
			fmt.Println("and it is shown only now. To restore on a new device: belugad --restore FILE")
		}, nil
	case "remove":
		if err := need(1); err != nil {
			return "", nil, nil, err
		}
		return "contact.remove", map[string]any{"contact": args[0]}, func(r map[string]any, _ *names) {
			fmt.Printf("removed %v and your conversation\n", r["name"])
		}, nil
	case "verify":
		if err := need(1); err != nil {
			return "", nil, nil, err
		}
		fs := flag.NewFlagSet("verify", flag.ContinueOnError)
		yes := fs.Bool("yes", false, "the numbers match: mark the contact verified")
		undo := fs.Bool("undo", false, "mark the contact unverified again")
		if err := fs.Parse(args[1:]); err != nil {
			return "", nil, nil, err
		}
		switch {
		case *yes && *undo:
			return "", nil, nil, errors.New("verify: --yes or --undo, not both")
		case *yes || *undo:
			return "contact.verify", map[string]any{"contact": args[0], "verified": *yes}, func(r map[string]any, _ *names) {
				if *yes {
					fmt.Printf("%v is verified\n", r["name"])
				} else {
					fmt.Printf("%v is no longer verified\n", r["name"])
				}
			}, nil
		}
		return "contact.safety", map[string]any{"contact": args[0]}, showSafety, nil
	case "contacts":
		return "contact.list", nil, func(r map[string]any, _ *names) {
			cs, _ := r["contacts"].([]any)
			if len(cs) == 0 {
				fmt.Println("no contacts yet: create an invite with `beluga invite` and send it to a friend")
			}
			for _, c := range cs {
				m, _ := c.(map[string]any)
				if m["verified"] == true {
					fmt.Printf("%v  (verified)\n", m["name"])
				} else {
					fmt.Printf("%v\n", m["name"])
				}
			}
		}, nil
	case "send":
		if err := need(2); err != nil {
			return "", nil, nil, err
		}
		return "chat.send", map[string]any{"contact": args[0], "text": args[1]}, func(r map[string]any, n *names) {
			if r["state"] == "pending" {
				fmt.Printf("%s isn't reachable right now. The message will go when they're online.\n", n.of(r["contact"]))
				return
			}
			fmt.Printf("delivered to %s\n", n.of(r["contact"]))
		}, nil
	case "protect":
		params := map[string]any{}
		if len(args) == 2 && args[0] == "--passphrase-file" {
			data, err := os.ReadFile(args[1]) //nolint:gosec // the user names this file on the command line
			if err != nil {
				return "", nil, nil, err
			}
			line, _, _ := strings.Cut(string(data), "\n")
			if params["passphrase"] = strings.TrimSuffix(line, "\r"); params["passphrase"] == "" {
				return "", nil, nil, errors.New("the passphrase file is empty")
			}
		} else if len(args) != 0 {
			return "", nil, nil, errors.New("usage: beluga protect [--passphrase-file FILE]")
		}
		return "identity.protect", params, func(r map[string]any, _ *names) {
			if r["protection"] == "keyring" {
				fmt.Println("protected: the key is in this computer's keyring. Make a backup (beluga backup FILE) in case it is lost.")
				return
			}
			fmt.Println("protected: from now on belugad needs your passphrase to start. There is no way in without it.")
		}, nil
	case "history":
		if err := need(1); err != nil {
			return "", nil, nil, err
		}
		return "chat.history", map[string]any{"contact": args[0]}, func(r map[string]any, n *names) {
			ms, _ := r["messages"].([]any)
			for _, x := range ms {
				m, _ := x.(map[string]any)
				who, note := n.of(m["contact"]), ""
				if m["outgoing"] == true {
					who = "me"
					switch m["state"] {
					case "pending", "waiting":
						note = "  (waiting)"
					case "sending":
						note = "  (sending)"
					case "failed":
						note = "  (not sent)"
					}
				}
				body := m["text"]
				if f, ok := m["file"].(map[string]any); ok {
					body = fmt.Sprintf("[file: %v, %s]", f["name"], size(f["size"]))
				}
				fmt.Printf("[%s] %v: %v%s\n", clock(m["sent_at_ms"]), who, body, note)
			}
		}, nil
	case "file":
		if err := need(2); err != nil {
			return "", nil, nil, err
		}
		fs := flag.NewFlagSet("file", flag.ContinueOnError)
		original := fs.Bool("original", false, "send a photo or video as it is, with where and when it was taken")
		if err := fs.Parse(args[2:]); err != nil {
			return "", nil, nil, err
		}
		if fs.NArg() != 0 {
			return "", nil, nil, errors.New("one file at a time: beluga file CONTACT PATH [--original]")
		}
		abs, err := filepath.Abs(args[1])
		if err != nil {
			return "", nil, nil, err
		}
		return "file.send", map[string]any{"contact": args[0], "path": abs, "clean": !*original}, func(r map[string]any, n *names) {
			if r["state"] == "waiting" {
				fmt.Printf("%s is offline: %v (%s) goes when they're back\n", n.of(r["contact"]), r["name"], size(r["size"]))
				return
			}
			fmt.Printf("sent %v (%s) to %s\n", r["name"], size(r["size"]), n.of(r["contact"]))
		}, nil
	case "share":
		return parseShare(args)
	case "events":
		return "events.subscribe", nil, nil, nil
	}
	return "", nil, nil, fmt.Errorf("unknown command %q (see beluga --help)", cmd)
}

func clock(ms any) string {
	f, _ := ms.(float64)
	return time.UnixMilli(client.BoundMS(f)).Format("15:04:05")
}

func printJSON(v any) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

// size renders a byte count for people.
func size(v any) string {
	f, _ := v.(float64)
	switch {
	case f >= 1<<30:
		return fmt.Sprintf("%.1f GB", f/(1<<30))
	case f >= 1<<20:
		return fmt.Sprintf("%.1f MB", f/(1<<20))
	case f >= 1<<10:
		return fmt.Sprintf("%.0f KB", f/(1<<10))
	}
	return fmt.Sprintf("%.0f bytes", f)
}

func printEvent(ev map[string]any, n *names) {
	switch ev["type"] {
	case "chat.message":
		m, _ := ev["message"].(map[string]any)
		fmt.Printf("[%s] %s: %v\n", clock(m["sent_at_ms"]), n.of(m["contact"]), m["text"])
	case "file.offer":
		fmt.Printf("%s wants to send you %v (%s). Answer with: beluga accept %v (or decline)\n",
			n.of(ev["contact"]), ev["name"], size(ev["size"]), ev["transfer"])
	case "file.done":
		if ev["direction"] == "in" {
			fmt.Printf("received %v (%s) from %s: %v\n", ev["name"], size(ev["size"]), n.of(ev["contact"]), ev["path"])
		} else {
			fmt.Printf("sent %v (%s) to %s\n", ev["name"], size(ev["size"]), n.of(ev["contact"]))
		}
	case "file.failed":
		if c, ok := ev["contact"]; ok {
			fmt.Printf("a file from %s didn't arrive\n", n.of(c))
		} else {
			fmt.Println("a file you sent didn't arrive")
		}
	case "contact.added":
		n.refresh()
		c, _ := ev["contact"].(map[string]any)
		fmt.Printf("new contact: %v\n", c["name"])
	case "chat.state":
		m, _ := ev["message"].(map[string]any)
		if m["state"] == "delivered" {
			fmt.Printf("delivered to %s: %v\n", n.of(m["contact"]), m["text"])
		}
	case "file.progress", "chat.sent":
	default:
		printJSON(ev)
	}
}

func parseShare(args []string) (string, map[string]any, shower, error) {
	if len(args) == 0 {
		return "", nil, nil, errors.New("share: missing subcommand (see beluga --help)")
	}
	sub, rest := args[0], args[1:]
	need := func(n int) error {
		if len(rest) < n {
			return fmt.Errorf("share %s: missing arguments (see beluga --help)", sub)
		}
		return nil
	}
	switch sub {
	case "set":
		if err := need(1); err != nil {
			return "", nil, nil, err
		}
		abs, err := filepath.Abs(rest[0])
		if err != nil {
			return "", nil, nil, err
		}
		return "share.set", map[string]any{"path": abs}, func(r map[string]any, _ *names) { fmt.Printf("sharing %v\n", r["root"]) }, nil
	case "off":
		return "share.set", map[string]any{"path": nil}, func(map[string]any, *names) { fmt.Println("not sharing") }, nil
	case "allow", "deny":
		if err := need(1); err != nil {
			return "", nil, nil, err
		}
		allow := sub == "allow"
		return "share.allow", map[string]any{"contact": rest[0], "allow": allow}, func(r map[string]any, n *names) {
			if allow {
				fmt.Printf("%s may browse\n", n.of(r["contact"]))
			} else {
				fmt.Printf("%s may not browse\n", n.of(r["contact"]))
			}
		}, nil
	case "status":
		return "share.status", nil, func(r map[string]any, _ *names) {
			root := r["root"]
			if root == nil {
				root = "(none)"
			}
			fmt.Printf("shared folder: %v\n", root)
			cs, _ := r["allowed"].([]any)
			for _, c := range cs {
				m, _ := c.(map[string]any)
				fmt.Printf("  %v\n", m["name"])
			}
		}, nil
	case "ls":
		if err := need(1); err != nil {
			return "", nil, nil, err
		}
		path := ""
		if len(rest) > 1 {
			path = rest[1]
		}
		return "share.list", map[string]any{"contact": rest[0], "path": path}, func(r map[string]any, _ *names) {
			es, _ := r["entries"].([]any)
			for _, x := range es {
				e, _ := x.(map[string]any)
				if e["dir"] == true {
					fmt.Printf("%v/\n", e["name"])
				} else {
					fmt.Printf("%v  (%v bytes)\n", e["name"], e["size"])
				}
			}
			if r["more"] == true {
				fmt.Println("… more entries (use --json and offset)")
			}
		}, nil
	case "get":
		if err := need(2); err != nil {
			return "", nil, nil, err
		}
		return "share.get", map[string]any{"contact": rest[0], "path": rest[1]}, func(r map[string]any, _ *names) {
			fmt.Printf("saved %v (%v bytes)\n", r["path"], r["size"])
		}, nil
	}
	return "", nil, nil, fmt.Errorf("share: unknown subcommand %q (see beluga --help)", sub)
}

// showSafety prints the safety number in two rows of six groups, and what to do with it (spec §1.2).
func showSafety(r map[string]any, _ *names) {
	groups := strings.Fields(fmt.Sprint(r["safety_number"]))
	fmt.Printf("Safety number with %v:\n\n", r["name"])
	for i := 0; i < len(groups); i += 6 {
		fmt.Printf("  %s\n", strings.Join(groups[i:min(i+6, len(groups))], " "))
	}
	fmt.Println()
	if r["verified"] == true {
		fmt.Println("You already verified this contact.")
		return
	}
	fmt.Printf("Compare it with %v, in person or on a call. If every digit matches, run\n  beluga verify %q --yes\n", r["name"], r["name"])
	fmt.Println("If it doesn't match, someone else may have used your invite: remove this contact (beluga remove) and swap a new invite in person.")
}
