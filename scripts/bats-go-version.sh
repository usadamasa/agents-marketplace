#!/usr/bin/env bash
# 引数の plugin のうち go.mod を持つものから、go ディレクティブの最も新しいバージョンを出す。
# CI の bats-test の setup-go が使う。go.mod を持つ plugin が無ければ何も出さない。
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
readonly ROOT

versions=()
for plugin in "$@"; do
  mod="$ROOT/plugins/$plugin/go.mod"
  [ -f "$mod" ] || continue
  if ! v=$(awk '$1 == "go" { print $2; found = 1; exit } END { exit !found }' "$mod"); then
    printf 'go directive not found: %s\n' "$mod" >&2
    exit 1
  fi
  versions+=("$v")
done

if [ "${#versions[@]}" -gt 0 ]; then
  printf '%s\n' "${versions[@]}" | sort -V | tail -n 1
fi
