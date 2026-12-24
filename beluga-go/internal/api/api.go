package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/marinohq/beluga/beluga-go/internal/config"
	"github.com/marinohq/beluga/beluga-go/internal/node"
	"github.com/marinohq/beluga/beluga-go/internal/store"
	"github.com/marinohq/beluga/beluga-go/internal/update"
)

// MaxLine is the longest accepted JSON-RPC line (spec/local-api.md).
const MaxLine = 1 << 20

// JSON-RPC error codes (spec/local-api.md, Errors).
const (
	CodeParse          = -32700
	CodeInvalidRequest = -32600
	CodeMethodNotFound = -32601
	CodeInvalidParams  = -32602
	CodeNode           = 1
	CodeFileGone       = 2
	CodeNoKeyring      = 3
	CodeWaiting        = 4 // contact.add: the inviter isn't reachable yet; the node keeps trying
)

const ttlMin, ttlMax = 60, 30 * 86400

// Error is a JSON-RPC error object.
type Error struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return e.Message }

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *Error          `json:"error,omitempty"`
}

// Node is what the API needs from a node.
type Node interface {
	Info() map[string]any
	CreateInvite(ttl time.Duration, maxHints int) (string, error)
	AddContact(ctx context.Context, uri, name string) (contact, error)
	Adding() []map[string]any
	CancelAdding(short string) ([]map[string]any, error)
	Contacts() []map[string]any
	Safety(ref string) (map[string]any, error)
	RemoveContact(ctx context.Context, ref string) (map[string]any, error)
	ExportBackup(ctx context.Context, path string) (map[string]any, error)
	Protect(ctx context.Context, passphrase string) (map[string]any, error)
	Verify(ctx context.Context, ref string, verified bool) (contact, error)
	Rename(ctx context.Context, ref, name string) (contact, error)
	Nearby() map[string]any
	SetNearby(ctx context.Context, on bool) (map[string]any, error)
	SendChat(ctx context.Context, ref, text string) (map[string]any, error)
	Send(ctx context.Context, ref string, d node.Draft) (map[string]any, error)
	React(ctx context.Context, ref, id, emoji string) (map[string]any, error)
	Edit(ctx context.Context, ref, id, text string) (map[string]any, error)
	DeleteForBoth(ctx context.Context, ref, id string) (map[string]any, error)
	Receipts() bool
	SetReceipts(ctx context.Context, on bool) (map[string]any, error)
	History(ref string, before []byte, limit int) (messages []map[string]any, more bool, err error)
	ReadChat(ctx context.Context, ref, id string) (map[string]any, error)
	DeleteMessage(ctx context.Context, ref, id string) (map[string]any, error)
	Search(ctx context.Context, ref, query string, limit int) (messages []map[string]any, more bool, err error)
	SendFile(ctx context.Context, ref, path string) (map[string]any, error)
	SendFileAs(ctx context.Context, ref, path, kind string, durationMS uint64) (map[string]any, error)
	SendFileClean(ctx context.Context, ref, path, kind string, durationMS uint64) (map[string]any, error)
	RetryFile(ctx context.Context, ref, id string) (map[string]any, error)
	AcceptFile(transfer string, accept bool) (map[string]any, error)
	SetName(name string) (string, error)
	SetPicture(portrait, path *string) (map[string]any, error)
	Picture(hash string) (map[string]any, error)
	ShareSet(dir *string) (map[string]any, error)
	ShareAllow(ref string, allow bool) (map[string]any, error)
	ShareStatus() map[string]any
	ShareStat(ctx context.Context, ref, path string) (any, error)
	ShareList(ctx context.Context, ref, path string, offset uint64) (map[string]any, error)
	ShareGet(ctx context.Context, ref, path string) (map[string]any, error)
	Subscribe() (<-chan node.Event, func())
	CheckUpdate(ctx context.Context) (update.Result, error)
}

type contact = map[string]any

// Adapt wraps *node.Node so it satisfies Node.
func Adapt(n *node.Node) Node { return adapter{n} }

type adapter struct{ n *node.Node }

func (a adapter) Info() map[string]any { return a.n.Info() }
func (a adapter) CheckUpdate(ctx context.Context) (update.Result, error) {
	return a.n.CheckUpdate(ctx)
}
func (a adapter) CreateInvite(ttl time.Duration, maxHints int) (string, error) {
	return a.n.CreateInviteN(ttl, maxHints)
}

