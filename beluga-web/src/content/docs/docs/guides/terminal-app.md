---
title: Use the terminal app
description: beluga-tui, the full-screen terminal app you can use with the mouse alone, plus a plain mode for screen readers.
sidebar: { order: 4 }
---

`beluga-tui` is a terminal app for your contacts and conversations. It talks to your running node, the Go node or
the Python node, the same way the `beluga` command does.

```sh
belugad &          # your node (see "Run a node")
beluga-tui         # the app; --data DIR if your node uses another data folder
```

## Everything is clickable

You never need to learn a shortcut. Click a contact to open the conversation, click the message box to type, and
click **Send**. The bar at the top opens everything else:

| Click, or press | Does |
|-----------------|------|
| **F1 Help** | what you can do, and the keys in effect |
| **F2 Invite** | makes a one-time invite link; **Copy link**, or **Show QR code** for a friend next to you |
| **F3 Add contact** | paste the link a friend sent you |
| **F4 Settings** | colour theme, clock, notifications, keys, contact list |
| **F5 All actions** | a searchable list of everything (also ctrl+p) |
| **F10 Quit** | leaves the app; your node keeps running |

Above the conversation are **Send file** (type a path, or drag a file from your file manager into the window),
**Verify** (compare your safety number) and **Remove**. Clicking outside a dialog closes it, so you are never stuck
in one. Short messages such as "Invite link copied" appear in the top-right corner and go away by themselves; click
one to close it, or to open the chat it is about.

A filled dot (●) next to a contact means your node is connected to them right now; a hollow one (○) means offline.
Messages to an offline contact wait and go when they come back.

To copy text with the mouse while the app runs, hold **Shift** as you drag. `beluga-tui --no-mouse` hands the mouse
back to the terminal.

## Themes

Pick one in **Settings**: click a theme to try it at once, then **Save**. The app ships with `terminal` (your
terminal's own colours, the default), `mono`, `high-contrast`, `balu` and `balu-light`, Catppuccin (latte, frappé,
macchiato, mocha), Nord, Gruvbox (dark, light), Dracula, Tokyo Night, Solarized (dark, light), Rosé Pine (main, dawn),
Everforest, Kanagawa and One Dark. Setting `NO_COLOR` selects `mono`.

Make your own as a file in `~/.config/beluga/themes/`, starting from any built-in theme and changing only what you
want:

```toml
# ~/.config/beluga/themes/mine.toml
inherit = "nord"
accent  = "#ff9900"   # also: base, surface, border, focus, text, muted, me, good, warn, bad
```

Then choose it with `theme = "mine"` (below) or `beluga-tui --theme mine`. The app warns if a colour is hard to read
on the background.

## Keys

The menu keys (F1–F5, F10) work everywhere. For the rest choose a set in **Settings**: `default`, `vim` (j k, g G,
i to write, / to search, Esc back to the list) or `emacs` (C-n C-p, M-x, C-g). Help shows the keys that are really in
effect. In the message box, Enter sends and Alt+Enter starts a new line.

## Notifications

By default a new message shows in the corner of the window. In **Settings → New messages** you can also get desktop
notifications while the window is in the background. They say "New message from Alice" without the text, because
they can show on a locked screen; turn on **Message text in desktop notifications** if you want it. They work in
kitty, Ghostty, foot, GNOME Terminal and other VTE terminals, WezTerm and iTerm2; elsewhere the terminal rings its
bell. Inside tmux, set `allow-passthrough on`.

## Plain mode for screen readers

```sh
beluga-tui --plain
```

Plain mode draws nothing: it prints one line when something happens ("alice: see you at 8", "bob is online", "alice
wants to send you notes.txt (30.0 MiB). Type /accept 1 or /decline 1") and reads one line at a time. Anything you type
is a message to the current contact; commands start with `/`:

```
/contacts   /to NAME   /history   /invite   /add LINK [NAME]
/verify NAME [yes]   /remove NAME yes   /file PATH   /accept N   /decline N   /help   /quit
```

A name can be shortened to any unique start of it. Set `accessible = true` (below) to always start in plain mode.

## Settings file

Settings saves `~/.config/beluga/tui.toml`; you can also edit it (`beluga-tui --print-paths` shows where it is).

```toml
version     = 1
theme       = "catppuccin-mocha"
clock       = "24h"         # or "12h"
notify      = "app"         # "off", "app", "desktop"
notify_text = false
keymap      = "default"     # "vim", "emacs"
sidebar     = "normal"      # "narrow", "hidden"
mouse       = true
accessible  = false

[keys]                      # rebind any action, e.g.:
send = ["ctrl+s"]
```

A misspelt setting or a key bound twice is reported when the app starts, with what to fix.
