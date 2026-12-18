# Security policy

Beluga is a privacy tool, so security reports matter more than any other kind. Thank you for taking the time.

## Reporting a vulnerability

**Please don't open a public issue, discussion or pull request for a security problem.**

Report it privately through GitHub: open the repository's **Security** tab and choose **Report a vulnerability**
([GitHub's guide](https://docs.github.com/en/code-security/security-advisories/guidance-on-reporting-and-writing-information-about-vulnerabilities/privately-reporting-a-security-vulnerability)).
Only the maintainers see the report.

Helpful to include:

- what an attacker can do, and what they need first (a contact relationship, the same network, a stolen invite, …);
- the affected part (app protocol, Go node, Python node, CLI, terminal app, desktop app, Android app, docs site) and the version
  or commit;
- steps to reproduce, or a proof of concept;
- whether you'd like to be credited, and how.

Never put real keys, invites or other people's data in a report.

## What happens next

This is a small project, so the times are goals, not promises:

- an acknowledgement within **7 days**;
- an assessment (accepted or not, and how severe) within **30 days**;
- a fix and a GitHub security advisory, crediting you if you want, coordinated with you. If no fix is ready after
  **90 days**, we agree a disclosure date together.

## Supported versions

Beluga hasn't had a 1.0 release. Fixes go into `main` and the latest release only.

| Version | Supported |
|---------|-----------|
| `main` and the latest release | yes |
| anything older | no |

## Checking a download

Every release lists its files' SHA-256 in `SHA256SUMS`, which the release workflow signs with
[cosign](https://docs.sigstore.dev/cosign/) (no key of ours to trust or lose: the signature names the workflow and the
tag, and is recorded in Sigstore's public log). In the folder with the files:

```sh
cosign verify-blob SHA256SUMS --bundle SHA256SUMS.sigstore.json \
  --certificate-identity-regexp '^https://github\.com/marinohq/beluga/\.github/workflows/release\.yml@refs/tags/v' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
sha256sum -c --ignore-missing SHA256SUMS
```

Or, with the GitHub CLI, one file's build provenance: `gh attestation verify <file> -R marinohq/beluga`. Each file
also has an SPDX SBOM beside it (`<file>.spdx.json`: what it is built from), and `beluga-<version>-source.spdx.json`
lists every locked dependency of what ships. Android apps are signed with our release key too (`apksigner verify
--print-certs`).

## Scope

In scope: the app protocol (`spec/`), both nodes (`beluga-go/`, `beluga-py/`), the local API, the CLI, the terminal
app, the desktop app, the Android app, and the release artifacts (binaries, Python packages, container images).

Out of scope: the testbed (`testbed/`) and the tailcat benchmark baseline, which are evaluation tools and never run as
part of a node; and attacks the threat model already lists as not defended
([docs/threat-model.md](docs/threat-model.md)): reports that one of those matters more than we think are still welcome.

## Design background

What Beluga protects and what it doesn't is written down in [docs/threat-model.md](docs/threat-model.md) and
[PRIVACY.md](PRIVACY.md); the engineering rules are in [docs/standards/security.md](docs/standards/security.md).