func (a adapter) AddContact(ctx context.Context, uri, name string) (contact, error) {
	c, err := a.n.AddContact(ctx, uri, name)
	if err != nil {
		return nil, err
	}
	return a.n.View(c), nil
}

func (a adapter) Adding() []map[string]any { return a.n.Adding() }

func (a adapter) CancelAdding(short string) ([]map[string]any, error) { return a.n.CancelAdding(short) }

func (a adapter) Contacts() []map[string]any {
	cs := a.n.Store().Contacts()
	out := make([]map[string]any, 0, len(cs))
	for i := range cs {
		out = append(out, a.n.View(cs[i]))
	}
	return out
}

func (a adapter) Safety(ref string) (map[string]any, error) { return a.n.Safety(ref) }

func (a adapter) RemoveContact(ctx context.Context, ref string) (map[string]any, error) {
	return a.n.RemoveContact(ctx, ref)
}

func (a adapter) ExportBackup(ctx context.Context, path string) (map[string]any, error) {
	return a.n.ExportBackup(ctx, path)
}

func (a adapter) Protect(ctx context.Context, passphrase string) (map[string]any, error) {
	return a.n.Protect(ctx, passphrase)
}

func (a adapter) Verify(ctx context.Context, ref string, verified bool) (contact, error) {
	c, err := a.n.Verify(ctx, ref, verified)
	if err != nil {
		return nil, err
	}
	return a.n.View(c), nil
}

func (a adapter) Rename(ctx context.Context, ref, name string) (contact, error) {
	c, err := a.n.Rename(ctx, ref, name)
	if err != nil {
		return nil, err
	}
	return a.n.View(c), nil
}

func (a adapter) Nearby() map[string]any { return a.n.Nearby() }

func (a adapter) SetNearby(ctx context.Context, on bool) (map[string]any, error) {
	if err := a.n.SetNearby(ctx, on); err != nil {
		return nil, err
	}
	return a.n.Nearby(), nil
}

func (a adapter) SendChat(ctx context.Context, ref, text string) (map[string]any, error) {
	m, err := a.n.SendChat(ctx, ref, text)
	if err != nil {
		return nil, err
	}
	return m.Public(), nil
}

func publicOf(m node.Message, err error) (map[string]any, error) {
	if err != nil {
		return nil, err
	}
	return m.Public(), nil
}

func (a adapter) Send(ctx context.Context, ref string, d node.Draft) (map[string]any, error) {
	return publicOf(a.n.Send(ctx, ref, d))
}

func (a adapter) React(ctx context.Context, ref, id, emoji string) (map[string]any, error) {
	return publicOf(a.n.React(ctx, ref, id, emoji))
}

func (a adapter) Edit(ctx context.Context, ref, id, text string) (map[string]any, error) {
	return publicOf(a.n.Edit(ctx, ref, id, text))
}

func (a adapter) DeleteForBoth(ctx context.Context, ref, id string) (map[string]any, error) {
	return publicOf(a.n.DeleteForBoth(ctx, ref, id))
}

func (a adapter) Receipts() bool { return a.n.Receipts() }

func (a adapter) SetReceipts(ctx context.Context, on bool) (map[string]any, error) {
	return a.n.SetReceipts(ctx, on)
}

// maxHistory is the most messages in one chat.history answer, and maxHistoryBytes their size on the line, so that an
// answer always fits in MaxLine (one message can't exceed the rest: 16 KiB of text, at most 6 bytes per byte).
const (
	maxHistory      = 1000
	maxHistoryBytes = 900 << 10
	maxSearch       = 200 // chat.search
	maxQuery        = 256 // bytes
)

func (a adapter) ReadChat(ctx context.Context, ref, id string) (map[string]any, error) {
	return a.n.ReadChat(ctx, ref, id)
}

func (a adapter) DeleteMessage(ctx context.Context, ref, id string) (map[string]any, error) {
	return a.n.DeleteMessage(ctx, ref, id)
}

func (a adapter) Search(ctx context.Context, ref, query string, limit int) ([]map[string]any, bool, error) {
	ms, more, err := a.n.Search(ctx, ref, query, limit, fitsOneAnswer())
	return public(ms), more, err
}

