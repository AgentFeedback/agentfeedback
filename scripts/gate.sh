#!/usr/bin/env bash
# docs/implementation-rules/scripts.md#gatesh
set -euo pipefail

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd -P)
self=$root/scripts/gate.sh
logs=${AF_GATE_LOGS:-$root/bin/gate}

first=(toolchain gate)
steps=(check staticcheck renders test skills playbooks scripts docs comments)
last=(tree)

renders=(skills/agentfeedback/SKILL.md skills/agentfeedback-docs plugins/agentfeedback .claude-plugin .agents/plugins docs/recipes)

hint_for() {
    case "$1" in
        toolchain) echo "install the missing tool, or make go.mod and tests/ci/Dockerfile agree on the Go toolchain (docs/develop.md#layout)" ;;
        gate) echo "the gate's own self-test failed: fix scripts/gate.sh or tests/gate/test_gate.sh before trusting any other step" ;;
        check) echo "run just check, review what it rewrote and commit it; a build or vet error is at the line it names" ;;
        staticcheck) echo "fix the finding at the line it names; never use a locally installed staticcheck" ;;
        renders) echo "edit internal/skillgen/source or the embedded doc, run just skills, and commit the source and the renders together" ;;
        test) echo "fix the failing test, then rerun it alone: go test -race -count=1 -run '<Test>' ./<package>" ;;
        skills) echo "rerun the command on the failed in line alone; it needs the binary that just build wrote" ;;
        playbooks) echo "a playbook step and scripts/playbooks.py disagree, or the stack playbook cites a client step that is gone: update the routes, the exclusions or the cited number with the step" ;;
        scripts) echo "fix the shellcheck finding or the packaging test at the line it names" ;;
        docs) echo "each problem names its file, line and rule in docs/contributing/writing.md; fix the doc, or the gate and its test when it misreads a correct doc" ;;
        comments) echo "move the reason into docs/implementation-rules/ and cite it with a bare path and anchor (docs/contributing/writing.md, rule 15)" ;;
        tree) echo "a step changed a tracked or untracked file: review git status and commit what belongs to the change" ;;
    esac
}

snapshot() {
    {
        git diff HEAD --
        git ls-files --others --exclude-standard -z | { grep -zv '/$' || true; } | xargs -0 -r sha256sum
    } | sha256sum
}

skip() {
    printf '%s\n' "$*" >>"$AF_GATE_SKIPS"
}

run() {
    echo "gate: $*"
    "$@"
}

info() {
    printf '%s\n' "$*" >>"$AF_GATE_INFO"
}

prepare() {
    local want
    want=$(sed -n 's/^toolchain //p' go.mod) || return 1
    export GOTOOLCHAIN=${GOTOOLCHAIN:-$want}
    AF_GATE_BEFORE=$(snapshot) || return 1
    export AF_GATE_BEFORE
}

step_toolchain() {
    local tool want
    for tool in go just python3 shellcheck jq; do
        command -v "$tool" >/dev/null 2>&1 || { echo "just ci: $tool is not on PATH; docs/develop.md#layout lists the tools the gate needs"; return 1; }
    done
    want=$(sed -n 's/^toolchain //p' go.mod)
    if [ "$(go env GOVERSION)" != "$want" ]; then
        echo "just ci: go is $(go env GOVERSION), go.mod pins $want; update tests/ci/Dockerfile or go.mod so they agree"
        return 1
    fi
    if [ "${AF_CI_CONTAINER:-}" = 1 ]; then
        info "toolchain $(go env GOVERSION), node $(node --version), $(uv --version), shellcheck $(shellcheck --version | sed -n 's/^version: //p'), $(just --version), claude $(claude --version)"
    fi
}

step_gate() {
    bash tests/gate/test_gate.sh
}

step_check() {
    just check
    if [ "$(snapshot)" != "$AF_GATE_BEFORE" ]; then
        echo "just ci: just check rewrote files; review them and commit them"
        git status --short
        return 1
    fi
}

step_staticcheck() {
    just staticcheck
}

step_renders() {
    if [ -n "$(git status --porcelain -- "${renders[@]}")" ]; then
        echo "just ci: a generated skill render has uncommitted edits; renders are never edited by hand: move the change into internal/skillgen/source"
        git status --short -- "${renders[@]}"
        return 1
    fi
    just skills
    if [ -n "$(git status --porcelain -- "${renders[@]}")" ]; then
        git status --short -- "${renders[@]}"
        echo "just ci: a checked-in skill render differs from its source; edit internal/skillgen/source, run just skills and commit both"
        return 1
    fi
    if command -v claude >/dev/null 2>&1; then
        claude plugin validate --strict plugins/agentfeedback
        claude plugin validate --strict .
    elif [ "${AF_CI_CONTAINER:-}" = 1 ]; then
        echo "just ci: claude is missing from the toolchain image; rebuild it (AF_CI_IMAGE_REBUILD=1)"
        return 1
    else
        skip "claude is not on PATH, claude plugin validate skipped (validate plugins/agentfeedback and the repository root by hand)"
    fi
}

step_test() {
    command -v node >/dev/null 2>&1 || skip "node is not on PATH, the OpenCode 2 plugin test skipped"
    go test -race -count=1 ./...
}

