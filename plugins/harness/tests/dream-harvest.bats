#!/usr/bin/env bats
# Stop hook (hooks/dream-harvest.sh) の分岐と hooks.json の配線のテスト。
#
# - バイナリが無ければ何もせず exit 0 (SessionStart の build-dream.sh が用意するまで待つ)
# - あれば `harvest --incremental --detach` を exec する。detach とログはバイナリ側の責務 (cmd/dream)
#
# Stop hook の stdout は Claude Code が読むので、どの分岐でも stdout を空に保つ。
bats_require_minimum_version 1.5.0

PLUGIN_ROOT="$(cd "$(dirname "$BATS_TEST_FILENAME")/.." && pwd)"
HOOK="$PLUGIN_ROOT/hooks/dream-harvest.sh"
HOOKS_JSON="$PLUGIN_ROOT/hooks/hooks.json"

setup() {
  DATA="$BATS_TEST_TMPDIR/data"
  mkdir -p "$DATA/bin"
}

# hook の shebang は #!/bin/bash (macOS では 3.2)。bash 4 以降の機能の混入を検知できるよう、/bin/bash で動かす。
run_hook() {
  run --separate-stderr env CLAUDE_PLUGIN_DATA="$1" "${HOOK_BASH:-/bin/bash}" "$HOOK"
}

# make_fake_dream BODY は BODY を本体にした偽の dream を置く。
make_fake_dream() {
  printf '#!/bin/sh\n%s\n' "$1" >"$DATA/bin/dream"
  chmod +x "$DATA/bin/dream"
}

@test "hooks.json: Stop で dream-harvest.sh を CLAUDE_PLUGIN_DATA を渡して呼ぶ" {
  run jq -e '[.hooks.Stop[].hooks[]] | length == 1 and all(.type == "command" and .timeout == 10
    and .command == "CLAUDE_PLUGIN_DATA=\"${CLAUDE_PLUGIN_DATA}\" \"${CLAUDE_PLUGIN_ROOT}/hooks/dream-harvest.sh\"")' "$HOOKS_JSON"
  [ "$status" -eq 0 ]
}

@test "hooks.json: SessionStart で dream をビルドする" {
  run jq -e '[.hooks.SessionStart[].hooks[].command] | any(test("scripts/build-dream.sh\" --if-stale$"))' "$HOOKS_JSON"
  [ "$status" -eq 0 ]
}

@test "hook とビルドの script は実行できる" {
  [ -x "$HOOK" ]
  [ -x "$PLUGIN_ROOT/scripts/build-dream.sh" ]
}

@test "バイナリが無ければ何もせず exit 0 (stdout も stderr も空)" {
  run_hook "$DATA"
  [ "$status" -eq 0 ]
  [ -z "$output" ]
  [ -z "$stderr" ]
}

@test "CLAUDE_PLUGIN_DATA が空か相対パスなら何もせず exit 0" {
  local data
  for data in "" "relative/data"; do
    run_hook "$data"
    [ "$status" -eq 0 ]
    [ -z "$output" ]
    [ -z "$stderr" ]
  done
}

@test "バイナリがあれば harvest --incremental --detach を exec し、stdout は空" {
  make_fake_dream "printf '%s\n' \"\$*\" >'$BATS_TEST_TMPDIR/calls'"

  run_hook "$DATA"
  [ "$status" -eq 0 ]
  [ -z "$output" ]
  [ "$(<"$BATS_TEST_TMPDIR/calls")" = "harvest --incremental --detach" ]
}

@test "バイナリの stdout は stderr へ寄せる (context を汚さない)" {
  make_fake_dream 'printf "to stdout\n"'

  run_hook "$DATA"
  [ "$status" -eq 0 ]
  [ -z "$output" ]
  [ "$stderr" = "to stdout" ]
}

@test "バイナリの終了コードをそのまま返す" {
  make_fake_dream 'exit 3'

  run_hook "$DATA"
  [ "$status" -eq 3 ]
  [ -z "$output" ]
}