// fitsOneAnswer accepts messages until an answer is full.
func fitsOneAnswer() func(node.Message) bool {
	size := 0
	return func(m node.Message) bool {
		size += len(encodeLine(m.Public()))
		return size <= maxHistoryBytes
	}
}

func public(ms []node.Message) []map[string]any {
	out := make([]map[string]any, 0, len(ms))
	for _, m := range ms {
		out = append(out, m.Public())
	}
	return out
}

func (a adapter) History(ref string, before []byte, limit int) ([]map[string]any, bool, error) {
	ms, more, err := a.n.HistoryPage(ref, before, limit, fitsOneAnswer())
	return public(ms), more, err
}

func (a adapter) SendFile(ctx context.Context, ref, path string) (map[string]any, error) {
	return a.n.SendFile(ctx, ref, path)
}

func (a adapter) SendFileAs(ctx context.Context, ref, path, kind string, durationMS uint64) (map[string]any, error) {
	return a.n.SendFileAs(ctx, ref, path, kind, durationMS)
}

func (a adapter) SendFileClean(ctx context.Context, ref, path, kind string, durationMS uint64) (map[string]any, error) {
	return a.n.SendFileClean(ctx, ref, path, kind, durationMS)
}

func (a adapter) RetryFile(ctx context.Context, ref, id string) (map[string]any, error) {
	return a.n.RetryFile(ctx, ref, id)
}

func (a adapter) AcceptFile(transfer string, accept bool) (map[string]any, error) {
	return a.n.AcceptFile(transfer, accept)
}
func (a adapter) SetName(name string) (string, error) { return a.n.SetName(name) }

// SetPicture sets a portrait or makes a picture from the user's file; exactly one of them is given.
func (a adapter) SetPicture(portrait, path *string) (map[string]any, error) {
	var err error
	switch {
	case (portrait == nil) == (path == nil):
		return nil, &Error{CodeInvalidParams, "expected portrait or path"}
	case portrait != nil:
		err = a.n.SetPortrait(*portrait)
	default:
		err = a.n.SetPictureFile(*path)
	}
	if err != nil {
		return nil, err
	}
	info := a.n.Info()
	return map[string]any{"portrait": info["portrait"], "picture": info["picture"]}, nil
}

// Picture returns a profile picture by hash, base64 in JSON.
func (a adapter) Picture(hash string) (map[string]any, error) {
	data, err := a.n.Picture(hash)
	if err != nil {
		return nil, err
	}
	return map[string]any{"data": data}, nil
}
func (a adapter) ShareSet(dir *string) (map[string]any, error) { return a.n.ShareSet(dir) }
func (a adapter) ShareAllow(ref string, allow bool) (map[string]any, error) {
	return a.n.ShareAllow(ref, allow)
}
func (a adapter) ShareStatus() map[string]any { return a.n.ShareStatus() }
func (a adapter) ShareStat(ctx context.Context, ref, path string) (any, error) {
	return a.n.ShareStat(ctx, ref, path)
}

func (a adapter) ShareList(ctx context.Context, ref, path string, offset uint64) (map[string]any, error) {
	return a.n.ShareList(ctx, ref, path, offset)
}

func (a adapter) ShareGet(ctx context.Context, ref, path string) (map[string]any, error) {
	return a.n.ShareGet(ctx, ref, path)
}

func (a adapter) Subscribe() (<-chan node.Event, func()) { return a.n.Subscribe() }

// Server serves the local API on a unix socket.
type Server struct {
	n  Node
	ln net.Listener
	wg sync.WaitGroup
}

// Listen creates the socket at path, readable only by this user (listen_*.go), replacing a stale one.
func Listen(ctx context.Context, n Node, path string) (*Server, error) {
	if len(path) > config.MaxSocketPath {
		return nil, fmt.Errorf("api: socket path longer than %d bytes; use a shorter --data", config.MaxSocketPath)
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("api: %w", err)
	}
	ln, err := listenPrivate(ctx, path)
	if err != nil {
		return nil, fmt.Errorf("api: %w", err)
	}
	return &Server{n: n, ln: ln}, nil
}

