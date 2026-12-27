#!/usr/bin/env bash
# marketplace.json の相対パス source を 1 つずつ claude plugin validate --strict にかける。
# marketplace の validate は source のディレクトリが無くても通るため、ここで存在も確かめる。
# SKILL.md の ${user_config.<key>} と plugin.json の userConfig の食い違いも、validate が見ないのでここで落とす。
# コードの中の参照も置換されるため、説明のための例はコードかどうかで見分けず、キーを KEY と書いたものを例として扱う。
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
readonly ROOT
readonly MANIFEST="$ROOT/.claude-plugin/marketplace.json"

for cmd in jq claude; do
  if ! command -v "$cmd" >/dev/null; then
    printf 'ERROR: command not found: %s\n' "$cmd" >&2
    exit 1
  fi
done

if ! err=$(jq empty "$MANIFEST" 2>&1); then
  printf 'ERROR: invalid JSON: %s: %s\n' "$MANIFEST" "$err" >&2
  exit 1
fi

sources=$(jq -r '.plugins[].source | strings' "$MANIFEST")
readonly sources

if [ -z "$sources" ]; then
  printf 'no relative-path plugins in %s\n' "$MANIFEST"
  exit 0
fi

# 宣言の無いキーを参照する SKILL.md と、plugin のどこからも読まれない宣言を stderr に出す。あれば 1 を返す
check_user_config() {
  local -r src=$1 dir=$2
  local declared refs file line ref key env_key status rc=0

  if ! declared=$(jq -r '.userConfig // {} | keys[]' "$dir/.claude-plugin/plugin.json"); then
    printf 'ERROR: %s: cannot read userConfig from plugin.json\n' "$src" >&2
    return 1
  fi

  status=0
  refs=$(cd "$dir" && grep -rnoE --include=SKILL.md '\$\{user_config\.[A-Za-z0-9_-]+\}' .) || status=$?
  if [ "$status" -gt 1 ]; then
    printf 'ERROR: %s: cannot search SKILL.md for user_config\n' "$src" >&2
    return 1
  fi
  while IFS=: read -r file line ref; do
    [ -n "$file" ] || continue
    key=${ref#*user_config.}
    key=${key%\}}
    if [ "$key" = KEY ] || grep -qxF -e "$key" <<<"$declared"; then
      continue
    fi
    printf 'ERROR: %s: %s:%s: user_config key is not declared in plugin.json: %s\n' \
      "$src" "${file#./}" "$line" "$key" >&2
    rc=1
  done <<<"$refs"

  while IFS= read -r key; do
    [ -n "$key" ] || continue
    # hook には大文字のキーの環境変数で渡る。README と references の参照は置換されないので、読んだことに数えない
    env_key=$(tr '[:lower:]' '[:upper:]' <<<"$key")
    status=0
    grep -rqE --exclude=README.md --exclude-dir=references \
      "\\\$\{user_config\.$key\}|CLAUDE_PLUGIN_OPTION_$env_key([^A-Z0-9_]|\$)" "$dir" || status=$?
    if [ "$status" -eq 1 ]; then
      printf 'ERROR: %s: userConfig key is declared but never read: %s\n' "$src" "$key" >&2
      rc=1
    elif [ "$status" -gt 1 ]; then
      printf 'ERROR: %s: cannot search for user_config key: %s\n' "$src" "$key" >&2
      rc=1
    fi
  done <<<"$declared"

  return "$rc"
}

rc=0
while IFS= read -r src; do
  dir="$ROOT/${src#./}"
  if [ ! -f "$dir/.claude-plugin/plugin.json" ]; then
    printf 'ERROR: plugin.json not found for source %s: %s\n' "$src" "$dir" >&2
    rc=1
    continue
  fi
  printf '== %s\n' "$src"
  if ! claude plugin validate --strict "$dir"; then
    rc=1
  fi
  if ! check_user_config "$src" "$dir"; then
    rc=1
  fi
done <<<"$sources"

exit "$rc"
