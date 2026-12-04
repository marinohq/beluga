# Product rules: ease of use, privacy, security

Applies to every app and both nodes. Ease of use comes first, with privacy and security alongside it, never traded for
it. These rules extend the design rules in [ADR 0011](../adr/0011-design-rules.md). A change that breaks one is not
done.

## Ease of use

- **Nothing to configure.** Every feature works on first run with no settings, flags, port forwarding, VPN or
  account. If something only works after the user changes a setting, it isn't finished: automate it (the installer adds
  the firewall rule, the node finds its own route) or find another design.
- **Reaching a contact just works**, on the same network or not, behind any router or mobile carrier. The node tries
  every route by itself, fastest first ([ADR 0018](../adr/0018-reach-anyone-without-setup.md)). The interface never
  names a route, a port or an address.
- **No networking words in the interface.** No "relay", "NAT", "port", "peer ID" or "multiaddr". Say what happens for
  the person ("Waiting for Sam to come online", "Connected").
- **One install, one program.** A user downloads one file and opens it. No helper to start by hand, no terminal.
- **Errors say what to do next** in plain words, or say nothing when there is nothing to do. Waiting is normal, not
  an error (ADR 0011 rule 4).
- **Safe defaults, no switches.** Encryption, metadata hiding and contact-only relaying are on and can't be turned off
  by mistake (ADR 0011 rule 1).
- **Works for everyone:** both themes, 320 px phones to large screens, keyboard only, screen readers, reduced
  motion. Text is readable at 200 % zoom.

## Privacy

- **Strangers learn nothing they don't need.** Local, VPN and virtual-machine addresses go only to contacts, over
  authenticated streams. Identify, beacons and the DHT carry nothing that names the user.
- **Media leaves without its metadata.** Pictures and avatars are re-encoded on the device, which drops EXIF and GPS.
  Videos are sent without location tags where the container allows it.
- **No requests to anyone but contacts,** apart from the untrusted transport networks named in ADR 0018. No
  analytics, crash reports, link previews, remote fonts or update pings that reveal the user.
- **Invites carry as little as works.** An invite that can reach the inviter through an onion address needs no IP
  address at all.
- **Local data stays sealed:** the store is encrypted by default (ADR 0017). Nothing readable in temp folders, logs or
  the clipboard longer than needed.

## Security

- **Everything from the network is hostile** ([security standard](security.md)). Limits are checked before any
  allocation or decode.
- **Media is decoded with bounds.** Pixel count and file size are checked before decoding; SVG is never rendered
  inline. Videos play only when the user starts them, never autoplay, and only in formats the app allows.
- **No new attack surface without a reason** written in the pull request: new dependencies, codecs, listeners or
  permissions say what they cost and why nothing smaller works.
- **The installer, not the user,** grants what the app needs (firewall rule, code signing), so there is no prompt to
  click through.
