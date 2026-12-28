#!/usr/bin/env bats
# plugins/<plugin>/scripts/fetch-release-bin.sh と、それを呼ぶ build-guards.sh の分岐を検証する。
#
# Release から取ったバイナリは、plugin と一緒に配る release-binaries.sha256 と合うときだけ使う。
# guard のバイナリは許可の判定そのものなので、合わない物を置かないことと、
# 使えないときに今までどおり go のビルドへ進むことを見る。

bats_require_minimum_version 1.5.0

setup() {
  REPO_ROOT="$(cd "$BATS_TEST_DIRNAME/.." && pwd)"
  # plugin の最小の写し。script は自分の位置から plugin root を決める
  PLUGIN="$BATS_TEST_TMPDIR/plugin"
  mkdir -p "$PLUGIN/scripts" "$PLUGIN/.claude-plugin" "$PLUGIN/cmd/guard-bash" "$PLUGIN/cmd/guard-home-dir" "$PLUGIN/internal"
  cp "$REPO_ROOT/plugins/harness/scripts/fetch-release-bin.sh" "$REPO_ROOT/plugins/harness/scripts/build-guards.sh" "$PLUGIN/scripts/"
  printf '{\n  "name": "harness",\n  "version": "2026.0102.3"\n}\n' >"$PLUGIN/.claude-plugin/plugin.json"
  printf 'module example.com/harness\n' >"$PLUGIN/go.mod"
  printf 'package main\n' >"$PLUGIN/cmd/guard-bash/main.go"
  printf 'package main\n' >"$PLUGIN/cmd/guard-home-dir/main.go"
  printf 'package internal\n' >"$PLUGIN/internal/x.go"

  export CLAUDE_PLUGIN_DATA="$BATS_TEST_TMPDIR/data"
  export CALLS="$BATS_TEST_TMPDIR/calls"
  export RELEASE_BODY="$BATS_TEST_TMPDIR/release-body"
  printf '#!/bin/bash\necho released\n' >"$RELEASE_BODY"

  # PATH には script が使う実コマンドと、curl と go の代役だけを載せる
  BIN="$BATS_TEST_TMPDIR/bin"
  mkdir -p "$BIN"
  local tool path
  for tool in bash cat chmod cmp dirname find git mkdir mktemp mv rm sort xargs uname sha256sum shasum; do
    # rm は PATH の先頭の代役ではなく実物を使う
    path=$(PATH="/usr/bin:/bin:$PATH" command -v "$tool") || continue
    ln -s "$path" "$BIN/$tool"
  done
  # curl の代役: URL を記録し、CURL_FAIL が無ければ RELEASE_BODY を --output の先へ写す
  cat >"$BIN/curl" <<'EOF'
#!/bin/bash
dest=""; url=""
while [ "$#" -gt 0 ]; do
  case "$1" in
    --output) dest="$2"; shift 2 ;;
    --proto | --proto-redir | --connect-timeout | --max-time) shift 2 ;;
    -*) shift ;;
    *) url="$1"; shift ;;
  esac
done
echo "curl $url" >>"$CALLS"
if [ -n "${CURL_FAIL:-}" ]; then
  echo "curl: (22) The requested URL returned error: 404" >&2
  exit 22
fi
cat "$RELEASE_BODY" >"$dest"
EOF
  # go の代役: -o の先へ「built」を出すスクリプトを置く
  cat >"$BIN/go" <<'EOF'
#!/bin/bash
echo "go $*" >>"$CALLS"
out=""
while [ "$#" -gt 0 ]; do
  case "$1" in
    -o) out="$2"; shift 2 ;;
    *) shift ;;
  esac
done
printf '#!/bin/bash\necho built\n' >"$out"
EOF
  chmod +x "$BIN/curl" "$BIN/go"
  export PATH="$BIN"
}

# list_release NAME... は RELEASE_BODY の sha256 を、NAME の全 platform の名前で release-binaries.sha256 に並べる。
list_release() {
  local sum name platform
  sum=$(sha256sum "$RELEASE_BODY")
  for name in "$@"; do
    for platform in linux-amd64 linux-arm64 darwin-amd64 darwin-arm64; do
      printf '%s  %s-%s\n' "${sum%% *}" "$name" "$platform"
    done
  done >"$PLUGIN/release-binaries.sha256"
}

