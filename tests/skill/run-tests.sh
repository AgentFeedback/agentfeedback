#!/usr/bin/env bash
set -u

TESTS_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
INSTALL="$TESTS_DIR/../../skills/agentfeedback/scripts/install.sh"

WORK=$(mktemp -d)
WORK=$(cd "$WORK" && pwd -P)
trap 'rm -rf "$WORK"' EXIT
REL="$WORK/releases"

# docs/implementation-rules/tests.md#skillrun-testssh
export PATH="/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"
if command -v agentfeedback >/dev/null 2>&1; then
  echo "FATAL agentfeedback found at $(command -v agentfeedback) on the system PATH; the suite needs a PATH without it" >&2
  exit 1
fi
unset AGENT_FEEDBACK_VERSION AGENT_FEEDBACK_RELEASE_URL
cd "$WORK" || exit 1

if command -v sha256sum >/dev/null 2>&1; then sums() { sha256sum "$@"; }
else sums() { shasum -a 256 "$@"; }; fi

pass=0; fail=0
chk() {
  if [ "$2" = 1 ]; then pass=$((pass+1)); echo "PASS  $1";
  else fail=$((fail+1)); echo "FAIL  $1"; fi
}

# docs/implementation-rules/tests.md#skillrun-testssh
release() {
  local v=${1#v} dir="$REL/download/$1" stage os arch
  shift
  mkdir -p "$dir"
  stage=$(mktemp -d "$WORK/stage.XXXXXX")
  printf '#!/bin/sh\n%s\n' "${BINARY_BODY:-echo \"agentfeedback $v (fixture)\"}" >"$stage/agentfeedback"
  chmod 0755 "$stage/agentfeedback"
  echo license >"$stage/LICENSE"; echo readme >"$stage/README.md"
  for os in linux darwin; do
    for arch in amd64 arm64; do
      tar -czf "$dir/agentfeedback_${v}_${os}_${arch}.tar.gz" -C "$stage" "${@:-agentfeedback}" LICENSE README.md
    done
  done
  cp "$INSTALL" "$dir/install.sh"
  (cd "$dir" && sums agentfeedback_*.tar.gz install.sh >SHA256SUMS)
}
latest() {
  rm -rf "$REL/latest"; mkdir -p "$REL/latest"
  cp -R "$REL/download/$1" "$REL/latest/download"
}

release v1.2.3
release v1.3.0-rc.1
release v1.2.4
release v1.2.6 LICENSE
BINARY_BODY='exit 3' release v1.2.7
release v1.2.8
for f in "$REL/download/v1.2.8/"*.tar.gz; do cp "$f" "${f%.tar.gz}.copy.tar.gz"; done
(cd "$REL/download/v1.2.8" && sums agentfeedback_*.tar.gz | sed 's/\.copy\.tar\.gz$/.tar.gz/' >SHA256SUMS)
mkdir -p "$REL/download/v1.2.5"
cp "$REL/download/v1.2.3/"* "$REL/download/v1.2.5/"
latest v1.2.3
awk '{ $1 = "0000000000000000000000000000000000000000000000000000000000000000"; print $1 "  " $2 }' \
  "$REL/download/v1.2.4/SHA256SUMS" >"$WORK/bad" && mv "$WORK/bad" "$REL/download/v1.2.4/SHA256SUMS"
export AGENT_FEEDBACK_RELEASE_URL="file://$REL"

run() {
  home=$(mktemp -d "$WORK/home.XXXXXX")
  out=$(HOME="$home" bash "$INSTALL" "$@" 2>"$WORK/err"); rc=$?
  err=$(cat "$WORK/err")
}
installed() { [ -x "$home/.local/bin/agentfeedback" ] && echo 1 || echo 0; }
nothing_installed() { [ -z "$(ls -A "$home/.local/bin" 2>/dev/null)" ] && echo 1 || echo 0; }

run
chk "unpinned: installs the latest stable release to ~/.local/bin and prints its path" \
  "$([ "$rc" = 0 ] && [ "$out" = "$home/.local/bin/agentfeedback" ] && [ "$(installed)" = 1 ] &&
     [ "$("$home/.local/bin/agentfeedback")" = "agentfeedback 1.2.3 (fixture)" ] && echo 1 || echo 0)"
chk "unpinned: SHA256SUMS listing install.sh beside the archives does not disturb the archive's line" \
  "$([ "$rc" = 0 ] && grep -q '  install\.sh$' "$REL/latest/download/SHA256SUMS" && echo 1 || echo 0)"
