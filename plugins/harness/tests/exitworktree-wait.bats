#!/usr/bin/env bats
# ExitWorktree の remove の前に待ち合わせる hook の入口 (hooks/exitworktree-wait.sh) と hooks.json の配線のテスト。
#
# この hook は guard ではない。バイナリが無い・失敗したときは通し、ExitWorktree 自身の判定に任せる。
bats_require_minimum_version 1.5.0

PLUGIN_ROOT="$(cd "$(dirname "$BATS_TEST_FILENAME")/.." && pwd)"
ENTRY="$PLUGIN_ROOT/hooks/exitworktree-wait.sh"
HOOKS_JSON="$PLUGIN_ROOT/hooks/hooks.json"
INPUT='{"session_id":"s","cwd":"/workspace","tool_name":"ExitWorktree","tool_input":{"action":"remove"}}'

# 入口の shebang は #!/bin/bash (macOS では 3.2)。bash 4 以降の機能の混入を検知できるよう、/bin/bash で動かす。
run_entry() {
  run "${HOOK_BASH:-/bin/bash}" "$ENTRY" "$@"
}

exitworktree_hook() {
  jq -c '[.hooks.PreToolUse[] | select(.matcher == "ExitWorktree") | .hooks[]] | if length == 1 then .[0] else error("want 1 hook") end' "$HOOKS_JSON"
}

@test "hooks.json: ExitWorktree に入口が付き、CLAUDE_PLUGIN_DATA を明示して渡す" {
  run exitworktree_hook
  [ "$status" -eq 0 ]
  printf '%s' "$output" | jq -e '.type == "command"
    and (.command | startswith("CLAUDE_PLUGIN_DATA=\"${CLAUDE_PLUGIN_DATA}\" "))
    and (.command | endswith("/hooks/exitworktree-wait.sh\""))' >/dev/null
}

# 待つ上限 (90 秒) を hook の timeout より先に切らし、上限を超えたときに timeout で落ちず通るようにする。
@test "hooks.json: ExitWorktree の hook の timeout は待つ上限 90 秒より長く、失敗しても止めない" {
  run exitworktree_hook
  [ "$status" -eq 0 ]
  printf '%s' "$output" | jq -e '.timeout > 90 and (has("onFailure") | not)' >/dev/null
}

@test "入口のスクリプトは実行できる" {
  [ -x "$ENTRY" ]
}

@test "build-guards.sh は exitworktree-wait もビルドする" {
  run grep -E '^readonly GUARDS=".*\bexitworktree-wait\b' "$PLUGIN_ROOT/scripts/build-guards.sh"
  [ "$status" -eq 0 ]
}

@test "バイナリが無ければ、何も出さずに 0 で通す" {
  local data="$BATS_TEST_TMPDIR/data"
  mkdir -p "$data"
  CLAUDE_PLUGIN_DATA="$data" run --separate-stderr "${HOOK_BASH:-/bin/bash}" "$ENTRY" <<<"$INPUT"

  [ "$status" -eq 0 ]
  [ -z "$output" ]
  [[ "$stderr" == *"$data/bin/exitworktree-wait"* ]]
}

@test "CLAUDE_PLUGIN_DATA が空なら、何も出さずに 0 で通す" {
  CLAUDE_PLUGIN_DATA="" run --separate-stderr "${HOOK_BASH:-/bin/bash}" "$ENTRY" <<<"$INPUT"

  [ "$status" -eq 0 ]
  [ -z "$output" ]
}

@test "バイナリがあれば、stdin を渡して実行し、出力と終了コードをそのまま返す" {
  local data="$BATS_TEST_TMPDIR/data"
  mkdir -p "$data/bin"
  printf '#!/bin/sh\ncat\nexit 3\n' >"$data/bin/exitworktree-wait"
  chmod +x "$data/bin/exitworktree-wait"
  CLAUDE_PLUGIN_DATA="$data" run_entry <<<"$INPUT"

  [ "$status" -eq 3 ]
  [ "$output" = "$INPUT" ]
}
