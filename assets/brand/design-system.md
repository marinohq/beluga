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

## Colour roles

Every text and background pair meets WCAG AA (4.5:1). The desktop app defines the roles (`--bg`, `--panel`, `--text`,
`--muted`, `--accent`, `--on-accent`, …) on top of the palette for light and dark. Pure `belu-signal` is too light
for text on white; use the darker accent for text and filled buttons.