chk "unpinned: leaves only the binary in ~/.local/bin (no staging file)" \
  "$([ "$(ls -A "$home/.local/bin")" = agentfeedback ] && echo 1 || echo 0)"
chk "unpinned: says which version it installed and that ~/.local/bin is not on PATH" \
  "$(grep -q 'installed v1.2.3' <<<"$err" && grep -q 'not on PATH' <<<"$err" && echo 1 || echo 0)"

run --version v1.3.0-rc.1
chk "--version installs a named pre-release" \
  "$([ "$rc" = 0 ] && [ "$("$home/.local/bin/agentfeedback")" = "agentfeedback 1.3.0-rc.1 (fixture)" ] && echo 1 || echo 0)"

run --version=v1.3.0-rc.1
chk "--version=<tag> installs that release" \
  "$([ "$rc" = 0 ] && [ "$("$home/.local/bin/agentfeedback")" = "agentfeedback 1.3.0-rc.1 (fixture)" ] && echo 1 || echo 0)"

home=$(mktemp -d "$WORK/home.XXXXXX")
out=$(HOME="$home" AGENT_FEEDBACK_VERSION=v1.3.0-rc.1 bash "$INSTALL" 2>/dev/null); rc=$?
chk "AGENT_FEEDBACK_VERSION pins the release like --version" \
  "$([ "$rc" = 0 ] && [ "$("$home/.local/bin/agentfeedback")" = "agentfeedback 1.3.0-rc.1 (fixture)" ] && echo 1 || echo 0)"

home=$(mktemp -d "$WORK/home.XXXXXX")
mkdir -p "$home/.local/bin"
printf '#!/bin/sh\necho mine\n' >"$home/.local/bin/agentfeedback"; chmod 0755 "$home/.local/bin/agentfeedback"
out=$(HOME="$home" bash "$INSTALL" --version v1.3.0-rc.1 2>/dev/null); rc=$?
chk "finds an existing ~/.local/bin/agentfeedback, prints it and leaves it alone" \
  "$([ "$rc" = 0 ] && [ "$out" = "$home/.local/bin/agentfeedback" ] && [ "$("$home/.local/bin/agentfeedback")" = mine ] && echo 1 || echo 0)"
err=$(HOME="$home" bash "$INSTALL" --version v1.3.0-rc.1 2>&1 >/dev/null)
chk "an existing binary says the pinned version was not installed" \
  "$(grep -q 'v1.3.0-rc.1 was NOT installed' <<<"$err" && echo 1 || echo 0)"

home=$(mktemp -d "$WORK/home.XXXXXX")
mkdir -p "$home/.local/bin/agentfeedback"
out=$(HOME="$home" bash "$INSTALL" 2>/dev/null); rc=$?
chk "a directory named ~/.local/bin/agentfeedback is not taken for an installed binary" \
  "$([ "$rc" = 1 ] && [ -z "$out" ] && echo 1 || echo 0)"

mkdir -p "$WORK/onpath"
printf '#!/bin/sh\necho onpath\n' >"$WORK/onpath/agentfeedback"; chmod 0755 "$WORK/onpath/agentfeedback"
home=$(mktemp -d "$WORK/home.XXXXXX")
out=$(HOME="$home" PATH="$WORK/onpath:$PATH" bash "$INSTALL" 2>/dev/null); rc=$?
chk "finds an agentfeedback on PATH, prints it and installs nothing" \
  "$([ "$rc" = 0 ] && [ "$out" = "$WORK/onpath/agentfeedback" ] && [ ! -e "$home/.local/bin" ] && echo 1 || echo 0)"

mkdir -p "$WORK/broken"
printf '#!/bin/sh\necho launcher >&2; exit 1\n' >"$WORK/broken/agentfeedback"; chmod 0755 "$WORK/broken/agentfeedback"
home=$(mktemp -d "$WORK/home.XXXXXX")
out=$(HOME="$home" PATH="$WORK/broken:$PATH" bash "$INSTALL" 2>"$WORK/err"); rc=$?
chk "an agentfeedback on PATH whose version fails is passed over and the release is installed" \
  "$([ "$rc" = 0 ] && [ "$out" = "$home/.local/bin/agentfeedback" ] && [ "$(installed)" = 1 ] && grep -q "$WORK/broken/agentfeedback is on PATH but" "$WORK/err" && echo 1 || echo 0)"

