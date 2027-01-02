#!/usr/bin/env bats
# scripts/plugin-build.sh と、入口が呼ぶビルドスクリプトの、同時ビルドのテスト。
# CI の bats-test の devShell に go が無いので、go は -C の値を書いたファイルを -o の先へ置くだけの stub にする。
# 成果物の中身は、どの plugin root からビルドしたかを表す。
bats_require_minimum_version 1.5.0

PLUGIN_ROOT="$(cd "$(dirname "$BATS_TEST_FILENAME")/.." && pwd)"
ENTRY="$PLUGIN_ROOT/scripts/plugin-build.sh"
ARTIFACTS=(
  analyze-tokens
  dream
  guard-bash
  guard-home-dir
)
# ビルドスクリプトが go のほかに使うコマンド
TOOLS=(
  cat
  chmod
  cmp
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
# 古いバージョンのビルドが割り込む時点。バイナリを置いた直後と、stamp を置く直前
RACE_POINTS=(
  after-binary
  before-stamp
)

setup_file() {
  export TOOLS_DIR="$BATS_FILE_TMPDIR/tools" STUB_DIR="$BATS_FILE_TMPDIR/stub"
  export RACE_DIR="$BATS_FILE_TMPDIR/race" OLD_ROOT="$BATS_FILE_TMPDIR/old"
  mkdir -p "$TOOLS_DIR" "$STUB_DIR" "$RACE_DIR" "$OLD_ROOT"
  local tool
  for tool in "${TOOLS[@]}"; do
    ln -s "$(command -v "$tool")" "$TOOLS_DIR/$tool"
  done
  # GO_STUB_FAIL と同じ名前の cmd のビルドだけを失敗させる
  cat >"$STUB_DIR/go" <<'EOF'
#!/bin/sh
out=
root=
while [ $# -gt 0 ]; do
  if [ "$1" = -o ]; then out=$2; fi
  if [ "$1" = -C ]; then root=$2; fi
  last=$1
  shift
done
if [ "$last" = "./cmd/$GO_STUB_FAIL" ]; then
  echo "stub build error: $last" >&2
  exit 1
fi
echo "$root" >"$out"
EOF
  chmod +x "$STUB_DIR/go"

  # 古いバージョンの plugin。入力が違うので stamp も違う
  cp -R "$PLUGIN_ROOT/cmd" "$PLUGIN_ROOT/internal" "$PLUGIN_ROOT/scripts" "$PLUGIN_ROOT/go.mod" "$PLUGIN_ROOT/go.sum" "$OLD_ROOT"
  echo "// old" >>"$OLD_ROOT/go.mod"
  # RACE_BIN を置く mv の途中で、古いバージョンのビルドを始めから終わりまで動かす。割り込むのは最初の RACE_LEFT 回だけ
  cat >"$RACE_DIR/mv" <<'EOF'
#!/bin/sh
for dst; do :; done
run_old_build() {
  left=$(cat "$RACE_LEFT")
  [ "$left" -gt 0 ] || return 0
  echo "$((left - 1))" >"$RACE_LEFT"
  PATH="$STUB_DIR:$TOOLS_DIR" "$OLD_ROOT/scripts/plugin-build.sh" >/dev/null
}
if [ "$RACE_POINT" = before-stamp ] && [ "$dst" = "$RACE_BIN.stamp" ]; then run_old_build || exit; fi
"$TOOLS_DIR/mv" "$@" || exit
if [ "$RACE_POINT" = after-binary ] && [ "$dst" = "$RACE_BIN" ]; then run_old_build || exit; fi
EOF
  chmod +x "$RACE_DIR/mv"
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

# script_of NAME は NAME をビルドするスクリプトの名前を出す。
script_of() {
  case "$1" in
    guard-*) echo build-guards.sh ;;
    *) echo "build-$1.sh" ;;
  esac
}

# run_raced NAME POINT TIMES CMD... は、NAME を置く途中の POINT で古いバージョンのビルドが TIMES 回割り込む中で CMD を実行する。
run_raced() {
  local -r name=$1 point=$2 times=$3
  shift 3
  DATA="$BATS_TEST_TMPDIR/$name-$point"
  echo "$times" >"$BATS_TEST_TMPDIR/left"
  run --separate-stderr env PATH="$RACE_DIR:$STUB_DIR:$TOOLS_DIR" CLAUDE_PLUGIN_DATA="$DATA" \
    RACE_BIN="$DATA/bin/$name" RACE_LEFT="$BATS_TEST_TMPDIR/left" RACE_POINT="$point" "$@"
}

# assert_rebuilt_if_stale NAME は、割り込みの無い次の --if-stale が NAME を今の成果物に建て直すことを確かめる。
assert_rebuilt_if_stale() {
  env PATH="$STUB_DIR:$TOOLS_DIR" CLAUDE_PLUGIN_DATA="$DATA" "$PLUGIN_ROOT/scripts/$(script_of "$1")" --if-stale
  [ "$(cat "$DATA/bin/$1")" = "$PLUGIN_ROOT" ]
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

@test "plugin-build: 同時に動く古いバージョンのビルドに上書きされても、今の成果物を置いて 0 で終わる" {
  local name point
  for name in "${ARTIFACTS[@]}"; do
    for point in "${RACE_POINTS[@]}"; do
      echo "# $name $point"
      run_raced "$name" "$point" 1 "$ENTRY"

      [ "$status" -eq 0 ]
      [ "$(cat "$BATS_TEST_TMPDIR/left")" -eq 0 ]
      [ "$(cat "$DATA/bin/$name")" = "$PLUGIN_ROOT" ]
      [ -x "$DATA/bin/$name" ]
    done
  done
}

@test "plugin-build: 上書きされ続けたら、非 0 で終わり理由を stderr に出す。次の --if-stale が建て直す" {
  local name point
  for name in "${ARTIFACTS[@]}"; do
    for point in "${RACE_POINTS[@]}"; do
      echo "# $name $point"
      run_raced "$name" "$point" 100 "$ENTRY"

      [ "$status" -ne 0 ]
      [[ "$stderr" == *"$name was overwritten by another build"* ]]
      assert_rebuilt_if_stale "$name"
    done
  done
}

# バイナリの無い guard は対象のツール呼び出しを deny するので、1 つを置けなくても残りはビルドする
@test "build-guards: 先の guard が上書きされ続けても、残りの guard をビルドする" {
  local args
  for args in "" --if-stale; do
    echo "# args: $args"
    run_raced guard-bash after-binary 100 "$PLUGIN_ROOT/scripts/build-guards.sh" ${args:+"$args"}

    [ "$(cat "$DATA/bin/guard-home-dir")" = "$PLUGIN_ROOT" ]
    rm -r "$DATA"
  done
}

@test "--if-stale: 上書きされ続けたら、0 で終わり stdout の 1 行で log を案内する。次の --if-stale が建て直す" {
  local name point script
  for name in "${ARTIFACTS[@]}"; do
    script=$(script_of "$name")
    for point in "${RACE_POINTS[@]}"; do
      echo "# $name $point"
      run_raced "$name" "$point" 100 "$PLUGIN_ROOT/scripts/$script" --if-stale

      [ "$status" -eq 0 ]
      [ "${#lines[@]}" -eq 1 ]
      [[ "$output" == *"$name"*"$DATA/${script%.sh}.log"* ]]
      [[ "$(cat "$DATA/${script%.sh}.log")" == *"$name was overwritten by another build"* ]]
      assert_rebuilt_if_stale "$name"
    done
  done
}