// Serve accepts clients until ctx is done. Each client runs in a goroutine owned by Serve,
// which waits for all of them before returning.
func (s *Server) Serve(ctx context.Context) error {
	go func() {
		<-ctx.Done()
		_ = s.ln.Close()
	}()
	defer s.wg.Wait()
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("api: accept: %w", err)
		}
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			s.handle(ctx, conn)
		}()
	}
}

// Path is the socket path.
func (s *Server) Path() string { return filepath.Clean(s.ln.Addr().String()) }

func (s *Server) handle(ctx context.Context, conn net.Conn) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		<-ctx.Done()
		_ = conn.Close()
	}()
	sc := bufio.NewScanner(conn)
	sc.Buffer(make([]byte, 64*1024), MaxLine)
	write := func(r response) error {
		_, err := conn.Write(encodeResponse(r))
		return err
	}
	for sc.Scan() {
		resp, subscribe := s.answer(ctx, sc.Bytes())
		if err := write(resp); err != nil {
			return
		}
		if subscribe {
			s.stream(ctx, conn)
			return
		}
	}
}

// answer runs one request line. subscribe says that the client gets events from now on.
func (s *Server) answer(ctx context.Context, line []byte) (resp response, subscribe bool) {
	resp = response{JSONRPC: "2.0", ID: json.RawMessage("null")}
	var req request
	if err := json.Unmarshal(line, &req); err != nil {
		resp.Error = &Error{CodeParse, "parse error"}
		return resp, false
	}
	if len(req.ID) > 0 {
		resp.ID = req.ID
	}
	if req.JSONRPC != "2.0" || req.Method == "" {
		resp.Error = &Error{CodeInvalidRequest, "invalid request"}
		return resp, false
	}
	if req.Method == "events.subscribe" {
		resp.Result = map[string]any{}
		return resp, true
	}
	result, err := s.call(ctx, req.Method, req.Params)
	if err != nil {
		var rpcErr *Error
		if !errors.As(err, &rpcErr) {
			rpcErr = nodeError(err)
		}
		resp.Error = rpcErr
		return resp, false
	}
	resp.Result = result
	return resp, false
}

// encodeLine is v as one line of JSON, without Go's HTML escapes (they would make six bytes of every "<"). Nil if v
// can't be encoded.
func encodeLine(v any) []byte {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		slog.Debug("api: encode", "err", err)
		return nil
	}
	return b.Bytes()
}

// encodeResponse is r as a line of at most MaxLine bytes: a client may close on a longer one, so an answer that
// doesn't fit becomes an error.
func encodeResponse(r response) []byte {
	line := encodeLine(r)
	if line == nil || len(line) > MaxLine {
		r.Result, r.Error = nil, &Error{CodeNode, "the answer is too large"}
		line = encodeLine(r)
	}
	return line
}

func (s *Server) stream(ctx context.Context, w io.Writer) {
	events, cancel := s.n.Subscribe()
	defer cancel()
	for {
		select {
		case <-ctx.Done():
			return
		case ev := <-events:
			if _, err := w.Write(encodeLine(map[string]any{"jsonrpc": "2.0", "method": "event", "params": ev})); err != nil {
				return
			}
		}
	}
}

// nodeError maps node failures to code 1, or to the code of a known one. Only ErrUser messages are shown; anything else may
// carry addresses, so it is logged at debug level and replaced by a generic message.
func nodeError(err error) *Error {
	if errors.Is(err, node.ErrUser) {
		msg := err.Error()
		if len(msg) > len("node: ") {
			msg = msg[len("node: "):]
		}
		switch {
		case errors.Is(err, node.ErrFileGone):
			return &Error{CodeFileGone, msg}
		case errors.Is(err, node.ErrNoKeyring):
			return &Error{CodeNoKeyring, msg}
		case errors.Is(err, node.ErrWaiting):
			return &Error{CodeWaiting, msg}
		}
		return &Error{CodeNode, msg}
	}
	slog.Debug("api: internal error", "err", err)
	return &Error{CodeNode, "internal error"}
}

