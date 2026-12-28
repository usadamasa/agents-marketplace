#!/bin/bash
# build-analyze-tokens.sh [--if-stale]
# analyze-tokens を ${CLAUDE_PLUGIN_DATA}/bin/analyze-tokens へ建てる。
#
# 置き場を plugin の data にするのは、plugin の update で ${CLAUDE_PLUGIN_ROOT} が変わっても残り、
# SessionStart hook (Bash tool の sandbox の外で動く) から書けるため。
# 建て直しの判定は、入力の hash を stamp と比べて行う。入力は plugin 直下の go.mod と go.sum (あれば)、
# cmd/analyze-tokens と internal の下の *.go と *.json。*.json は go:embed で埋め込む価格表を拾うため。
#
# バイナリは、まず plugin の版の GitHub Release から取る (fetch-release-bin.sh)。plugin と一緒に配る release-binaries.sha256 と
# sha256 が合うときだけ使い、使えないときは go でビルドする。以下の go の扱いは、Release の物を使えなかったときの話。
#
# --if-stale は SessionStart hook 用。
# - 入力が前回のビルドと同じなら何もしない
# - go が無ければ黙って終わる。harness の他の skill は go を要らないので、セッションを止めず警告も出さない。
#   auditing-token-usage skill は、バイナリが無いことを呼ぶ前に確かめて利用者に伝える
# - ビルドに失敗しても、ほかのビルドに上書きされて置けなくても 0 で終わり、log の場所を stdout に 1 行出す (SessionStart の stdout は会話に入る)
set -euo pipefail

SCRIPT_DIR=$(cd "$(dirname "$0")" && pwd)
readonly SCRIPT_DIR
PLUGIN_ROOT=$(cd "$SCRIPT_DIR/.." && pwd)
readonly PLUGIN_ROOT

if_stale=false
case "${1:-}" in
  "") ;;
  --if-stale) if_stale=true ;;
  *)
    printf 'usage: %s [--if-stale]\n' "$0" >&2
    exit 2
    ;;
esac
readonly if_stale

if [ -z "${CLAUDE_PLUGIN_DATA:-}" ]; then
  printf 'build-analyze-tokens: CLAUDE_PLUGIN_DATA is not set\n' >&2
  exit 1
