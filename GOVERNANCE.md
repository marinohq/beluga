# Governance

## Today: one maintainer

Beluga is maintained by one person, its author, who started it as a thesis project. The maintainer decides what goes
in, reviews and merges pull requests, makes releases, and handles security and conduct reports. On GitHub the
maintainers are the [`@marinohq/maintainers`](https://github.com/orgs/marinohq/teams/maintainers) team, which owns
all the code (`.github/CODEOWNERS`).

## How decisions are made

- Small fixes: a pull request, reviewed and merged by a maintainer.
- Features, protocol changes and anything that touches privacy: an issue first, discussed in the open, then a pull
  request ([CONTRIBUTING.md](CONTRIBUTING.md)). The maintainer makes the final call and says why.
- Architecture decisions are written down as ADRs in [`docs/adr/`](docs/adr/).
- Some things are not up for a vote: no servers, no telemetry, no custom crypto, users configure nothing
  ([`docs/standards/product.md`](docs/standards/product.md)).

## Becoming a maintainer

Someone who has made good contributions over a few months, reviews others' work and knows the project's rules can be
invited to the maintainers team. When there are two or more maintainers, decisions that can't be settled in review
are made by consensus of the maintainers, and this file is updated to say how.

## If the maintainer steps away

The code is MIT licensed and stays available to fork. Before stepping away, the maintainer will say so in the README
and either hand the project to a contributor willing to carry it on or mark the repository as archived.