type params struct {
	TTL      *int   `json:"ttl_s"`
	MaxHints *int   `json:"max_hints"`
	URI      string `json:"uri"`
	Name     string `json:"name"`
	Contact  string `json:"contact"`
	Text     string `json:"text"`
	Path     string `json:"path"`
	Allow    *bool  `json:"allow"`
	// contact.verify
	Verified *bool  `json:"verified"`
	Offset   *int64 `json:"offset"`
	// chat.search
	Query string `json:"query"`
	// chat.history
	Before string `json:"before"`
	Limit  *int   `json:"limit"`
	// file.send: what the file is (spec §5.7), and a voice message's or video's length
	Kind       string  `json:"kind"`
	DurationMS *uint64 `json:"duration_ms"`
	Clean      bool    `json:"clean"` // a photo or a video goes as a copy without its hidden details
	// file.retry
	ID string `json:"id"`
	// file.accept
	Transfer string `json:"transfer"`
	Accept   *bool  `json:"accept"`
	// identity.protect
	Passphrase string `json:"passphrase"`
	// nearby.set, receipts.set
	On *bool `json:"on"`
	// chat.send (replies and stickers), chat.react, chat.delete
	ReplyTo string `json:"reply_to"`
	Sticker *struct {
		Pack  *uint64 `json:"pack"`
		Index *uint64 `json:"index"`
	} `json:"sticker"`
	Emoji *string `json:"emoji"`
	For   string  `json:"for"`
}

func need(field, v string) error {
	if v == "" {
		return &Error{CodeInvalidParams, field + ": expected a non-empty string"}
	}
	return nil
}

