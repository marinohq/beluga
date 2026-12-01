# Contact portraits

One Balu per contact: a pose and a colour picked from the contact's short ID, so a person looks the same in the desktop
and Android apps, after a rename and on every start. Only the ID goes in; nothing is stored or sent.

**A portrait is not proof of who someone is.** There are 56 combinations, so two contacts may share one, and anyone can
make an identity that gets the one they want. Never show it in the verification screen; the safety number is what proves
it. Don't take a hint of state from it either: whoever is offline is paler, and a dot and words say the rest.

- `*.svg`: drawn by `assets/tools/draw_portraits.py` from our own emotes, with props drawn there. Edit the script and
  run it again, don't edit the SVGs. Only flat `<path>` elements: the desktop uses the files, Android reads the paths.
- `portraits.json`: the poses, the colours behind them, and vectors that both apps test.
  Pose and colour come from a 32-bit hash of the short ID's UTF-8 bytes: FNV-1a, then `h = (h ^ h >>> 15) * 0x2c1b3c6d`,
  `h ^= h >>> 13`; pose `(h & 0xffff) % poses`, colour `(h >>> 16) % tints`. Adding a pose or colour changes everyone's.
- Poses that mean something elsewhere stay out: sleeping, sad, searching, signal, the key and the lock.