home=$(mktemp -d "$WORK/home.XXXXXX")
mkdir -p "$home/.local/bin"
cp "$WORK/broken/agentfeedback" "$home/.local/bin/agentfeedback"
out=$(HOME="$home" bash "$INSTALL" 2>"$WORK/err"); rc=$?
chk "a ~/.local/bin/agentfeedback whose version fails stops with exit 1 and is left alone" \
  "$([ "$rc" = 1 ] && [ -z "$out" ] && cmp -s "$WORK/broken/agentfeedback" "$home/.local/bin/agentfeedback" && grep -q 'move it away' "$WORK/err" && echo 1 || echo 0)"

home=$(mktemp -d "$WORK/home.XXXXXX")
mkdir -p "$home/.local/bin"
cp "$WORK/broken/agentfeedback" "$home/.local/bin/agentfeedback"
out=$(HOME="$home" PATH="$home/.local/bin:$PATH" bash "$INSTALL" 2>"$WORK/err"); rc=$?
chk "a failing ~/.local/bin/agentfeedback that is also on PATH stops with exit 1 without claiming to install" \
  "$([ "$rc" = 1 ] && [ -z "$out" ] && ! grep -q 'installing to' "$WORK/err" && grep -q 'move it away' "$WORK/err" && echo 1 || echo 0)"

home=$(mktemp -d "$WORK/home.XXXXXX")
mkdir -p "$home/.local/bin"
printf 'not a binary\n' >"$home/.local/bin/agentfeedback"; chmod 0644 "$home/.local/bin/agentfeedback"
out=$(HOME="$home" bash "$INSTALL" 2>/dev/null); rc=$?
chk "a non-executable ~/.local/bin/agentfeedback stops with exit 1 and is left alone" \
  "$([ "$rc" = 1 ] && [ -z "$out" ] && [ "$(cat "$home/.local/bin/agentfeedback")" = "not a binary" ] && echo 1 || echo 0)"

home=$(mktemp -d "$WORK/home.XXXXXX")
out=$(HOME="$home" PATH="$WORK/broken:$home/.local/bin:$PATH" bash "$INSTALL" 2>"$WORK/err"); rc=$?
chk "a failing agentfeedback ahead of ~/.local/bin on PATH is named as still shadowing the install" \
  "$([ "$rc" = 0 ] && [ "$out" = "$home/.local/bin/agentfeedback" ] && grep -q "$WORK/broken/agentfeedback comes before" "$WORK/err" && echo 1 || echo 0)"

home=$(mktemp -d "$WORK/home.XXXXXX")
mkdir -p "$home/.local/bin"
printf '#!/bin/sh\necho mine\n' >"$home/.local/bin/agentfeedback"; chmod 0755 "$home/.local/bin/agentfeedback"
out=$(HOME="$home" PATH="$WORK/broken:$home/.local/bin:$PATH" bash "$INSTALL" 2>"$WORK/err"); rc=$?
chk "a working ~/.local/bin/agentfeedback behind a failing one on PATH is kept and the shadowing named, not 'not on PATH'" \
  "$([ "$rc" = 0 ] && [ "$out" = "$home/.local/bin/agentfeedback" ] && grep -q "comes first on PATH" "$WORK/err" && ! grep -q 'not on PATH' "$WORK/err" && echo 1 || echo 0)"

mkdir -p "$WORK/hangs"
printf '#!/bin/sh\nexec sleep 60\n' >"$WORK/hangs/agentfeedback"; chmod 0755 "$WORK/hangs/agentfeedback"
home=$(mktemp -d "$WORK/home.XXXXXX")
t0=$(date +%s)
out=$(HOME="$home" PATH="$WORK/hangs:$PATH" bash "$INSTALL" 2>/dev/null); rc=$?
chk "an agentfeedback on PATH whose version hangs is given up on after 10 seconds and the release installed" \
  "$([ "$rc" = 0 ] && [ "$out" = "$home/.local/bin/agentfeedback" ] && [ $(( $(date +%s) - t0 )) -lt 30 ] && echo 1 || echo 0)"

