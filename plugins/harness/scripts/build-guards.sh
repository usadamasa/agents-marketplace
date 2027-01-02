#!/bin/bash
# build-guards.sh [--if-stale]
# guard-bash と guard-home-dir を ${CLAUDE_PLUGIN_DATA}/bin/ へ建てる。
#
# 置き場を plugin の data にするのは、plugin の update で ${CLAUDE_PLUGIN_ROOT} が変わっても残り、
# SessionStart hook (Bash tool の sandbox の外で動く) から書けるため。
# 建て直しの判定は guard ごとに、入力の hash を stamp と比べて行う。入力は plugin 直下の go.mod と go.sum、
# cmd/<guard> と internal の下の *.go。
#
# バイナリは、まず plugin の版の GitHub Release から取る (fetch-release-bin.sh)。plugin と一緒に配る release-binaries.sha256 と
# sha256 が合うときだけ使い、使えないときは go でビルドする。以下の go の扱いは、Release の物を使えなかったときの話。
#
# --if-stale は SessionStart hook 用。
# - 入力が前回のビルドと同じなら何もしない (go が無くても黙って終わる)
# - go が無ければ 1 行知らせて 0 で終わる。guard のバイナリが無い間、PreToolUse の入口は deny を返すので、
#   会話の中で原因が分かるようにする (SessionStart の stdout は会話に入る)
# - ビルドに失敗しても、ほかのビルドに上書きされて置けなくても 0 で終わり、log の場所を stdout に 1 行出す
#
# 1 つの guard のビルドが失敗しても、ほかのビルドに上書きされて置けなくても、残りの guard は用意する。
# --if-stale 無しは、どれかが置けなければ最後に 1 で終わる
set -euo pipefail

SCRIPT_DIR=$(cd "$(dirname "$0")" && pwd)
readonly SCRIPT_DIR
PLUGIN_ROOT=$(cd "$SCRIPT_DIR/.." && pwd)
readonly PLUGIN_ROOT
readonly GUARDS="guard-bash guard-home-dir"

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
  printf 'build-guards: CLAUDE_PLUGIN_DATA is not set\n' >&2
  exit 1
