package tui

import (
	"fmt"
	"slices"
	"strings"
)

// Keymaps bind keys to actions per context. The F-keys (F1–F5, F10) and ctrl+c are fixed in every preset, so the
// menu labels stay true; everything else comes from a preset and the user's [keys] overrides in tui.toml. Help is
// generated from the active map (lazygit's lesson: users must see the bindings that are really in effect).

type context int

const (
	ctxContacts context = iota // the contact list has focus
	ctxComposer                // the message box has focus
)

// Actions, with the context they work in and what Help calls them.
var actions = []struct {
	name, help string
	ctx        []context
}{
	{"up", "previous contact", []context{ctxContacts}},
	{"down", "next contact", []context{ctxContacts}},
	{"top", "first contact", []context{ctxContacts}},
	{"bottom", "last contact", []context{ctxContacts}},
	{"open", "write to the selected contact", []context{ctxContacts}},
	{"write", "go to the message box", []context{ctxContacts}},
	{"quit", "quit", []context{ctxContacts}},
	{"palette", "all actions (search)", []context{ctxContacts, ctxComposer}},
	{"focus", "switch between contacts and message box", []context{ctxContacts, ctxComposer}},
	{"send", "send the message", []context{ctxComposer}},
	{"back", "back to the contacts", []context{ctxComposer}},
	{"scroll_up", "scroll the chat up", []context{ctxContacts, ctxComposer}},
	{"scroll_down", "scroll the chat down", []context{ctxContacts, ctxComposer}},
	{"sidebar", "show or hide the contact list", []context{ctxContacts, ctxComposer}},
}

// Presets. Newline in the message box is alt+enter (or shift+enter) everywhere.
var keyPresets = map[string]map[string][]string{
	"default": {
		"up": {"up", "k"}, "down": {"down", "j"}, "top": {"home"}, "bottom": {"end"}, "open": {"enter", "right"},
		"write": {"i"}, "quit": {"q"}, "palette": {":", "ctrl+p"}, "focus": {"tab", "shift+tab"},
		"send": {"enter"}, "back": {"esc"}, "scroll_up": {"pgup"}, "scroll_down": {"pgdown"}, "sidebar": {"ctrl+b"},
	},
	"vim": {
		"up": {"k", "up"}, "down": {"j", "down"}, "top": {"g", "home"}, "bottom": {"G", "end"}, "open": {"l", "enter"},
		"write": {"i", "a"}, "quit": {"q"}, "palette": {"/", ":"}, "focus": {"tab"},
		"send": {"enter"}, "back": {"esc"}, "scroll_up": {"ctrl+u", "pgup"}, "scroll_down": {"ctrl+d", "pgdown"},
		"sidebar": {"ctrl+b"},
	},
	"emacs": {
		"up": {"ctrl+p", "up"}, "down": {"ctrl+n", "down"}, "top": {"alt+<", "home"}, "bottom": {"alt+>", "end"},
		"open": {"enter", "ctrl+f"}, "write": {"ctrl+o"}, "quit": {"ctrl+q"}, "palette": {"alt+x"},
		"focus": {"tab"}, "send": {"enter"}, "back": {"ctrl+g", "esc"}, "scroll_up": {"alt+v", "pgup"},
		"scroll_down": {"ctrl+v", "pgdown"}, "sidebar": {"ctrl+x"},
	},
}

// fixedKeys can't be rebound: the menu bar shows them.
var fixedKeys = []string{"f1", "f2", "f3", "f4", "f5", "f10", "ctrl+c"}

// KeymapNames lists the presets in display order.
func KeymapNames() []string { return []string{"default", "vim", "emacs"} }

// Keymap is a resolved key → action table per context.
type Keymap struct {
	Preset   string
	bindings map[string][]string           // action → keys
	lookup   map[context]map[string]string // context → key → action
}

// NewKeymap builds a keymap from a preset and overrides (action → keys). It reports unknown actions or presets,
// fixed keys, and two actions on one key in the same context.
func NewKeymap(preset string, overrides map[string][]string) (Keymap, error) {
	base, ok := keyPresets[preset]
	if preset == "" {
		preset, base, ok = "default", keyPresets["default"], true
	}
	if !ok {
		return Keymap{}, fmt.Errorf("no keymap %q (choose %s)", preset, strings.Join(KeymapNames(), ", "))
	}
	km := Keymap{Preset: preset, bindings: map[string][]string{}, lookup: map[context]map[string]string{}}
	for a, keys := range base {
		km.bindings[a] = slices.Clone(keys)
	}
	for a, keys := range overrides {
		if !slices.ContainsFunc(actions, func(x struct {
			name, help string
			ctx        []context
		}) bool {
			return x.name == a
		}) {
			return Keymap{}, fmt.Errorf("keys: no action %q (actions: %s)", a, strings.Join(actionNames(), ", "))
		}
		for _, k := range keys {
			if slices.Contains(fixedKeys, k) {
				return Keymap{}, fmt.Errorf("keys: %s is fixed (it is in the menu bar) and can't be bound to %s", k, a)
			}
		}
		km.bindings[a] = slices.Clone(keys)
	}
	for _, act := range actions {
		for _, c := range act.ctx {
			if km.lookup[c] == nil {
				km.lookup[c] = map[string]string{}
			}
			for _, k := range km.bindings[act.name] {
				if prev, dup := km.lookup[c][k]; dup && prev != act.name {
					return Keymap{}, fmt.Errorf("keys: %q is bound to both %s and %s", k, prev, act.name)
				}
				km.lookup[c][k] = act.name
			}
		}
	}
	return km, nil
}

func actionNames() []string {
	out := make([]string, len(actions))
	for i, a := range actions {
		out[i] = a.name
	}
	return out
}

// action returns the action bound to key in a context, or "".
func (k Keymap) action(c context, key string) string {
	if k.lookup == nil {
		k, _ = NewKeymap("default", nil)
	}
	return k.lookup[c][key]
}

// helpLines describes the active bindings, for the Help dialog.
func (k Keymap) helpLines() []string {
	if k.bindings == nil {
		k, _ = NewKeymap("default", nil)
	}
	var out []string
	for _, a := range actions {
		keys := k.bindings[a.name]
		if len(keys) == 0 {
			continue
		}
		out = append(out, fmt.Sprintf("%-18s %s", strings.Join(keys, " "), a.help))
	}
	return out
}