mkdir -p "$WORK/keyed"
# shellcheck disable=SC2016
printf '#!/bin/sh\n[ -z "$AGENT_FEEDBACK_API_KEY" ]\n' >"$WORK/keyed/agentfeedback"; chmod 0755 "$WORK/keyed/agentfeedback"
home=$(mktemp -d "$WORK/home.XXXXXX")
out=$(HOME="$home" AGENT_FEEDBACK_API_KEY=probe-key PATH="$WORK/keyed:$PATH" bash "$INSTALL" 2>/dev/null); rc=$?
chk "the version probe runs without AGENT_FEEDBACK_API_KEY in its environment" \
  "$([ "$rc" = 0 ] && [ "$out" = "$WORK/keyed/agentfeedback" ] && echo 1 || echo 0)"

run --version v1.2.4
chk "a checksum mismatch fails with exit 1 and installs nothing" \
  "$([ "$rc" = 1 ] && [ -z "$out" ] && grep -q 'checksum mismatch' <<<"$err" && [ "$(nothing_installed)" = 1 ] && echo 1 || echo 0)"

run --version v1.2.6
chk "an archive without the binary fails with exit 1 and installs nothing" \
  "$([ "$rc" = 1 ] && [ "$(nothing_installed)" = 1 ] && echo 1 || echo 0)"

run --version v1.2.7
chk "a binary that does not run fails with exit 1, installs nothing and leaves no staging directory" \
  "$([ "$rc" = 1 ] && grep -q 'does not run' <<<"$err" && [ "$(nothing_installed)" = 1 ] && echo 1 || echo 0)"

run --version v1.2.8
chk "SHA256SUMS listing the host archive twice fails with exit 1" \
  "$([ "$rc" = 1 ] && grep -q 'several archives' <<<"$err" && [ "$(nothing_installed)" = 1 ] && echo 1 || echo 0)"

run --version v1.2.5
chk "SHA256SUMS naming another version fails with exit 1" \
  "$([ "$rc" = 1 ] && grep -q 'not version 1.2.5' <<<"$err" && [ "$(nothing_installed)" = 1 ] && echo 1 || echo 0)"

run --version v9.9.9
chk "an unpublished release fails with exit 1 and names the version" \
  "$([ "$rc" = 1 ] && grep -q 'v9.9.9' <<<"$err" && [ "$(nothing_installed)" = 1 ] && echo 1 || echo 0)"

latest v1.3.0-rc.1
run
chk "latest listing a pre-release is refused (only a named pre-release installs)" \
  "$([ "$rc" = 1 ] && grep -q 'not a stable version' <<<"$err" && [ "$(nothing_installed)" = 1 ] && echo 1 || echo 0)"
rm -rf "$REL/latest"
run
chk "no latest release with SHA256SUMS fails with exit 1 and suggests --version" \
  "$([ "$rc" = 1 ] && grep -q -- '--version' <<<"$err" && [ "$(nothing_installed)" = 1 ] && echo 1 || echo 0)"
latest v1.2.3

for bad in main 1.2.3 v1.2 v1.2.3-beta.1 v1.2.3-rc v01.2.3 v1.2.3-rc.01 0123abcd 'v1.2.3/../../x' ''; do
  run --version "$bad"
  chk "--version '$bad' is refused with exit 2" \
    "$([ "$rc" = 2 ] && grep -q 'release tag' <<<"$err" && [ "$(nothing_installed)" = 1 ] && echo 1 || echo 0)"
done

for src in "https://example.invalid/releases" "http://127.0.0.1:1/releases" "$REL"; do
  home=$(mktemp -d "$WORK/home.XXXXXX")
  out=$(HOME="$home" AGENT_FEEDBACK_RELEASE_URL="$src" bash "$INSTALL" 2>"$WORK/err"); rc=$?
  chk "AGENT_FEEDBACK_RELEASE_URL='$src' is refused with exit 2 (file:// only)" \
    "$([ "$rc" = 2 ] && grep -q 'file://' "$WORK/err" && [ "$(nothing_installed)" = 1 ] && echo 1 || echo 0)"
done

run --version=
chk "an empty --version= is refused with exit 2, not read as unpinned" \
  "$([ "$rc" = 2 ] && [ "$(nothing_installed)" = 1 ] && echo 1 || echo 0)"

run --help
chk "--help prints the usage and exits 0 without installing" \
  "$([ "$rc" = 0 ] && grep -q 'usage: install.sh' <<<"$err" && [ "$(nothing_installed)" = 1 ] && echo 1 || echo 0)"

run --bogus
chk "an unknown argument is refused with exit 2" "$([ "$rc" = 2 ] && echo 1 || echo 0)"

echo
echo "install tests: $pass passed, $fail failed"
[ "$fail" = 0 ]
