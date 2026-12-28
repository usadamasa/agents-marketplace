#!/bin/bash
# plugin-build.sh
# visuals の成果物をすべて ${CLAUDE_PLUGIN_DATA} へ建てる、plugin 共通の名前のビルドの入口。
# --if-stale は失敗しても 0 で終わることがあるので、付けずに呼ぶ。
set -euo pipefail

SCRIPT_DIR=$(cd "$(dirname "$0")" && pwd)
readonly SCRIPT_DIR

"$SCRIPT_DIR/build-cleanshot-capture.sh"
