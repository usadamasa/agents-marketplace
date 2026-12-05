#!/usr/bin/env bash
# 引数の plugin の tests/ を順に bats で回す。CI の bats-test が呼ぶ。
# 1 つが落ちても残りを回し、落ちた plugin の名前を最後に出して exit 1 にする。
set -euo pipefail

if [ "$#" -eq 0 ]; then
  printf 'usage: %s <plugin>...\n' "$0" >&2
  exit 2
fi

ROOT=$(cd "$(dirname "$0")/.." && pwd)
readonly ROOT

failed=()
for plugin in "$@"; do
  printf '::group::bats %s\n' "$plugin"
  if ! bats "$ROOT/plugins/$plugin/tests"; then
    failed+=("$plugin")
  fi
  printf '::endgroup::\n'
done

if [ "${#failed[@]}" -gt 0 ]; then
  printf '::error::bats failed: %s\n' "${failed[*]}"
  exit 1
fi
