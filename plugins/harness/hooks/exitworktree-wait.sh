#!/bin/bash
# exitworktree-wait.sh
# ExitWorktree の PreToolUse hook の入口。${CLAUDE_PLUGIN_DATA}/bin/exitworktree-wait を stdin ごと exec する。
#
# guard ではないので、バイナリが無いときは stderr に 1 行残して通し、ExitWorktree 自身の判定に任せる。
# ビルドは SessionStart の build-guards.sh が行う。
set -uo pipefail

data="${CLAUDE_PLUGIN_DATA:-}"
if [ -z "$data" ]; then
  printf 'harness: CLAUDE_PLUGIN_DATA が渡っていないため、exitworktree-wait を飛ばした\n' >&2
  exit 0
fi

bin="$data/bin/exitworktree-wait"
if [ ! -x "$bin" ]; then
  printf 'harness: %s が無いため、exitworktree-wait を飛ばした。ビルドの結果は %s にある\n' "$bin" "$data/build-guards.log" >&2
  exit 0
fi

exec "$bin"