func (s *Server) call(ctx context.Context, method string, raw json.RawMessage) (any, error) {
	var p params
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, &Error{CodeInvalidParams, "invalid params"}
		}
	}
	switch method {
	case "node.info":
		return s.n.Info(), nil
	case "update.check":
		res, err := s.n.CheckUpdate(ctx)
		if err != nil {
			return nil, &Error{CodeNode, "couldn't check for updates: no connection to GitHub"}
		}
		return res, nil
	case "invite.create":
		ttl := 86400
		if p.TTL != nil {
			ttl = *p.TTL
		}
		if ttl < ttlMin || ttl > ttlMax {
			return nil, &Error{CodeInvalidParams, fmt.Sprintf("ttl_s: expected %d..%d", ttlMin, ttlMax)}
		}
		maxHints := 0
		if p.MaxHints != nil {
			if *p.MaxHints < 1 || *p.MaxHints > 16 {
				return nil, &Error{CodeInvalidParams, "max_hints: expected 1..16"}
			}
			maxHints = *p.MaxHints
		}
		uri, err := s.n.CreateInvite(time.Duration(ttl)*time.Second, maxHints)
		if err != nil {
			return nil, err
		}
		return map[string]any{"uri": uri}, nil
	case "contact.add":
		if err := need("uri", p.URI); err != nil {
			return nil, err
		}
		return s.n.AddContact(ctx, p.URI, p.Name)
	case "contact.list":
		return map[string]any{"contacts": s.n.Contacts()}, nil
	case "contact.pending":
		return map[string]any{"pending": s.n.Adding()}, nil
	case "contact.cancel":
		if err := need("contact", p.Contact); err != nil {
			return nil, err
		}
		pending, err := s.n.CancelAdding(p.Contact)
		if err != nil {
			return nil, err
		}
		return map[string]any{"pending": pending}, nil
	case "contact.safety":
		if err := need("contact", p.Contact); err != nil {
			return nil, err
		}
		return s.n.Safety(p.Contact)
	case "contact.remove":
		if err := need("contact", p.Contact); err != nil {
			return nil, err
		}
		return s.n.RemoveContact(ctx, p.Contact)
	case "contact.verify":
		if err := need("contact", p.Contact); err != nil {
			return nil, err
		}
		if p.Verified == nil {
			return nil, &Error{CodeInvalidParams, "verified: expected a boolean"}
		}
		return s.n.Verify(ctx, p.Contact, *p.Verified)
	case "contact.rename":
		if err := errors.Join(need("contact", p.Contact), need("name", p.Name)); err != nil {
			return nil, &Error{CodeInvalidParams, err.Error()}
		}
		return s.n.Rename(ctx, p.Contact, p.Name)
	case "nearby.get":
		return s.n.Nearby(), nil
	case "nearby.set":
		if p.On == nil {
			return nil, &Error{CodeInvalidParams, "on: expected a boolean"}
		}
		return s.n.SetNearby(ctx, *p.On)
	case "backup.export":
		if err := need("path", p.Path); err != nil {
			return nil, err
		}
		return s.n.ExportBackup(ctx, p.Path)
	case "identity.protect":
		return s.n.Protect(ctx, p.Passphrase)
	case "chat.send":
		if err := need("contact", p.Contact); err != nil {
			return nil, err
		}
		d := node.Draft{Text: p.Text}
		switch {
		case p.Sticker != nil && p.Text != "":
			return nil, &Error{CodeInvalidParams, "text or sticker, not both"}
		case p.Sticker != nil:
			if p.Sticker.Pack == nil || p.Sticker.Index == nil {
				return nil, &Error{CodeInvalidParams, "sticker: expected {pack, index}"}
			}
			d.Sticker = &store.Sticker{Pack: *p.Sticker.Pack, Index: *p.Sticker.Index}
		case p.Text == "":
			return nil, &Error{CodeInvalidParams, "text: expected a non-empty string"}
		}
		if p.ReplyTo != "" {
			id, err := hex.DecodeString(p.ReplyTo)
			if err != nil || len(id) != 16 {
				return nil, &Error{CodeInvalidParams, "reply_to: expected a message id"}
			}
			d.ReplyTo = id
		}
		return s.n.Send(ctx, p.Contact, d)
	case "chat.react":
		if err := errors.Join(need("contact", p.Contact), need("id", p.ID)); err != nil {
			return nil, &Error{CodeInvalidParams, err.Error()}
		}
		if p.Emoji == nil {
			return nil, &Error{CodeInvalidParams, "emoji: expected a string (\"\" removes the reaction)"}
		}
		return s.n.React(ctx, p.Contact, p.ID, *p.Emoji)
	case "chat.edit":
		if err := errors.Join(need("contact", p.Contact), need("id", p.ID), need("text", p.Text)); err != nil {
			return nil, &Error{CodeInvalidParams, err.Error()}
		}
		return s.n.Edit(ctx, p.Contact, p.ID, p.Text)
	case "receipts.get":
		return map[string]any{"on": s.n.Receipts()}, nil
	case "receipts.set":
		if p.On == nil {
			return nil, &Error{CodeInvalidParams, "on: expected a boolean"}
		}
		return s.n.SetReceipts(ctx, *p.On)
	case "chat.history":
		if err := need("contact", p.Contact); err != nil {
			return nil, err
		}
		limit := maxHistory
		if p.Limit != nil {
			limit = *p.Limit
		}
		if limit < 1 || limit > maxHistory {
			return nil, &Error{CodeInvalidParams, fmt.Sprintf("limit: expected 1..%d", maxHistory)}
		}
		var before []byte
		if p.Before != "" {
			var err error
			if before, err = hex.DecodeString(p.Before); err != nil {
				return nil, &Error{CodeInvalidParams, "before: expected a message id"}
			}
		}
		ms, more, err := s.n.History(p.Contact, before, limit)
		if err != nil {
			return nil, err
		}
		return map[string]any{"messages": ms, "more": more}, nil
	case "chat.read":
		if err := need("contact", p.Contact); err != nil {
			return nil, err
		}
		return s.n.ReadChat(ctx, p.Contact, p.ID)
	case "chat.delete":
		if err := errors.Join(need("contact", p.Contact), need("id", p.ID)); err != nil {
			return nil, &Error{CodeInvalidParams, err.Error()}
		}
		switch p.For {
		case "", "me":
			return s.n.DeleteMessage(ctx, p.Contact, p.ID)
		case "both":
			return s.n.DeleteForBoth(ctx, p.Contact, p.ID)
		}
		return nil, &Error{CodeInvalidParams, `for: expected "me" or "both"`}
	case "chat.search":
		limit := 50
		if p.Limit != nil {
			limit = *p.Limit
		}
		if limit < 1 || limit > maxSearch {
			return nil, &Error{CodeInvalidParams, fmt.Sprintf("limit: expected 1..%d", maxSearch)}
		}
		if len(p.Query) < 1 || len(p.Query) > maxQuery {
			return nil, &Error{CodeInvalidParams, fmt.Sprintf("query: expected 1..%d bytes", maxQuery)}
		}
		ms, more, err := s.n.Search(ctx, p.Contact, p.Query, limit)
		if err != nil {
			return nil, err
		}
		return map[string]any{"messages": ms, "more": more}, nil
	case "file.send":
		if err := errors.Join(need("contact", p.Contact), need("path", p.Path)); err != nil {
			return nil, &Error{CodeInvalidParams, err.Error()}
		}
		var dur uint64
		if p.DurationMS != nil {
			dur = *p.DurationMS
		}
		if p.Clean {
			return s.n.SendFileClean(ctx, p.Contact, p.Path, p.Kind, dur)
		}
		return s.n.SendFileAs(ctx, p.Contact, p.Path, p.Kind, dur)
	case "file.retry":
		if err := errors.Join(need("contact", p.Contact), need("id", p.ID)); err != nil {
			return nil, &Error{CodeInvalidParams, err.Error()}
		}
		return s.n.RetryFile(ctx, p.Contact, p.ID)
	case "file.accept":
		if err := need("transfer", p.Transfer); err != nil {
			return nil, err
		}
		if p.Accept == nil {
			return nil, &Error{CodeInvalidParams, "accept: expected a boolean"}
		}
		return s.n.AcceptFile(p.Transfer, *p.Accept)
	case "profile.set":
		var pp struct {
			Name *string `json:"name"`
		}
		_ = json.Unmarshal(raw, &pp) //nolint:errcheck // raw already parsed as params above
		if pp.Name == nil {
			return nil, &Error{CodeInvalidParams, "name: expected a string"}
		}
		name, err := s.n.SetName(*pp.Name)
		if err != nil {
			return nil, err
		}
		return map[string]any{"name": name}, nil
	case "profile.picture":
		var pp struct {
			Portrait *string `json:"portrait"`
			Path     *string `json:"path"`
		}
		_ = json.Unmarshal(raw, &pp) //nolint:errcheck // raw already parsed as params above
		return s.n.SetPicture(pp.Portrait, pp.Path)
	case "picture.get":
		var pp struct {
			Picture string `json:"picture"`
		}
		_ = json.Unmarshal(raw, &pp) //nolint:errcheck // raw already parsed as params above
		if err := need("picture", pp.Picture); err != nil {
			return nil, err
		}
		return s.n.Picture(pp.Picture)
	case "share.set":
		var sp struct {
			Path *string `json:"path"`
		}
		_ = json.Unmarshal(raw, &sp) //nolint:errcheck // raw already parsed as params above
		if sp.Path != nil && *sp.Path == "" {
			return nil, &Error{CodeInvalidParams, "path: expected a non-empty string or null"}
		}
		return s.n.ShareSet(sp.Path)
	case "share.allow":
		if err := need("contact", p.Contact); err != nil {
			return nil, err
		}
		if p.Allow == nil {
			return nil, &Error{CodeInvalidParams, "allow: expected a boolean"}
		}
		return s.n.ShareAllow(p.Contact, *p.Allow)
	case "share.status":
		return s.n.ShareStatus(), nil
	case "share.stat", "share.list", "share.get":
		if err := need("contact", p.Contact); err != nil {
			return nil, err
		}
		if method == "share.get" {
			if err := need("path", p.Path); err != nil {
				return nil, err
			}
			return s.n.ShareGet(ctx, p.Contact, p.Path)
		}
		if method == "share.stat" {
			return s.n.ShareStat(ctx, p.Contact, p.Path)
		}
		var off uint64
		if p.Offset != nil {
			if *p.Offset < 0 {
				return nil, &Error{CodeInvalidParams, "offset: expected a non-negative integer"}
			}
			off = uint64(*p.Offset)
		}
		return s.n.ShareList(ctx, p.Contact, p.Path, off)
	}
	return nil, &Error{CodeMethodNotFound, "unknown method " + method}
}

// Dispatch runs one API method in-process, for an app that holds the node itself (Android, beluga-go/mobile) and
// so has no socket. It has the same methods, checks and error codes as the socket; events.subscribe is not one of
// them (the caller subscribes with Node.Subscribe).
func Dispatch(ctx context.Context, n Node, method string, params json.RawMessage) (any, error) {
	if method == "events.subscribe" {
		return nil, &Error{CodeMethodNotFound, "events.subscribe is not available in-process"}
	}
	s := &Server{n: n}
	res, err := s.call(ctx, method, params)
	if err != nil {
		var rpcErr *Error
		if !errors.As(err, &rpcErr) {
			rpcErr = nodeError(err)
		}
		return nil, rpcErr
	}
	return res, nil
}
