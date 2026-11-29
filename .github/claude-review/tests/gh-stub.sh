#!/usr/bin/env bash
# テスト用の gh。引数を GH_LOG へ 1 行で残し、compare API には GH_STUB_COMPARE / GH_STUB_DIFF のファイルを返す。
# 変数が空なら API の失敗として exit 1 で終える。
set -euo pipefail

printf '%s\n' "$*" >> "$GH_LOG"

case "$*" in
  *application/vnd.github.diff*)
    [ -n "${GH_STUB_DIFF:-}" ] || { printf 'stub: diff unavailable\n' >&2; exit 1; }
    cat "$GH_STUB_DIFF"
    ;;
  */compare/*)
    [ -n "${GH_STUB_COMPARE:-}" ] || { printf 'stub: compare unavailable\n' >&2; exit 1; }
    cat "$GH_STUB_COMPARE"
    ;;
  *)
    [ -z "${GH_STUB_FAIL_WRITE:-}" ] || { printf 'stub: write refused\n' >&2; exit 1; }
    ;;
esac