@test "fetch: sha256 が合えば DEST に置き、タグは <plugin 名>-<版> で引く" {
  list_release guard-bash
  run --separate-stderr "$PLUGIN/scripts/fetch-release-bin.sh" guard-bash "$BATS_TEST_TMPDIR/out"
  [ "$status" -eq 0 ]
  [ -x "$BATS_TEST_TMPDIR/out" ]
  cmp "$BATS_TEST_TMPDIR/out" "$RELEASE_BODY"
  [[ "$(cat "$CALLS")" == "curl https://github.com/usadamasa/agents-marketplace/releases/download/harness-2026.0102.3/guard-bash-"* ]]
}

@test "fetch: Release の物が入れ替わっていて sha256 が合わなければ、DEST に残さず 1 で終わる" {
  list_release guard-bash
  printf '#!/bin/bash\necho tampered\n' >"$RELEASE_BODY"
  run --separate-stderr "$PLUGIN/scripts/fetch-release-bin.sh" guard-bash "$BATS_TEST_TMPDIR/out"
  [ "$status" -eq 1 ]
  [[ "$stderr" == *"does not match release-binaries.sha256"* ]]
  [ ! -e "$BATS_TEST_TMPDIR/out" ]
}

@test "fetch: 取れなければ DEST に残さず 1 で終わる" {
  list_release guard-bash
  CURL_FAIL=1 run --separate-stderr "$PLUGIN/scripts/fetch-release-bin.sh" guard-bash "$BATS_TEST_TMPDIR/out"
  [ "$status" -eq 1 ]
  [[ "$stderr" == *"cannot download"* ]]
  [ ! -e "$BATS_TEST_TMPDIR/out" ]
}

@test "fetch: release-binaries.sha256 に名前が無ければ、取りに行かずに 1 で終わる" {
  list_release analyze-tokens
  run --separate-stderr "$PLUGIN/scripts/fetch-release-bin.sh" guard-bash "$BATS_TEST_TMPDIR/out"
  [ "$status" -eq 1 ]
  [ ! -e "$CALLS" ]
}

@test "build-guards: Release の物が合えば、go を呼ばずに両方の guard を置く" {
  list_release guard-bash guard-home-dir
  run --separate-stderr "$PLUGIN/scripts/build-guards.sh" --if-stale
  [ "$status" -eq 0 ]
  [ "$output" = "" ]
  cmp "$CLAUDE_PLUGIN_DATA/bin/guard-bash" "$RELEASE_BODY"
  cmp "$CLAUDE_PLUGIN_DATA/bin/guard-home-dir" "$RELEASE_BODY"
  run ! grep -q '^go ' "$CALLS"
}

@test "build-guards: Release の物が合わなければ使わず、go でビルドした物を置く" {
  list_release guard-bash guard-home-dir
  printf '#!/bin/bash\necho tampered\n' >"$RELEASE_BODY"
  run --separate-stderr "$PLUGIN/scripts/build-guards.sh" --if-stale
  [ "$status" -eq 0 ]
  [ "$("$CLAUDE_PLUGIN_DATA/bin/guard-bash")" = "built" ]
  [ "$("$CLAUDE_PLUGIN_DATA/bin/guard-home-dir")" = "built" ]
}

@test "build-guards: Release の物を使えず go も無ければ、guard を置かずに会話へ知らせる" {
  list_release guard-bash guard-home-dir
  printf '#!/bin/bash\necho tampered\n' >"$RELEASE_BODY"
  rm "$BIN/go"
  run --separate-stderr "$PLUGIN/scripts/build-guards.sh" --if-stale
  [ "$status" -eq 0 ]
  [[ "$output" == *"deny される"* ]]
  [ ! -e "$CLAUDE_PLUGIN_DATA/bin/guard-bash" ]
  [ ! -e "$CLAUDE_PLUGIN_DATA/bin/guard-home-dir" ]
}

@test "fetch-release-bin.sh は Go を同梱する plugin の間で同じ内容になっている" {
  local plugin
  for plugin in github-ops visuals; do
    cmp "$REPO_ROOT/plugins/harness/scripts/fetch-release-bin.sh" "$REPO_ROOT/plugins/$plugin/scripts/fetch-release-bin.sh"
  done
}
