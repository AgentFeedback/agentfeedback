#!/usr/bin/env bash
# Live Claude Code check, run by scripts/live-harness.sh inside the toolchain
# image with no network. A server on loopback; then, with CLAUDE_CONFIG_DIR
# unset and set to ~/.claude, each in a fresh HOME holding an unrelated MCP
# entry and a settings.json with an unrelated key and Stop hook: install
# --mcp with the server's URL writes the stdio entry running `agentfeedback
# mcp --server <URL>` without the key (no URL configured anywhere else), `claude mcp list` connects through the relay to the
# server, a second install changes nothing, uninstall removes only it; the
# same with --server local; the skill and the
# PostToolUseFailure, Stop and SessionStart hooks and the rule section in
# CLAUDE.md install, reinstall unchanged; the SessionStart command prints the
# guidance; the installed
# PostToolUseFailure command, fed the same failed Bash command twice in a
# fresh session, prints the note on the second run, and the Stop command
# prints nothing and exits 0; uninstall restores settings.json byte for byte
# and removes the CLAUDE.md it created.
# Claude loading the skill or acting on the note needs a model session and is
# not checked.
set -euo pipefail

KEY=live-harness-key
URL=http://127.0.0.1:18080
OTHER=http://127.0.0.1:1/other
SETTINGS='{"theme": "dark", "hooks": {"Stop": [{"hooks": [{"type": "command", "command": "true"}]}]}}'
export AGENT_FEEDBACK_API_KEY="$KEY"

fail() { echo "live-harness: $*" >&2; exit 1; }
pass() { echo "PASS  $*"; }

mkdir -p /tmp/server
API_KEY="$KEY" DATABASE_PATH=/tmp/server/agentfeedback.db HTTP_LISTEN_ADDR=127.0.0.1:18080 \
  agentfeedback serve >/tmp/server/log 2>&1 &
for _ in $(seq 50); do
  curl -fsS "$URL/ready" >/dev/null 2>&1 && break
  sleep 0.2
done
curl -fsS "$URL/ready" >/dev/null 2>&1 || fail "the server did not become ready: $(cat /tmp/server/log)"

# expect <status> <agentfeedback args...>: the run's JSON result has that
# status, or the run's output is printed.
expect() {
  local want=$1 got
  shift
  got=$(timeout 60 agentfeedback "$@" 2>/tmp/af.err | tail -n 1 | jq -r .status) || true
  [ "$got" = "$want" ] || fail "$mode: agentfeedback $* gave status '$got', want $want: $(cat /tmp/af.err)"
}
claude_() { timeout 60 claude "$@"; }

