#!/usr/bin/env bash
# テスト用の gh。引数を GH_LOG へ 1 行で残し、読み取りの API には GH_STUB_* のファイルを返す。
# 変数が空なら API の失敗として exit 1 で終える (GH_STUB_REVIEWS だけは空なら前のレビューが無い応答を返す)。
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
  *minimizeComment*)
    [ -z "${GH_STUB_FAIL_MINIMIZE:-}" ] || { printf 'stub: minimize refused\n' >&2; exit 1; }
    printf '{"data":{"minimizeComment":{"minimizedComment":{"isMinimized":true}}}}\n'
    ;;
  "api graphql"*)
    if [ -n "${GH_STUB_REVIEWS:-}" ]; then
      cat "$GH_STUB_REVIEWS"
    else
      printf '{"data":{"repository":{"pullRequest":{"reviews":{"nodes":[]}}}}}\n'
    fi
    ;;
  "api repos/"*"/labels/"*)
    [ -z "${GH_STUB_LABEL_MISSING:-}" ] || { printf 'stub: HTTP 404: Not Found\n' >&2; exit 1; }
    printf '{"name":"label"}\n'
    ;;
  "api --method POST repos/"*"/issues/"*"/labels"*)
    [ -z "${GH_STUB_FAIL_ADD_LABEL:-}" ] || { printf 'stub: add label refused\n' >&2; exit 1; }
    printf '[]\n'
    ;;
  "api --method POST repos/"*"/pulls/"*"/reviews"*)
    [ -z "${GH_STUB_FAIL_WRITE:-}" ] || { printf 'stub: write refused\n' >&2; exit 1; }
    printf '{"node_id":"R_new"}\n'
    ;;
  *)
    [ -z "${GH_STUB_FAIL_WRITE:-}" ] || { printf 'stub: write refused\n' >&2; exit 1; }
    ;;
esac