fi
case "$CLAUDE_PLUGIN_DATA" in
  /*) ;;
  *)
    printf 'build-analyze-tokens: CLAUDE_PLUGIN_DATA must be an absolute path: %s\n' "$CLAUDE_PLUGIN_DATA" >&2
    exit 1
    ;;
esac
readonly BIN_DIR="$CLAUDE_PLUGIN_DATA/bin"
readonly BIN="$BIN_DIR/analyze-tokens"
readonly STAMP="$BIN_DIR/analyze-tokens.stamp"
readonly LOG="$CLAUDE_PLUGIN_DATA/build-analyze-tokens.log"
readonly PLACE_ATTEMPTS=3

# hash_inputs は入力を決まった順に連結して stdout へ出す。
# go.sum は依存を持たない間は無いので、find で拾える分だけを入れる。
hash_inputs() {
  find "$PLUGIN_ROOT" -maxdepth 1 -type f \( -name go.mod -o -name go.sum \) -print0 | LC_ALL=C sort -z | xargs -0 cat
  find "$PLUGIN_ROOT/cmd/analyze-tokens" "$PLUGIN_ROOT/internal" -type f \( -name '*.go' -o -name '*.json' \) -print0 |
    LC_ALL=C sort -z | xargs -0 cat
}

if ! stamp=$(hash_inputs | git hash-object --stdin); then
  printf 'build-analyze-tokens: cannot hash the sources under %s\n' "$PLUGIN_ROOT" >&2
  exit 1
fi
readonly stamp

if [ "$if_stale" = true ] && [ -x "$BIN" ] && [ -f "$STAMP" ]; then
  if ! built=$(cat "$STAMP"); then
    printf 'build-analyze-tokens: cannot read %s\n' "$STAMP" >&2
    exit 1
  fi
  if [ "$built" = "$stamp" ]; then
    exit 0
  fi
fi

if ! mkdir -p "$BIN_DIR"; then
  printf 'build-analyze-tokens: mkdir failed: %s\n' "$BIN_DIR" >&2
  exit 1
fi

tmp_bin=""
tmp_copy=""
cleanup() {
  local file
  for file in "$tmp_bin" "$tmp_copy"; do
    if [ -n "$file" ]; then
      rm -f "$file"
    fi
  done
}
trap cleanup EXIT

if ! tmp_bin=$(mktemp "$BIN_DIR/.analyze-tokens.XXXXXX"); then
  printf 'build-analyze-tokens: mktemp failed in %s\n' "$BIN_DIR" >&2
  exit 1
fi

# plugin の版の Release にビルド済みのバイナリがあり、plugin と一緒に配る release-binaries.sha256 と sha256 が合えば、それを使う。
# 使えないとき (取れない、合わない、配っていない OS と CPU) は、理由を log に残して go でビルドする。
: >"$LOG"
if ! "$SCRIPT_DIR/fetch-release-bin.sh" analyze-tokens "$tmp_bin" >>"$LOG" 2>&1; then
  if ! command -v go >/dev/null 2>&1; then
    if [ "$if_stale" = true ]; then
      exit 0
    fi
    cat "$LOG" >&2
    printf 'build-analyze-tokens: go not found in PATH. Install Go (https://go.dev/doc/install) and run this script again\n' >&2
    exit 1
  fi
  # GOTOOLCHAIN=auto はこの呼び出しにだけ渡す。PATH の go が go.mod より古くても toolchain を取りに行ける。
  if ! GOTOOLCHAIN=auto go build -C "$PLUGIN_ROOT" -o "$tmp_bin" ./cmd/analyze-tokens >>"$LOG" 2>&1; then
    if [ "$if_stale" = true ]; then
      printf 'harness: analyze-tokens のビルドに失敗した。原因は %s にある\n' "$LOG"
      exit 0
    fi
    cat "$LOG" >&2
    printf 'build-analyze-tokens: go build failed (log: %s)\n' "$LOG" >&2
    exit 1
  fi
fi

# install_file MODE DST は stdin の中身で DST を置き換える。DST が無くなる瞬間を作らないよう、同じディレクトリから mv する。
install_file() {
  if ! tmp_copy=$(mktemp "$BIN_DIR/.analyze-tokens.copy.XXXXXX"); then
    printf 'build-analyze-tokens: mktemp failed in %s\n' "$BIN_DIR" >&2
    exit 1
  fi
  if ! cat >"$tmp_copy"; then
    printf 'build-analyze-tokens: write failed: %s\n' "$tmp_copy" >&2
    exit 1
  fi
  if ! chmod "$1" "$tmp_copy"; then
    printf 'build-analyze-tokens: chmod failed: %s\n' "$tmp_copy" >&2
    exit 1
  fi
  if ! mv "$tmp_copy" "$2"; then
    printf 'build-analyze-tokens: mv failed: %s -> %s\n' "$tmp_copy" "$2" >&2
    exit 1
  fi
  tmp_copy=""
}

# place_binary は $tmp_bin と $stamp を置き場へ置く。上書きされ続けて置けなければ 1 を返す。
# 古いバージョンの plugin のビルドが同時に動いていると、置いたバイナリを上書きされることがある。
# SessionStart hook を待たせないよう lock は取らず、置いた結果を確かめて置き直す。
# 古いバイナリに新しい stamp が付くと次の --if-stale がビルドを省くので、stamp を書く前と後の両方で確かめる。
place_binary() {
  local i
  for ((i = 0; i < PLACE_ATTEMPTS; i++)); do
    install_file 755 "$BIN" <"$tmp_bin"
    cmp -s "$tmp_bin" "$BIN" || continue
    install_file 600 "$STAMP" <<<"$stamp"
    if cmp -s "$tmp_bin" "$BIN"; then
      return 0
    fi
  done
  return 1
}

if ! place_binary; then
  rm -f "$STAMP"
  printf 'build-analyze-tokens: analyze-tokens was overwritten by another build %d times: %s\n' "$PLACE_ATTEMPTS" "$BIN" >>"$LOG"
  if [ "$if_stale" = true ]; then
    printf 'harness: ほかのビルドに上書きされ、今のバージョンの analyze-tokens を置けなかった。記録は %s にある\n' "$LOG"
    exit 0
  fi
  cat "$LOG" >&2
  exit 1
fi

if [ "$if_stale" = false ]; then
  printf 'built %s\n' "$BIN"
fi
