#!/usr/bin/env bash
# Prepares a release: a branch release/<version> with one commit that
#   - turns CHANGELOG.md's [Unreleased] notes into "## [<version>] - <today>" (they stay hand-written: the apps'
#     update check shows them to people),
#   - sets the version in beluga-py (pyproject.toml, __init__.py, uv.lock), which release.yml checks the tag against,
#   - checks that the notes release.yml extracts into NOTES.md are there.
# It tags nothing: the tag comes after the release PR is merged (only admins may push v* tags).
#   make release VERSION=0.1.0-alpha.8         the branch and commit, locally
#   make release VERSION=0.1.0-alpha.8 PR=1    also push it and open the release PR
# POSIX sh code run by bash; CI checks it with shellcheck --shell=sh.
set -eu
version=${1:-}
pr=${PR:-}
repo=$(cd "$(dirname "$0")/.." && pwd)
cd "$repo"

die() { echo "release: $*" >&2; exit 1; }
case $version in
  '') die "usage: make release VERSION=X.Y.Z[-alpha.N|-beta.N|-rc.N] [PR=1]" ;;
esac
echo "$version" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+(-(alpha|beta|rc)\.[0-9]+)?$' ||
  die "$version is not X.Y.Z or X.Y.Z-alpha.N / -beta.N / -rc.N"

# Where it starts: a clean, current main, and a version not used yet.
[ "$(git rev-parse --abbrev-ref HEAD)" = main ] || die "switch to main first"
[ -z "$(git status --porcelain --untracked-files=no)" ] || die "commit or stash your changes first"
git fetch -q origin main
[ "$(git rev-parse HEAD)" = "$(git rev-parse origin/main)" ] || die "main is not origin/main: git pull first"
git rev-parse -q --verify "refs/tags/v$version" >/dev/null && die "tag v$version exists already"
git ls-remote --exit-code --tags origin "refs/tags/v$version" >/dev/null 2>&1 && die "tag v$version exists on origin"
grep -q "^## \[$version\]" CHANGELOG.md && die "CHANGELOG.md has a [$version] section already"
git rev-parse -q --verify "refs/heads/release/$version" >/dev/null && die "branch release/$version exists already"

# The notes waiting under [Unreleased]: something must be there.
unreleased=$(awk 'index($0, "## [Unreleased]") == 1 { on = 1; next } on && /^## \[/ { exit } on' CHANGELOG.md)
printf '%s' "$unreleased" | grep -q '[^[:space:]]' || die "nothing under [Unreleased] in CHANGELOG.md"

current=$(sed -n 's/^version = "\(.*\)"/\1/p' beluga-py/pyproject.toml | head -n 1)
echo "release $current -> $version"
git switch -q -c "release/$version"

# CHANGELOG: the notes stay where they are and get the version's heading; [Unreleased] starts empty again.
today=$(date -u +%Y-%m-%d)
awk -v v="$version" -v d="$today" '
  !done && index($0, "## [Unreleased]") == 1 { print; print ""; print "## [" v "] - " d; done = 1; next }
  { print }' CHANGELOG.md >CHANGELOG.md.new
command mv -f CHANGELOG.md.new CHANGELOG.md

# The version: pyproject (what release.yml checks the tag against), the package, and the lock file.
sed "s/^version = \"$current\"/version = \"$version\"/" beluga-py/pyproject.toml >beluga-py/pyproject.toml.new
command mv -f beluga-py/pyproject.toml.new beluga-py/pyproject.toml
sed "s/^__version__ = \".*\"/__version__ = \"$version\"/" beluga-py/src/beluga/__init__.py >beluga-py/src/beluga/__init__.py.new
command mv -f beluga-py/src/beluga/__init__.py.new beluga-py/src/beluga/__init__.py
(cd beluga-py && uv lock --quiet)
grep -q "^version = \"$version\"" beluga-py/pyproject.toml || die "pyproject.toml was not updated"
grep -q "^__version__ = \"$version\"" beluga-py/src/beluga/__init__.py || die "__init__.py was not updated"

# The notes exactly as release.yml extracts them for NOTES.md (keep this awk in step with release.yml).
notes=$(awk -v v="$version" 'index($0, "## [" v "]") == 1 { on = 1; next } on && /^## \[/ { exit } on' CHANGELOG.md)
printf '%s' "$notes" | grep -q '[^[:space:]]' || die "the notes for $version came out empty"

git add CHANGELOG.md beluga-py/pyproject.toml beluga-py/src/beluga/__init__.py beluga-py/uv.lock
git commit -q -m "release: $version"
echo "committed on release/$version:"
git show --stat --format='  %s' HEAD | tail -n +2

if [ -n "$pr" ]; then
  git push -q -u origin "release/$version"
  printf '%s\n' "$notes" | gh pr create --base main --head "release/$version" --title "release: $version" --body-file -
fi

cat <<EOF

Next:
  ${pr:+(done) }git push -u origin release/$version && gh pr create   # the release PR (PR=1 does this)
  after it is merged, on an up-to-date main:
    git tag -a v$version -m "Beluga $version" && git push origin v$version
  then approve the pypi job: Actions -> the release run -> Review deployments
EOF
