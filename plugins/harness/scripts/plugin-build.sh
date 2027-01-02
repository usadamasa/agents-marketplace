#!/bin/bash
# plugin-build.sh
# harness の成果物をすべて ${CLAUDE_PLUGIN_DATA} へ建てる、plugin 共通の名前のビルドの入口。
# 1 つが失敗しても残りを建て、失敗があれば最後に 1 で終わる。
# --if-stale は失敗しても 0 で終わることがあるので、付けずに呼ぶ。
set -euo pipefail

SCRIPT_DIR=$(cd "$(dirname "$0")" && pwd)
readonly SCRIPT_DIR

rc=0
"$SCRIPT_DIR/build-analyze-tokens.sh" || rc=1
"$SCRIPT_DIR/build-guards.sh" || rc=1
"$SCRIPT_DIR/build-dream.sh" || rc=1
exit "$rc"
