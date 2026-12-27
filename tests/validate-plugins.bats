#!/usr/bin/env bats
# scripts/validate-plugins.sh の、skill の ${user_config.<key>} と plugin.json の userConfig の突き合わせのテスト。
# script は自分の位置からリポジトリの root を決めるので、組み立てた marketplace へコピーして実行する。
# claude は成功を返す代役にする (validate 自体の結果は CI の validate ジョブが本物で見る)。

# shellcheck disable=SC2016 # ${user_config.*} は展開させず、字面のまま書く

setup() {
  REPO_ROOT=$(cd "$(dirname "$BATS_TEST_FILENAME")/.." && pwd)
  MARKET="$BATS_TEST_TMPDIR/market"
  PLUGIN="$MARKET/plugins/demo"
  mkdir -p "$MARKET/.claude-plugin" "$MARKET/scripts" "$BATS_TEST_TMPDIR/bin" \
    "$PLUGIN/.claude-plugin" "$PLUGIN/skills/greet"
  cp "$REPO_ROOT/scripts/validate-plugins.sh" "$MARKET/scripts/"
  printf '{"plugins": [{"name": "demo", "source": "./plugins/demo"}]}\n' >"$MARKET/.claude-plugin/marketplace.json"
  printf '#!/bin/sh\nexit 0\n' >"$BATS_TEST_TMPDIR/bin/claude"
  chmod +x "$BATS_TEST_TMPDIR/bin/claude"
  PATH="$BATS_TEST_TMPDIR/bin:$PATH"
}

# 引数のキーを userConfig に宣言した plugin.json を置く
declare_keys() {
  jq -n '{name: "demo", userConfig: ($ARGS.positional | map({(.): {type: "string"}}) | add // {})}' \
    --args "$@" >"$PLUGIN/.claude-plugin/plugin.json"
}

write_skill() {
  printf '%s\n' "$@" >"$PLUGIN/skills/greet/SKILL.md"
}

validate() {
  run "$MARKET/scripts/validate-plugins.sh"
}

@test "参照と宣言が揃っていれば通る" {
  declare_keys owner topic
  write_skill 'owner は `${user_config.owner}`' 'gh repo list --topic ${user_config.topic}'
  validate

  [ "$status" -eq 0 ]
}

@test "宣言の無いキーの参照は、plugin・ファイル・キーを名指しして落とす" {
  declare_keys owner
  write_skill '${user_config.owner} と' '`${user_config.topic}` と ${user_config.labels}'
  validate

  [ "$status" -eq 1 ]
  [[ "$output" == *"./plugins/demo: skills/greet/SKILL.md:2: "*"topic"* ]]
  [[ "$output" == *"./plugins/demo: skills/greet/SKILL.md:2: "*"labels"* ]]
  [[ "$output" != *"owner"* ]]
}

@test "userConfig ごと消えていても、残った参照を落とす" {
  printf '{"name": "demo"}\n' >"$PLUGIN/.claude-plugin/plugin.json"
  write_skill '${user_config.owner}'
  validate

  [ "$status" -eq 1 ]
  [[ "$output" == *"SKILL.md:1: "*"owner"* ]]
}

@test "ハイフンを含む書き間違いのキーも落とす" {
  declare_keys shared_owner
  write_skill '${user_config.shared_owner} ${user_config.shared-owner}'
  validate

  [ "$status" -eq 1 ]
  [[ "$output" == *"shared-owner"* ]]
}

@test "説明のためのコード例は落とさない" {
  declare_keys
  write_skill '本文は `${user_config.KEY}` で読む。' '```text' '${user_config.KEY}' '${user_config.*}' '```'
  mkdir "$PLUGIN/skills/greet/references"
  printf '例: `${user_config.api_token}`\n' >"$PLUGIN/skills/greet/references/example.md"
  validate

  [ "$status" -eq 0 ]
}

@test "どこからも読まれない宣言は、plugin とキーを名指しして落とす" {
  declare_keys owner owner_name
  write_skill '${user_config.owner_name}'
  # README の参照は置換されないので、読んだことにならない
  printf '`${user_config.owner}`\n' >"$PLUGIN/README.md"
  validate

  [ "$status" -eq 1 ]
  [[ "$output" == *"./plugins/demo: "*"owner"* ]]
  [[ "$output" != *"owner_name"* ]]
}

@test "hook が環境変数で読む宣言は、skill の参照が無くても通る" {
  declare_keys api_token
  write_skill '設定は hook が読む。'
  mkdir "$PLUGIN/hooks"
  printf 'printf "%%s" "$CLAUDE_PLUGIN_OPTION_API_TOKEN"\n' >"$PLUGIN/hooks/run.sh"
  validate

  [ "$status" -eq 0 ]
}

@test "plugin.json が JSON として壊れていれば、宣言の食い違いとは別のエラーで落とす" {
  printf '{"name": \n' >"$PLUGIN/.claude-plugin/plugin.json"
  write_skill '${user_config.owner}'
  validate

  [ "$status" -eq 1 ]
  [[ "$output" == *"cannot read userConfig"* ]]
  [[ "$output" != *"not declared"* ]]
}