check() {
  mode=$1
  local home dir json list hook fhook shook bin payload out session relayed
  home=/tmp/home-$mode
  dir="$home/.claude"
  mkdir -p "$dir"
  export HOME="$home" XDG_CONFIG_HOME="$home/.config" XDG_CACHE_HOME="$home/.cache" XDG_DATA_HOME="$home/.local/share"
  if [ "$mode" = set ]; then
    export CLAUDE_CONFIG_DIR="$dir"
    json="$dir/.claude.json"
  else
    unset CLAUDE_CONFIG_DIR
    json="$home/.claude.json"
  fi
  claude_ mcp add-json other '{"type":"http","url":"'"$OTHER"'"}' --scope user >/dev/null
  printf '%s\n' "$SETTINGS" >"$dir/settings.json"
  cp "$dir/settings.json" /tmp/settings.before

  bin=$(command -v agentfeedback)
  expect installed install claude-code --mcp --server "$URL"
  jq -e --arg b "$bin" --arg u "$URL" '.mcpServers.agentfeedback | .type == "stdio" and .command == $b and .args == ["mcp", "--server", $u]' "$json" >/dev/null ||
    fail "$mode: no stdio agentfeedback entry for $URL in $json: $(jq -c .mcpServers "$json")"
  if grep -qF "$KEY" "$json"; then fail "$mode: the key is in $json"; fi
  relayed=$(grep -c '"path":"/mcp"' /tmp/server/log || true)
  list=$(claude_ mcp list 2>&1)
  grep -q ' Connected$' <<<"$(grep -F "agentfeedback: $bin mcp --server $URL - " <<<"$list" || true)" || fail "$mode: claude mcp list does not connect to agentfeedback: $list"
  grep -qF "other: $OTHER" <<<"$list" || fail "$mode: the unrelated entry is gone: $list"
  [ "$(grep -c '"path":"/mcp"' /tmp/server/log || true)" -gt "$relayed" ] || fail "$mode: agentfeedback mcp did not relay to $URL/mcp: $(tail -n 5 /tmp/server/log)"
  pass "$mode: install --mcp --server URL writes the stdio entry to $json, without the key, and claude mcp list connects through the relay"
  expect unchanged install claude-code --mcp --server "$URL"
  pass "$mode: a second install --mcp changes nothing"
  expect uninstalled uninstall claude-code
  list=$(claude_ mcp list 2>&1)
  if grep -qF agentfeedback <<<"$list"; then fail "$mode: claude mcp list still lists agentfeedback: $list"; fi
  jq -e --arg u "$OTHER" '.mcpServers.other.url == $u' "$json" >/dev/null || fail "$mode: uninstall changed the unrelated entry"
  if [ "$mode" = set ] && [ -e "$home/.claude.json" ]; then fail "set: ~/.claude.json was written"; fi
  pass "$mode: uninstall removes only the agentfeedback entry"

  expect installed install claude-code --mcp --server local
  jq -e --arg b "$bin" '.mcpServers.agentfeedback | .type == "stdio" and .command == $b and .args == ["mcp"]' "$json" >/dev/null ||
    fail "$mode: no stdio agentfeedback entry in $json: $(jq -c .mcpServers "$json")"
  list=$(claude_ mcp list 2>&1)
  grep -q ' Connected$' <<<"$(grep -F "agentfeedback: $bin mcp - " <<<"$list" || true)" || fail "$mode: claude mcp list does not connect to the stdio agentfeedback: $list"
  grep -qF "other: $OTHER" <<<"$list" || fail "$mode: the unrelated entry is gone: $list"
  pass "$mode: install --mcp --server local writes a stdio entry to $json and claude mcp list connects"
  expect unchanged install claude-code --mcp --server local
  pass "$mode: a second install --mcp --server local changes nothing"
  expect uninstalled uninstall claude-code
  list=$(claude_ mcp list 2>&1)
  if grep -qF agentfeedback <<<"$list"; then fail "$mode: claude mcp list still lists agentfeedback: $list"; fi
  jq -e --arg u "$OTHER" '.mcpServers.other.url == $u' "$json" >/dev/null || fail "$mode: uninstall changed the unrelated entry"
  pass "$mode: uninstall removes only the stdio agentfeedback entry"

  expect installed install claude-code --server "$URL"
  [ -f "$dir/skills/agentfeedback/SKILL.md" ] || fail "$mode: no skill in $dir/skills"
  jq -e '.theme == "dark" and ([.hooks.Stop[].hooks[].command] | index("true") != null)' "$dir/settings.json" >/dev/null ||
    fail "$mode: install changed the unrelated settings: $(cat "$dir/settings.json")"
  hook=$(jq -r '[.hooks.Stop[].hooks[].command | select(test("agentfeedback"))][0] // empty' "$dir/settings.json")
  [ -n "$hook" ] || fail "$mode: no agentfeedback Stop hook in $dir/settings.json"
  fhook=$(jq -r '[.hooks.PostToolUseFailure[]?.hooks[].command | select(test("agentfeedback"))][0] // empty' "$dir/settings.json")
  [ -n "$fhook" ] || fail "$mode: no agentfeedback PostToolUseFailure hook in $dir/settings.json"
  grep -qF '<!-- agentfeedback:begin' "$dir/CLAUDE.md" || fail "$mode: no rule section in $dir/CLAUDE.md"
  shook=$(jq -r '[.hooks.SessionStart[]?.hooks[].command | select(test("agentfeedback"))][0] // empty' "$dir/settings.json")
  [ -n "$shook" ] || fail "$mode: no agentfeedback SessionStart hook in $dir/settings.json"
  out=$(cd /tmp && timeout 30 bash -c "$shook" </dev/null) || fail "$mode: the SessionStart hook command failed: $shook"
  grep -qF "agentfeedback submit friction" <<<"$out" || fail "$mode: the SessionStart hook printed no guidance: $out"
  pass "$mode: the rule section is in CLAUDE.md and the SessionStart hook prints the guidance"
  session="live-$mode-$$"
  payload=$(jq -cn --arg s "$session" '{session_id: $s, cwd: "/tmp", hook_event_name: "PostToolUseFailure", tool_name: "Bash",
    tool_input: {command: "npm test"}, error: "Exit code 1\nError: Cannot find module", is_interrupt: false}')
  out=$(cd /tmp && timeout 30 bash -c "$fhook" <<<"$payload") || fail "$mode: the PostToolUseFailure hook command failed: $fhook"
  [ -z "$out" ] || fail "$mode: the first failure printed a note: $out"
  out=$(cd /tmp && timeout 30 bash -c "$fhook" <<<"$payload") || fail "$mode: the PostToolUseFailure hook command failed: $fhook"
  jq -e '.hookSpecificOutput.hookEventName == "PostToolUseFailure" and (.hookSpecificOutput.additionalContext | contains("agentfeedback submit friction"))' <<<"$out" >/dev/null ||
    fail "$mode: the second failure printed no note: $out"
  out=$(cd /tmp && timeout 30 bash -c "$hook" <<<"$(jq -cn --arg s "$session" '{session_id: $s, cwd: "/tmp", hook_event_name: "Stop", stop_hook_active: false}')") ||
    fail "$mode: the Stop hook command failed: $hook"
  [ -z "$out" ] || fail "$mode: the Stop hook printed: $out"
  pass "$mode: the PostToolUseFailure hook prints the note on the second failure; the Stop hook prints nothing"

  # Exercise the real detached child, including ownership handoff and completion.
  export SWEEP_URL="$URL" AGENT_FEEDBACK_URL="$URL"
  agentfeedback config set sessions.quiet 10s >/dev/null
  python3 /opt/live/sweep.py
  out=$(cd /tmp && timeout 4 bash -c "$hook" <<<"$(jq -cn --arg s "$session" '{session_id: $s, cwd: "/tmp", hook_event_name: "Stop", stop_hook_active: false}')") ||
    fail "$mode: sweep blocked the installed Stop hook"
  [ -z "$out" ] || fail "$mode: sweep printed into the harness: $out"
  local last="$XDG_CACHE_HOME/agentfeedback/push.last-run.json"
  local started="$XDG_CACHE_HOME/agentfeedback/push.last-started"
  for _ in $(seq 100); do
    [ -s "$last" ] && break
    sleep 0.05
  done
  jq -e '.started != null and .finished != null' "$last" >/dev/null ||
    fail "$mode: detached session push did not finish"
  local first
  first=$(cat "$started")
  # The OSS fixture has no capture API. Restore enabled consent without changing
  # the run records so the repeat exercises delayed delivery, not unsupported.
  python3 /opt/live/sweep.py --keep-markers
  out=$(cd /tmp && timeout 4 bash -c "$hook" <<<"$(jq -cn --arg s "$session" '{session_id: $s, cwd: "/tmp", hook_event_name: "Stop", stop_hook_active: false}')") ||
    fail "$mode: repeated Stop hook failed"
  [ -z "$out" ] || fail "$mode: repeated Stop printed output"
  local second
  second=$(cat "$started")
  [ "$second" != "$first" ] || fail "$mode: repeated Stop did not schedule delayed delivery"
  out=$(cd /tmp && timeout 4 bash -c "$hook" <<<"$(jq -cn --arg s "$session" '{session_id: $s, cwd: "/tmp", hook_event_name: "Stop", stop_hook_active: false}')") ||
    fail "$mode: coalesced Stop hook failed"
  [ -z "$out" ] || fail "$mode: coalesced Stop printed output"
  [ "$(cat "$started")" = "$second" ] || fail "$mode: coalesced Stop spawned another child"
  local second_started
  second_started=$(jq -r .started <<<"$second")
  jq -e --arg started "$second_started" '.started != $started' "$last" >/dev/null ||
    fail "$mode: delayed sweep ignored the quiet interval"
  for _ in $(seq 400); do
    jq -e --arg started "$second_started" '.started == $started and .finished != null' "$last" >/dev/null && break
    sleep 0.05
  done
  jq -e --arg started "$second_started" '.started == $started and .finished != null' "$last" >/dev/null ||
    fail "$mode: delayed session push did not finish"
  unset AGENT_FEEDBACK_URL
  pass "$mode: cached enabled policy launches detached delivery; quiet triggers coalesce and finish"
  expect unchanged install claude-code --server "$URL"
  expect uninstalled uninstall claude-code
  [ ! -e "$dir/skills/agentfeedback" ] || fail "$mode: the skill is left in $dir/skills"
  [ ! -e "$dir/CLAUDE.md" ] || fail "$mode: the CLAUDE.md install created is left: $(cat "$dir/CLAUDE.md")"
  cmp -s /tmp/settings.before "$dir/settings.json" || fail "$mode: uninstall did not restore settings.json: $(cat "$dir/settings.json")"
  [ ! -e "$XDG_CONFIG_HOME/agentfeedback/install.json" ] || fail "$mode: the install manifest is left"
  pass "$mode: the skill and hooks install, run and uninstall, leaving settings.json as it was"
}

check unset
check set