step_skills() {
    run just build
    run shellcheck -x -P SCRIPTDIR skills/*/scripts/*.sh tests/skill/*.sh
    run bash tests/skill/run-tests.sh
    run python3 tests/skill/test_cluster.py
    run python3 tests/skill/triage-playbooks.py
}

step_playbooks() {
    run python3 tests/playbooks/test_playbooks.py
    run python3 scripts/playbooks.py check
}

step_scripts() {
    run shellcheck -x scripts/*.sh tests/live/*.sh tests/gate/*.sh
    command -v node >/dev/null 2>&1 || skip "node is not on PATH, the launcher tests skipped"
    command -v npm >/dev/null 2>&1 || skip "npm is not on PATH, the packed recovery test skipped"
    run python3 -m unittest discover -s tests/packaging
}

step_docs() {
    just docs-check
}

step_comments() {
    just comment-check
}

step_tree() {
    if [ "$(snapshot)" != "$AF_GATE_BEFORE" ]; then
        echo "just ci: a gate changed the tree"
        git status --short
        return 1
    fi
}

label="just ci"
if [ -n "${AF_GATE_TABLE:-}" ]; then
    label="just ci (test table)"
    # shellcheck source=/dev/null
    . "$AF_GATE_TABLE"
fi

contains() {
    local want=$1 item
    shift
    for item in "$@"; do
        [ "$item" = "$want" ] && return 0
    done
    return 1
}

run_step() {
    local name=$1 start=$SECONDS rc skips failed
    : >"$logs/$name.log"
    : >"$logs/$name.skips"
    : >"$logs/$name.info"
    set +e
    AF_GATE_STEP="$name" AF_GATE_SKIPS="$logs/$name.skips" AF_GATE_INFO="$logs/$name.info" bash "$self" >"$logs/$name.log" 2>&1
    rc=$?
    set -e
    skips=$(paste -sd ';' "$logs/$name.skips" | sed 's/;/; /g')
    if [ -n "$skips" ]; then
        skipped+=("$skips")
    fi
    if [ "$rc" -eq 0 ]; then
        if [ -n "$skips" ]; then
            echo "PASS $name $((SECONDS - start))s (skipped: $skips)"
        else
            echo "PASS $name $((SECONDS - start))s"
        fi
        sed 's/^/     /' "$logs/$name.info"
        return 0
    fi
    echo "FAIL $name $((SECONDS - start))s"
    failed=$(grep '^gate: ' "$logs/$name.log" | tail -n 1 || true)
    if [ -n "$failed" ]; then
        echo "--- failed in: ${failed#gate: }"
    fi
    if grep -qE '^(--- FAIL|FAIL[[:space:]]|panic: )' "$logs/$name.log"; then
        echo "--- failures in ${logs#"$root"/}/$name.log"
        grep -nE '^(--- FAIL|FAIL[[:space:]]|panic: )' "$logs/$name.log" | head -n 20
    fi
    echo "--- last 40 lines of ${logs#"$root"/}/$name.log"
    tail -n 40 "$logs/$name.log"
    if [ -n "$(tail -c 1 "$logs/$name.log")" ]; then
        echo
    fi
    echo "hint: $(hint_for "$name")"
    return 1
}

finish() {
    local summary=$1
    if [ "${#skipped[@]}" -gt 0 ]; then
        summary="$summary; skipped: $(printf '%s; ' "${skipped[@]}" | sed 's/; $//')"
    fi
    echo "$summary"
}

main() {
    local name all plan=() passed=0 total
    all=(${first[@]+"${first[@]}"} "${steps[@]}" ${last[@]+"${last[@]}"})
    total=${#all[@]}
    for name in "${all[@]}"; do
        if ! declare -F "step_$name" >/dev/null || [ -z "$(hint_for "$name")" ]; then
            echo "$label: the step $name has no function or no hint" >&2
            exit 2
        fi
    done
    for name in "$@"; do
        if ! contains "$name" "${all[@]}"; then
            echo "$label: no step named $name; the steps are: ${all[*]}" >&2
            exit 2
        fi
    done
    for name in "${steps[@]}"; do
        if [ $# -eq 0 ] || contains "$name" "$@"; then
            plan+=("$name")
        fi
    done
    plan=(${first[@]+"${first[@]}"} ${plan[@]+"${plan[@]}"} ${last[@]+"${last[@]}"})
    mkdir -p "$logs"
    if ! prepare; then
        finish "$label: FAILED before the first step (0 of $total steps passed): the tree or go.mod could not be read"
        exit 1
    fi
    for name in "${plan[@]}"; do
        if ! run_step "$name"; then
            finish "$label: FAILED at $name ($passed of $total steps passed); log: ${logs#"$root"/}/$name.log"
            exit 1
        fi
        passed=$((passed + 1))
    done
    if [ "$passed" -eq "$total" ]; then
        finish "$label: all $total steps passed"
    else
        finish "$label: $passed of $total steps passed (${plan[*]}); the merge gate is all of them"
    fi
}

cd "$root"
skipped=()
if [ -n "${AF_GATE_STEP:-}" ]; then
    name=$AF_GATE_STEP
    unset AF_GATE_STEP
    "step_$name"
    exit 0
fi
main "$@"