fi
case "$CLAUDE_PLUGIN_DATA" in
  /*) ;;
  *)
    printf 'build-guards: CLAUDE_PLUGIN_DATA must be an absolute path: %s\n' "$CLAUDE_PLUGIN_DATA" >&2
    exit 1
    ;;
esac
readonly BIN_DIR="$CLAUDE_PLUGIN_DATA/bin"
readonly LOG="$CLAUDE_PLUGIN_DATA/build-guards.log"
readonly PLACE_ATTEMPTS=3

# hash_inputs GUARD は GUARD の入力を決まった順に連結して stdout へ出す。
hash_inputs() {
  find "$PLUGIN_ROOT" -maxdepth 1 -type f \( -name go.mod -o -name go.sum \) -print0 | LC_ALL=C sort -z | xargs -0 cat
  find "$PLUGIN_ROOT/cmd/$1" "$PLUGIN_ROOT/internal" -type f -name '*.go' -print0 | LC_ALL=C sort -z | xargs -0 cat
}

# stamp_of GUARD は GUARD の入力の hash を出す。
stamp_of() {
  local stamp
  if ! stamp=$(hash_inputs "$1" | git hash-object --stdin); then
    printf 'build-guards: cannot hash the sources of %s under %s\n' "$1" "$PLUGIN_ROOT" >&2
    return 1
  fi
  printf '%s\n' "$stamp"
}

# is_fresh GUARD STAMP はバイナリがあり、前回のビルドの stamp が STAMP と同じなら 0 を返す。
is_fresh() {
  local built
  [ -x "$BIN_DIR/$1" ] && [ -f "$BIN_DIR/$1.stamp" ] || return 1
  built=$(cat "$BIN_DIR/$1.stamp") || return 1
  [ "$built" = "$2" ]
}

stale=""
for guard in $GUARDS; do
  stamp=$(stamp_of "$guard")
  if [ "$if_stale" = true ] && is_fresh "$guard" "$stamp"; then
    continue
  fi
  stale="$stale $guard"
done
if [ -z "$stale" ]; then
  exit 0
fi

if ! mkdir -p "$BIN_DIR"; then
  printf 'build-guards: mkdir failed: %s\n' "$BIN_DIR" >&2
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

# install_file MODE DST は stdin の中身で DST を置き換える。DST が無くなる瞬間を作らないよう、同じディレクトリから mv する。
install_file() {
  if ! tmp_copy=$(mktemp "$BIN_DIR/.guard.copy.XXXXXX"); then
    printf 'build-guards: mktemp failed in %s\n' "$BIN_DIR" >&2
    exit 1
  fi
  if ! cat >"$tmp_copy"; then
    printf 'build-guards: write failed: %s\n' "$tmp_copy" >&2
    exit 1
  fi
  if ! chmod "$1" "$tmp_copy"; then
    printf 'build-guards: chmod failed: %s\n' "$tmp_copy" >&2
    exit 1
  fi
  if ! mv "$tmp_copy" "$2"; then
    printf 'build-guards: mv failed: %s -> %s\n' "$tmp_copy" "$2" >&2
    exit 1
  fi
  tmp_copy=""
}

# place_guard GUARD STAMP は $tmp_bin と STAMP を GUARD の置き場へ置く。上書きされ続けて置けなければ 1 を返す。
# 古いバージョンの plugin のビルドが同時に動いていると、置いたバイナリを上書きされることがある。
# SessionStart hook を待たせないよう lock は取らず、置いた結果を確かめて置き直す。
# 古いバイナリに新しい stamp が付くと次の --if-stale がビルドを省くので、stamp を書く前と後の両方で確かめる。
place_guard() {
  local -r bin="$BIN_DIR/$1"
  local i
  for ((i = 0; i < PLACE_ATTEMPTS; i++)); do
    install_file 755 "$bin" <"$tmp_bin"
    cmp -s "$tmp_bin" "$bin" || continue
    install_file 600 "$bin.stamp" <<<"$2"
    if cmp -s "$tmp_bin" "$bin"; then
      return 0
    fi
  done
  return 1
}

: >"$LOG"
# ビルドの失敗と、ほかのビルドに上書きされて置けなかったことを覚えておき、残りの guard を済ませてから終了コードを決める
failed=false
for guard in $stale; do
  stamp=$(stamp_of "$guard")
  if ! tmp_bin=$(mktemp "$BIN_DIR/.$guard.XXXXXX"); then
    printf 'build-guards: mktemp failed in %s\n' "$BIN_DIR" >&2
    exit 1
  fi
  # plugin の版の Release にビルド済みのバイナリがあり、plugin と一緒に配る release-binaries.sha256 と sha256 が合えば、それを使う。
  # 使えないとき (取れない、合わない、配っていない OS と CPU) は、理由を log に残して go でビルドする。
  if ! "$SCRIPT_DIR/fetch-release-bin.sh" "$guard" "$tmp_bin" >>"$LOG" 2>&1; then
    if ! command -v go >/dev/null 2>&1; then
      if [ "$if_stale" = true ]; then
        printf 'harness: Release のビルド済みの %s を使えず、go も PATH に無いためビルドできない。記録は %s にある。バイナリが無い間、guard の対象のツール呼び出しは deny される。Go を入れてセッションを開き直す\n' "$guard" "$LOG"
        exit 0
      fi
      cat "$LOG" >&2
      printf 'build-guards: go not found in PATH. Install Go (https://go.dev/doc/install) and run this script again\n' >&2
      exit 1
    fi
    # GOTOOLCHAIN=auto はこの呼び出しにだけ渡す。PATH の go が go.mod より古くても toolchain を取りに行ける。
    if ! GOTOOLCHAIN=auto go build -C "$PLUGIN_ROOT" -o "$tmp_bin" "./cmd/$guard" >>"$LOG" 2>&1; then
      if [ "$if_stale" = true ]; then
        printf 'harness: %s のビルドに失敗した。原因は %s にある。バイナリが無い間、guard の対象のツール呼び出しは deny される\n' "$guard" "$LOG"
      else
        cat "$LOG" >&2
        printf 'build-guards: go build failed for %s (log: %s)\n' "$guard" "$LOG" >&2
      fi
      # バイナリの無い guard は対象のツール呼び出しを deny するので、残りの guard のビルドを続ける
      failed=true
      cleanup
      continue
    fi
  fi
  if ! place_guard "$guard" "$stamp"; then
    rm -f "$BIN_DIR/$guard.stamp"
    printf 'build-guards: %s was overwritten by another build %d times: %s\n' "$guard" "$PLACE_ATTEMPTS" "$BIN_DIR/$guard" >>"$LOG"
    if [ "$if_stale" = true ]; then
      printf 'harness: ほかのビルドに上書きされ、今のバージョンの %s を置けなかった。記録は %s にある\n' "$guard" "$LOG"
    else
      cat "$LOG" >&2
    fi
    failed=true
  elif [ "$if_stale" = false ]; then
    printf 'built %s\n' "$BIN_DIR/$guard"
  fi
  cleanup
done

if [ "$failed" = true ] && [ "$if_stale" = false ]; then
  exit 1
fi
