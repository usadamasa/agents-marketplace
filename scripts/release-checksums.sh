#!/usr/bin/env bash
# release-checksums.sh [--check | --packages] <plugin>...
# plugin が Release に載せる Go のバイナリの sha256 を plugins/<plugin>/release-binaries.sha256 へ書く。
#
# 利用者の手元の build-*.sh は、Release から取ったバイナリをこのファイルの sha256 と照合してから使う
# (plugins/<plugin>/scripts/fetch-release-bin.sh)。plugin の Go のソース、埋め込むファイル、go.mod、go.sum を変えたら、
# 同じ PR でこのスクリプトを実行してファイルを更新する。
# CI (validate.yml の go-test) が usadamasa/gh-manage の release-go-binaries action で同じ物を作り、ファイルと突き合わせる。
#
#   --check     何も書かずに、ファイルが今のソースと合うかだけを見る
#   --packages  ビルドせずに、action へ渡す packages (<名前>=./cmd/<名前> を 1 行ずつ) を出す。plugin は 1 つだけ渡す
#
# 載せるのは plugins/<plugin>/cmd/ の直下の全てのコマンドで、名前は <コマンド>-<GOOS>-<GOARCH>。
# ビルドの引数と Go の版の決め方は release-go-binaries action の build.sh と同じにする。
# 同じ commit からは、どこで作っても同じ byte 列になる。
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
readonly ROOT
# release.yaml と validate.yml が action へ渡す platforms と揃える
readonly PLATFORMS="linux-amd64 linux-arm64 darwin-arm64"

die() {
  printf 'release-checksums: %s\n' "$1" >&2
  exit 1
}

mode="write"
case "${1:-}" in
  --check)
    mode=check
    shift
    ;;
  --packages)
    mode=packages
    shift
    ;;
esac
if [ "$#" -eq 0 ] || [[ "$1" == -* ]]; then
  printf 'usage: %s [--check | --packages] <plugin>...\n' "$0" >&2
  exit 2
fi

# commands_of PLUGIN は plugins/PLUGIN/cmd の直下のコマンド名を名前順に出す。
commands_of() {
  local dir
  [ -f "$ROOT/plugins/$1/go.mod" ] || die "plugins/$1 に go.mod がありません"
  for dir in "$ROOT/plugins/$1"/cmd/*/; do
    [ -d "$dir" ] || die "plugins/$1/cmd にコマンドがありません"
    basename "$dir"
  done | LC_ALL=C sort
}

if [ "$mode" = packages ]; then
  [ "$#" -eq 1 ] || die "--packages には plugin を 1 つだけ渡してください"
  commands=$(commands_of "$1")
  while IFS= read -r command; do
    printf '%s=./cmd/%s\n' "$command" "$command"
  done <<<"$commands"
  exit 0
fi

sha256() {
  if command -v sha256sum >/dev/null; then
    sha256sum "$@"
  else
    shasum -a 256 "$@"
  fi
}

work_dir=$(mktemp -d) || die "一時ディレクトリを作成できません"
trap 'rm -rf "$work_dir"' EXIT

rc=0
for plugin in "$@"; do
  plugin_dir="$ROOT/plugins/$plugin"
  commands=$(commands_of "$plugin")
  toolchain=$(go -C "$plugin_dir" mod edit -json | jq -er '.Toolchain // ("go" + .Go)') || die "plugins/$plugin/go.mod から Go の版を読めません"
  [[ "$toolchain" =~ ^go[0-9]+\.[0-9]+\.[0-9]+$ ]] || die "plugins/$plugin/go.mod の Go の版は patch まで書いてください: $toolchain"

  out="$work_dir/$plugin"
  mkdir -p "$out"
  names=()
  while IFS= read -r command; do
    for platform in $PLATFORMS; do
      name="$command-$platform"
      CGO_ENABLED=0 GOOS=${platform%%-*} GOARCH=${platform#*-} GOTOOLCHAIN=$toolchain \
        go build -C "$plugin_dir" -trimpath -buildvcs=false -ldflags='-s -w -buildid= ' -o "$out/$name" "./cmd/$command"
      names+=("$name")
    done
  done <<<"$commands"
  (cd "$out" && sha256 "${names[@]}") >"$out.sums"

  sums="$plugin_dir/release-binaries.sha256"
  if [ "$mode" = check ]; then
    if ! diff -u "$sums" "$out.sums"; then
      printf 'release-checksums: plugins/%s/release-binaries.sha256 が今のソースと合いません。scripts/release-checksums.sh %s を実行して更新してください\n' \
        "$plugin" "$plugin" >&2
      rc=1
    fi
  else
    cp "$out.sums" "$sums"
    printf 'wrote %s\n' "$sums"
  fi
done
exit "$rc"
