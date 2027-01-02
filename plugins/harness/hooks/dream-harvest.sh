#!/bin/bash
# Stop hook: ${CLAUDE_PLUGIN_DATA}/bin/dream harvest --incremental --detach を exec する。
#
# dream (記憶階層の consolidation) の Harvest phase を、全プロジェクト横断で Stop のたびに回す。
# detach・ログ・失敗の時刻付けはバイナリ側 (cmd/dream) が持つ。
# この hook が担うのはバイナリの場所の解決だけで、無ければ何もしない (SessionStart の build-dream.sh が用意する)。
# guard と違い、収集が 1 回抜けても次の Stop で拾い直せるので、バイナリが無いことを会話へ知らせない。
#
# この hook は transcript を読まない。読むのは起こしたバイナリで、Stop の時点で書き切れていないセッションを
# 次の harvest で読み直す前提は skills/dream/references/cli.md の「Stop hook 連携」にある。
#
# stdout は Claude Code が読むので何も出さない。
set -euo pipefail

data="${CLAUDE_PLUGIN_DATA:-}"
case "$data" in
  /*) ;;
  *) exit 0 ;;
esac

bin="$data/bin/dream"
[ -x "$bin" ] || exit 0

# バイナリの出力が context へ混ざらないよう stdout も stderr へ寄せる。
exec "$bin" harvest --incremental --detach >&2
