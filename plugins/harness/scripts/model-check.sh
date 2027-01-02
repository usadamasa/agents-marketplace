#!/bin/bash
# model-check.sh
# models/ の TLA+ のモデルを TLC で全部回す。cfg ごとに期待 (holds: 反例なし / violated: 反例が出る) を持ち、
# 期待と違えば exit 1 にする。設計を変えるときは、先にモデルへ写して holds のまま通ることを見てから実装する。
#
# tlc が PATH に要る。無ければ nix で回す:
#   nix shell nixpkgs#tlaplus -c plugins/harness/scripts/model-check.sh
#
# TLC は標準モジュールを java.io.tmpdir に展開し、探索の状態を -metadir に書く。どちらも MODEL_CHECK_TMP
# (既定は cwd の ./tmp/tlc) の下にする (sandbox の中では /var/folders に書けない)。
# TLC の exit code は 0 が反例なし、12 が不変条件の違反。
set -euo pipefail

PLUGIN_ROOT=$(cd "$(dirname "$0")/.." && pwd)
readonly PLUGIN_ROOT
tmp="${MODEL_CHECK_TMP:-$PWD/tmp/tlc}"
readonly tmp

if ! command -v tlc >/dev/null 2>&1; then
  printf 'model-check: tlc not found in PATH. Run: nix shell nixpkgs#tlaplus -c %s\n' "$0" >&2
  exit 1
fi

failed=0

# run <dir> <module> <cfg> <holds|violated>
# cfg を 1 つ回し、期待と突き合わせる。
run() {
  local -r dir="$PLUGIN_ROOT/$1" module=$2 cfg=$3 expect=$4
  local -r work="$tmp/$cfg" log="$tmp/$cfg.log"
  local rc=0
  rm -rf "$work"
  mkdir -p "$work"
  JAVA_TOOL_OPTIONS="${JAVA_TOOL_OPTIONS:-} -Djava.io.tmpdir=$work" \
    tlc -metadir "$work/states" -config "$dir/$cfg" "$dir/$module.tla" >"$log" 2>&1 || rc=$?
  case "$expect:$rc" in
    holds:0) printf 'ok   %s/%s: 反例なし\n' "$1" "$cfg" ;;
    violated:12) printf 'ok   %s/%s: 反例あり (trace は %s)\n' "$1" "$cfg" "$log" ;;
    *)
      printf 'NG   %s/%s: exit %d (期待 %s)。log: %s\n' "$1" "$cfg" "$rc" "$expect" "$log"
      failed=1
      ;;
  esac
}

# 日付のファイルを lock 無しで読んで書き直すと、並行の harvest の record を落とす (NoLostRecord の反例)。
run models/harvest Harvest HarvestRace.cfg violated
# 落とした record は --incremental の LastRunTS より前なので、次の harvest も拾わない (FinalComplete の反例)。
run models/harvest Harvest HarvestRaceStays.cfg violated
# --incremental でなければ次の harvest が拾い直す。
run models/harvest Harvest HarvestRaceFull.cfg holds
# harvest の置き場の lock の中で日付のファイルを読んでから書く。
run models/harvest Harvest HarvestLocked.cfg holds

exit "$failed"
