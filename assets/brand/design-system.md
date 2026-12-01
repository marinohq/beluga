# Beluga design system

One look for every Beluga surface: the desktop app, the docs site and the Android app. Colours come from the brand
sheet (`tokens.css`, generated). Type, spacing and shape are hand-written in `system.css`, mirrored in
`system.json` for the Android theme. Use the tokens; don't add new sizes in a component.

## Type roles

Two families. **Belu Hand** is the voice of Balu: big, short, friendly lines. Everything people read or act on is
the **system sans-serif**. Belu Hand lacks some punctuation, so it never carries sentences, names typed by users, or
numbers people compare.

| Role | Family | Size token | Weight | Used for |
|------|--------|------------|--------|----------|
| Display | Belu Hand | `4xl` | regular | welcome headline, landing hero |
| Title 1 | Belu Hand | `3xl` | regular | screen headings ("No contacts yet") |
| Title 2 | Belu Hand | `2xl` | regular | the app name in the sidebar |
| Title 3 | Belu Hand | `xl` | regular | dialog titles |
| Name | sans | `xl` | strong | the open conversation's heading (a contact's name) |
| Heading | sans | `base` | strong | section headings inside dialogs and pages ("Appearance") |
| Body | sans | `base` | regular | messages, explanations, buttons, inputs |
| Label | sans | `sm` | strong | form group labels (legends) |
| Caption | sans | `sm` | regular | timestamps, delivery states, help text under a field |
| Code | mono | `base` or `lg` | regular | safety numbers, invite links |

Belu Hand is for text the app writes. Anything a person typed (contact names, your own name, messages) stays in the
sans-serif, even in a heading, because it may contain characters Belu Hand can't draw.

## Spacing and shape

Spacing steps are 4 px apart at the default text size (`space-1` … `space-7`), in rem so the text-size setting scales
the whole layout. Controls use `radius-md`, dialogs `radius-lg`, badges and switches `radius-pill`.

## Colour roles and themes

Colours are semantic roles (`bg`, `panel`, `text`, `muted`, `accent`, `onAccent`, `inBubble`, `outBubble`, …), never
raw palette values in a component. Each theme in `themes/*.json` fills every role; the desktop page turns them into
CSS variables (`--bg`, `--on-accent`, …), Android into `Roles`, the TUI into Lip Gloss styles. The format, the role
table and the contrast gate (WCAG AA, 4.5:1 for text pairs) are in [`themes/README.md`](themes/README.md). Pure
`belu-signal` is too light for text on white; the Beluga themes use a darker accent for text and filled buttons.

## Motion

Motion says "this is new" or "this opened", nothing more. It must stay smooth on old laptops and cheap phones.

| Token | Value | Use |
|-------|-------|-----|
| `--belu-motion-fast` | 120 ms | hover and press, the switch knob, menus, anything leaving, theme change |
| `--belu-motion-base` | 180 ms | a dialog, a conversation or the picture viewer opening, a file offer or an error line coming in |
| `--belu-motion-slow` | 240 ms | a message arriving, the send button's plane, Balu on the welcome screens and with each step of protecting the computer, a screen push (Android) |
| `--belu-motion-moment` | 600 ms | Balu's hello when the very first contact is added, once |
| `--belu-ease-out` | `cubic-bezier(0.2, 0, 0, 1)` | everything entering |
| `--belu-ease-spring` | `cubic-bezier(0.3, 1.35, 0.5, 1)` | a message or the send button arriving: a hint of overshoot |
| `--belu-ease-in` | `cubic-bezier(0.3, 0, 1, 1)` | everything leaving (with `fast`) |

Android mirrors these in `Motion` (`ui/Theme.kt`), `system.json` in `motion_ms` and `ease`.

- Animate only `opacity` and `transform`. Never size, position, `box-shadow`, `filter`, `blur()` or
  `backdrop-filter`. No infinite animations; a waiting state is a static picture.
- One exception: a theme change may fade the colour of a few large surfaces (window, sidebar, header, composer, dialog)
  for `fast`, only while switching. Bubbles and text change at once, so the cost is the same for any conversation.
  Android fades one full-screen layer's opacity instead.
- A new message fades in, rises and grows from its tail corner, once; your own comes from the composer. History loading, switching conversations and batches of more than
  three messages don't animate.
- Never animated: the contact list order, unread badges, contact portraits and their dots, progress bars, the composer growing.
- Reduced motion (the system setting, or Settings > Appearance > Reduce motion) turns every animation off.
