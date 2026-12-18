<!-- Title: Conventional Commit style, e.g. "feat(desktop): send files by drag and drop". -->

## What and why

<!-- What changes, and why. Link the issue: "Closes #123". Features and big changes need an agreed issue first. -->

## How it was tested

<!-- Commands you ran and what they showed (make check, e2e, a manual run on two machines, …). -->

## Checklist

- [ ] Lint and tests pass locally (`make check`, or the parts for what I touched) and CI is green
- [ ] New behaviour has tests; a fix has a test that fails without it
- [ ] App-protocol change? `spec/app-protocol.md`, `spec/vectors/`, Go and Python all updated together (or not a protocol change)
- [ ] Screenshots, if it changes what people see (made-up names and messages only)
- [ ] Docs, `PRIVACY.md` and `docs/threat-model.md` match the code
- [ ] `CHANGELOG.md` updated under `[Unreleased]` (if a user would notice)
- [ ] Nothing logs keys, message text, invites or peer IPs; no secrets, build output or caches committed
- [ ] I can explain every part of this change, including anything an AI tool helped write (CONTRIBUTING.md)
