#!/usr/bin/env bats
# scripts/plugin-build.sh のテスト。
# CI の bats-test の devShell に go が無いので、go は -o の先へ空のファイルを置くだけの stub にする。
bats_require_minimum_version 1.5.0

PLUGIN_ROOT="$(cd "$(dirname "$BATS_TEST_FILENAME")/.." && pwd)"
ENTRY="$PLUGIN_ROOT/scripts/plugin-build.sh"
ARTIFACTS=(
  analyze-tokens
  guard-bash
  guard-home-dir
)
# ビルドスクリプトが go のほかに使うコマンド
TOOLS=(
  cat
  chmod
  dirname
  find
  git
  mkdir
  mktemp
  mv
  rm
  sort
  xargs
)

setup_file() {
  export TOOLS_DIR="$BATS_FILE_TMPDIR/tools" STUB_DIR="$BATS_FILE_TMPDIR/stub"
  mkdir -p "$TOOLS_DIR" "$STUB_DIR"
  local tool
  for tool in "${TOOLS[@]}"; do
    ln -s "$(command -v "$tool")" "$TOOLS_DIR/$tool"
  done
  # GO_STUB_FAIL と同じ名前の cmd のビルドだけを失敗させる
  cat >"$STUB_DIR/go" <<'EOF'
#!/bin/sh
out=
while [ $# -gt 0 ]; do
  if [ "$1" = -o ]; then out=$2; fi
  last=$1
  shift
done
if [ "$last" = "./cmd/$GO_STUB_FAIL" ]; then
  echo "stub build error: $last" >&2
  exit 1
fi
: >"$out"
EOF
  chmod +x "$STUB_DIR/go"
}

setup() {
  DATA="$BATS_TEST_TMPDIR/data"
  # 呼ぶ側の cwd は plugin の root とは限らない
  cd "$BATS_TEST_TMPDIR" || return
}

# run_entry PATH FAIL は、cmd の FAIL だけが失敗する go で入口を直接実行する (実行ビットも確かめるため)。
run_entry() {
  run --separate-stderr env PATH="$1" GO_STUB_FAIL="$2" CLAUDE_PLUGIN_DATA="$DATA" "$ENTRY"
}

@test "plugin-build: 成果物を全部ビルドして 0 で終わる" {
  run_entry "$STUB_DIR:$TOOLS_DIR" ""

  [ "$status" -eq 0 ]
  local name
  for name in "${ARTIFACTS[@]}"; do
    [ -x "$DATA/bin/$name" ]
  done
}

@test "plugin-build: どの成果物のビルドが失敗しても、非 0 で終わり理由を stderr に出す" {
  local name
  for name in "${ARTIFACTS[@]}"; do
    run_entry "$STUB_DIR:$TOOLS_DIR" "$name"

    [ "$status" -ne 0 ]
    [[ "$stderr" == *"stub build error: ./cmd/$name"* ]]
  done
}

@test "plugin-build: 先に呼ぶスクリプトが失敗しても、残りのスクリプトを実行する" {
  run_entry "$STUB_DIR:$TOOLS_DIR" analyze-tokens

  [ -x "$DATA/bin/guard-bash" ]
}

@test "plugin-build: go が無ければ、非 0 で終わり理由を stderr に出す" {
  run_entry "$TOOLS_DIR" ""

  [ "$status" -ne 0 ]
  [[ "$stderr" == *"go not found in PATH"* ]]
}
