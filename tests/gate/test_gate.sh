#!/usr/bin/env bash
# docs/implementation-rules/scripts.md#gatesh
set -euo pipefail

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd -P)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

cat >"$tmp/table.sh" <<'EOF'
first=()
steps=(ok skipper mid late)
last=()
hint_for() { echo "fix $1"; }
prepare() { :; }
step_ok() { echo fine; info "tool 1.2.3"; }
step_skipper() { skip "tool missing, check skipped"; }
step_mid() { echo before; echo "--- FAIL: TestX (0.00s)"; run true; run sh -c 'printf unfinished; exit 1'; echo after; }
step_late() { echo never; }
EOF

cat >"$tmp/green.sh" <<'EOF'
first=(ok)
steps=(skipper)
last=(end)
hint_for() { echo "fix $1"; }
prepare() { :; }
step_ok() { echo fine; }
step_skipper() { skip "tool missing, check skipped"; }
step_end() { echo done; }
EOF

cat >"$tmp/unread.sh" <<'EOF'
first=()
steps=(ok)
last=()
hint_for() { echo "fix $1"; }
prepare() { return 1; }
step_ok() { echo fine; }
EOF

cat >"$tmp/ghost.sh" <<'EOF'
first=()
steps=(ok ghost)
last=()
hint_for() { echo "fix $1"; }
prepare() { :; }
step_ok() { echo fine; }
EOF

failures=0

fail() {
    echo "test_gate: $1" >&2
    failures=$((failures + 1))
}

gate() {
    local table=$1
    shift
    set +e
    out=$(AF_GATE_TABLE="$tmp/$table" AF_GATE_LOGS="$tmp/logs" "$@" 2>&1)
    rc=$?
    set -e
    last=$(printf '%s\n' "$out" | tail -n 1)
}

has() {
    grep -qE -- "$1" <<<"$out" || fail "$2: no line matching $1 in:
$out"
}

hasnot() {
    if grep -qE -- "$1" <<<"$out"; then
        fail "$2: a line matches $1 in:
$out"
    fi
}

gate table.sh bash "$root/scripts/gate.sh"
[ "$rc" -eq 1 ] || fail "a failing step: exit status $rc, want 1"
has '^PASS ok [0-9]+s$' "a passing step"
has '^     tool 1\.2\.3$' "a step's info line"
has '^PASS skipper [0-9]+s \(skipped: tool missing, check skipped\)$' "a step that skipped a check"
has '^FAIL mid [0-9]+s$' "a step whose middle command fails"
has '^[0-9]+:--- FAIL: TestX' "the failing lines of the log"
has '^--- failed in: sh -c printf unfinished; exit 1$' "the command a step failed in"
has '^before$' "the tail of the log"
hasnot '^after$' "a step stops at its first failing command"
has '^hint: fix mid$' "the hint on its own line after a log with no final newline"
hasnot '^(PASS|FAIL) late ' "no step runs after a failure"
failed="just ci (test table): FAILED at mid (2 of 4 steps passed); log: ${tmp#"$root"/}/logs/mid.log; skipped: tool missing, check skipped"
[ "$last" = "$failed" ] || fail "the failure summary is the last line and names the skips, got: $last"
[ -s "$tmp/logs/mid.log" ] || fail "the failing step's log is kept"
[ ! -e "$tmp/logs/late.log" ] || fail "a step after the failure left a log"

gate table.sh bash "$root/scripts/gate.sh" skipper ok
[ "$rc" -eq 0 ] || fail "named steps: exit status $rc, want 0"
[ "$last" = "just ci (test table): 2 of 4 steps passed (ok skipper); the merge gate is all of them; skipped: tool missing, check skipped" ] || fail "the subset summary, got: $last"

gate green.sh bash "$root/scripts/gate.sh"
[ "$rc" -eq 0 ] || fail "every step passing: exit status $rc, want 0"
[ "$last" = "just ci (test table): all 3 steps passed; skipped: tool missing, check skipped" ] || fail "the full summary, got: $last"

gate green.sh bash "$root/scripts/gate.sh" skipper
[ "$rc" -eq 0 ] || fail "one named step: exit status $rc, want 0"
has '^PASS ok ' "the first steps run with a named step"
has '^PASS end ' "the last steps run with a named step"
[ "$last" = "just ci (test table): all 3 steps passed; skipped: tool missing, check skipped" ] || fail "a named step that is every step, got: $last"

gate table.sh bash "$root/scripts/gate.sh" nope
[ "$rc" -eq 2 ] || fail "an unknown step: exit status $rc, want 2"
has '^just ci \(test table\): no step named nope; the steps are: ok skipper mid late$' "an unknown step"
hasnot '^PASS' "nothing runs for an unknown step"

gate table.sh bash "$root/scripts/gate.sh" --step ok
[ "$rc" -eq 2 ] || fail "a step named by an argument: exit status $rc, want 2"
hasnot '^fine$' "no argument reaches a step function"

gate unread.sh bash "$root/scripts/gate.sh"
[ "$rc" -eq 1 ] || fail "a failing preparation: exit status $rc, want 1"
hasnot '^PASS' "nothing runs after a failing preparation"
[ "$last" = "just ci (test table): FAILED before the first step (0 of 1 steps passed): the tree or go.mod could not be read" ] || fail "the summary of a failing preparation, got: $last"

gate ghost.sh bash "$root/scripts/gate.sh"
[ "$rc" -eq 2 ] || fail "a step without a function: exit status $rc, want 2"
has '^just ci \(test table\): the step ghost has no function or no hint$' "a step without a function"
hasnot '^PASS' "nothing runs when a step has no function"

set +e
out=$(env -u AF_GATE_TABLE AF_GATE_LOGS="$tmp/logs" bash "$root/scripts/gate.sh" nope 2>&1)
rc=$?
set -e
[ "$rc" -eq 2 ] || fail "an unknown step of the real table: exit status $rc, want 2"
[ "$out" = "just ci: no step named nope; the steps are: toolchain gate check staticcheck renders test skills playbooks scripts docs comments tree" ] || fail "the real step table, got: $out"

gate table.sh just --justfile "$root/justfile" ci
[ "$rc" -eq 1 ] || fail "just ci with a failing step: exit status $rc, want 1"
[ "$last" = "$failed" ] || fail "the last line of a failing just ci is the summary, got: $last"

gate green.sh just --justfile "$root/justfile" ci
[ "$rc" -eq 0 ] || fail "just ci with every step passing: exit status $rc, want 0"
[ "$last" = "just ci (test table): all 3 steps passed; skipped: tool missing, check skipped" ] || fail "the last line of a green just ci is the summary, got: $last"

if [ "$failures" -gt 0 ]; then
    echo "test_gate: $failures failure(s)" >&2
    exit 1
fi
echo "test_gate: the runner reports, stops and summarises as specified"
