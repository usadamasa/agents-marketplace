# bats-core 詳細リファレンス

## 目次

- [モックの作成](#モックの作成)
- [フィクスチャ](#フィクスチャ)
- [テスタブルなコード設計](#テスタブルなコード設計)
- [bash 互換性](#bash-互換性)
- [トラブルシューティング](#トラブルシューティング)

## モックの作成

### 外部コマンドのモック

peco のような対話的コマンドは、同名の関数を定義してモック化する。

```bash
#!/usr/bin/env bash
# helpers/peco-mock.sh

PECO_MOCK_SELECTION=""

peco() {
  if [ -n "$PECO_MOCK_SELECTION" ]; then
    echo "$PECO_MOCK_SELECTION"
  else
    return 0  # キャンセル
  fi
}

export -f peco
```

テストでは、モックが返す値を変数に入れてから対象を実行する。

```bash
@test "peco で選択した値が使われる" {
  PECO_MOCK_SELECTION="feature-branch"
  run my_function
  [[ "$output" == *"feature-branch"* ]]
}

@test "peco キャンセル時にエラーにならない" {
  PECO_MOCK_SELECTION=""
  run my_function
  [ "$status" -eq 0 ]
}
```

### zsh 専用コマンドのモック

bats は bash で動くため、zsh 専用コマンドはモック化する。

```bash
#!/usr/bin/env bash
# helpers/zle-mock.sh

# zle 関連変数
BUFFER=""
LBUFFER=""

# zle コマンドのモック
zle() {
  local cmd="$1"
  case "$cmd" in
    accept-line|reset-prompt|clear-screen|-N) ;;
    *) ;;
  esac
}

# bindkey コマンドのモック
bindkey() {
  :  # 何もしない
}

export -f zle
export -f bindkey
export BUFFER LBUFFER
```

### 呼び出し回数を数えるモックで本物を exec しない

「対象コマンドが何回起動したか」を数えるモックの中で、本物のコマンドを `exec` してはいけない。

aqua で管理されたコマンド (`~/.local/share/aquaproj-aqua/bin/` 配下の shim) は実体を PATH 経由で再解決する。
モックを PATH 先頭に置いた状態で shim を exec すると、shim が再び PATH 先頭のモックを呼び出して無限再帰する。
bats はハングしてプロセスが溜まり、SIGKILL (exit 137) に至る。

```bash
# NG: shim が PATH を再解決してモックへ戻る
jq() { COUNT=$((COUNT + 1)); exec /usr/bin/env jq "$@"; }

# OK: 期待する出力を直接返す
jq() { COUNT=$((COUNT + 1)); printf '%s\t%s\n' "Bash" "$MOCK_CMD"; }
```

モックは本物の出力の代わりに、テストが期待する固定値を `printf` で返す。
本物の出力が要るテストでは、回数を数えるモックを PATH に置かない。

### PATH に置くモックはテストごとに書き出さない

macOS では、新しく作った実行ファイルの初回の exec に 150〜600ms かかる。
同じファイルの 2 回目と、既にあるファイルへの hardlink・symlink は数 ms で済む。
`setup` でモックや wrapper を毎回書き出すと、テスト 1 件が 1 秒を超える。
`cp` で複製したファイルも新しいファイルなので、同じだけかかる。

実体は `setup_file` で 1 度だけ作り、各テストからは `ln -f` で置く。
置き場を `$BATS_RUN_TMPDIR` にすると、複数のファイルで同じモックを使っても bats の実行ごとに 1 回で済む。
挙動をテストごとに変えるなら、モックの中身ではなく、モックが読むファイルや環境変数を変える。

```bash
setup_file() {
  SHARED="$BATS_RUN_TMPDIR/mocks"
  export SHARED
  [ -d "$SHARED" ] && return 0
  mkdir -p "$SHARED"
  cat >"$SHARED/go-fail" <<'EOF'
#!/bin/bash
cat "$WORKDIR/go-fail-msg" >&2
exit 1
EOF
  chmod +x "$SHARED/go-fail"
}

mock_go_fail() {
  printf '%s\n' "$1" >"$WORKDIR/go-fail-msg"
  ln -f "$SHARED/go-fail" "$MOCK_PATH/go"
}
```

hardlink は実体を共有するので、次の 2 つが壊れる。

- `>"$MOCK_PATH/go"` での上書きは共有の実体を書き換え、後に続くテストが誤動作する。
  差し替えは `ln -f` で張り直す。`ln -f` と `mv` は名前を置き直すだけで、実体は書き換えない。
- 対象スクリプトが置いたファイルを `mv -f` で置き換える場合、移動元と移動先が同じ実体の hardlink だと
  mv が失敗する。モックがビルド結果のようなファイルを出力するなら、hardlink ではなく symlink で置く。

この時間は Claude Code の sandbox の中で測った値で、sandbox の外での効き方は確かめていない。

### モックの読み込み順序

モックは必ずテスト対象より先に読み込む。

```bash
setup() {
  PROJECT_ROOT="$(cd "$(dirname "$BATS_TEST_FILENAME")/.." && pwd)"

  # ✅ 正しい順序: モックが先
  load 'helpers/zle-mock.sh'
  load 'helpers/peco-mock.sh'
  load 'fixtures/git-setup.sh'

  # テスト対象は最後
  source "$PROJECT_ROOT/funcs/peco-gcop.sh"
}
```

## フィクスチャ

### テスト用 Git リポジトリ

作業中のリポジトリのブランチを汚さないよう、一時ディレクトリにテスト用リポジトリを作る。

```bash
#!/usr/bin/env bash
# fixtures/git-setup.sh

create_test_repo() {
  TEST_REMOTE=$(mktemp -d)
  TEST_REPO=$(mktemp -d)

  # bare リポジトリ (remote 用)
  git init --bare "$TEST_REMOTE" >/dev/null 2>&1

  # 作業リポジトリ
  git clone "$TEST_REMOTE" "$TEST_REPO" >/dev/null 2>&1
  cd "$TEST_REPO" || return 1

  # Git 設定
  git config user.email "test@example.com"
  git config user.name "Test User"

  # 初期コミット
  echo "initial" > README.md
  git add README.md
  git commit -m "Initial commit" >/dev/null 2>&1
  git push origin main >/dev/null 2>&1 || git push origin master >/dev/null 2>&1

  export TEST_REPO TEST_REMOTE
}

cleanup_test_repo() {
  [ -n "$WORKTREE_PATH" ] && rm -rf "$WORKTREE_PATH"
  [ -n "$TEST_REPO" ] && rm -rf "$TEST_REPO"
  [ -n "$TEST_REMOTE" ] && rm -rf "$TEST_REMOTE"
  unset TEST_REPO TEST_REMOTE WORKTREE_PATH
}
```

### ローカルブランチの作成

```bash
create_local_branch() {
  local branch_name="$1"
  git checkout -b "$branch_name" >/dev/null 2>&1
  echo "$branch_name" > "$branch_name.txt"
  git add "$branch_name.txt"
  git commit -m "Add $branch_name" >/dev/null 2>&1
  git checkout main >/dev/null 2>&1 || git checkout master >/dev/null 2>&1
}
```

### リモートのみのブランチ作成

ローカルには存在せずリモートにだけあるブランチは、別のクローンで作ってプッシュする。

```bash
create_remote_only_branch() {
  local branch_name="$1"
  local original_dir=$(pwd)
  local tmp_clone=$(mktemp -d)

  # 別クローンで作成してプッシュ
  git clone "$TEST_REMOTE" "$tmp_clone" >/dev/null 2>&1
  cd "$tmp_clone" || return 1
  git config user.email "test@example.com"
  git config user.name "Test User"
  git checkout -b "$branch_name" >/dev/null 2>&1
  echo "$branch_name" > "$branch_name.txt"
  git add "$branch_name.txt"
  git commit -m "Add $branch_name" >/dev/null 2>&1
  git push origin "$branch_name" >/dev/null 2>&1

  cd "$original_dir" || return 1
  rm -rf "$tmp_clone"

  # 元のリポジトリで fetch
  git fetch origin >/dev/null 2>&1
}
```

### worktree の作成

```bash
create_worktree() {
  local branch_name="$1"

  # まずブランチを作成
  create_local_branch "$branch_name"

  # 一意な worktree パスを生成
  local worktree_dir=$(mktemp -d)
  rm -rf "$worktree_dir"  # git worktree add が作成するため削除

  # worktree を追加
  git worktree add "$worktree_dir" "$branch_name" >/dev/null 2>&1

  export WORKTREE_PATH="$worktree_dir"
}
```

## テスタブルなコード設計

### zle 依存の分離

zsh の zle ウィジェットはテストしにくいため、コアロジックを分離する。

```bash
# ❌ テストしにくい: 全てが1つの関数
peco-gcop() {
  local branches=$(git branch -a ...)
  local selected=$(echo "$branches" | peco)
  BUFFER="git checkout $selected"
  zle accept-line
}

# ✅ テストしやすい: コアロジックを分離
_peco_gcop_list_branches() {
  # コアロジック: stdout に出力
  git branch -a ...
}

_peco_gcop_checkout() {
  # コアロジック: 実行するコマンドを BUFFER に組む
  local branch="$1"
  BUFFER="git checkout $branch"
}

peco-gcop() {
  # UI層: zle 依存
  local selected=$(_peco_gcop_list_branches | peco)
  if [ -n "$selected" ]; then
    _peco_gcop_checkout "$selected"
    zle accept-line
  fi
}
```

**命名規則**:
- プライベート関数は `_` プレフィックス
- コア関数は stdout に結果を出力
- UI 関数は zle/BUFFER を操作

### run を使わない直接実行

`run` はサブシェルで実行するため、グローバル変数の変更は親に反映されない。

```bash
# ❌ BUFFER の変更が確認できない
@test "BUFFER が設定される" {
  run _peco_gcop_checkout "branch"
  [ "$BUFFER" = "git checkout branch" ]  # 失敗
}

# ✅ 直接実行して変数を確認
@test "BUFFER が設定される" {
  BUFFER=""
  _peco_gcop_checkout "branch"
  local status=$?
  [ "$status" -eq 0 ]
  [ "$BUFFER" = "git checkout branch" ]  # 成功
}
```

## bash 互換性

bats は bash で動くため、zsh 専用機能は使えない。

| zsh 専用 | bash 互換の代替 |
|---------|----------------|
| `trap ... RETURN` | `trap ... EXIT` |
| `setopt local_options` | (使用しない) |
| `setopt pipefail` | `set -o pipefail` |
| `bindkey` | モックで対応 |
| `zle` | モックで対応 |

### trap の互換性

```bash
# ❌ zsh 専用
trap "rm -f '$tmp_file'" RETURN

# ✅ bash 互換
trap "rm -f '$tmp_file'" EXIT
```

## トラブルシューティング

### テストがロードできない

**症状**: `load` が失敗する

**解決**:
- ファイルパスを確認
- `.sh` のファイルは拡張子まで書く: `load 'helpers/mock.sh'`。`load` が補う拡張子は `.bash` なので、
  `load 'helpers/mock'` は `helpers/mock.bash` と `helpers/mock` を探し、`helpers/mock.sh` を見つけない

### command not found: bindkey

**症状**: テスト対象の読み込みで失敗

**解決**:
1. `helpers/zle-mock.sh` を作成
2. テスト対象より先に読み込む

```bash
setup() {
  PROJECT_ROOT="$(cd "$(dirname "$BATS_TEST_FILENAME")/.." && pwd)"
  load 'helpers/zle-mock.sh'  # 先に読み込む
  source "$PROJECT_ROOT/script.sh"
}
```

### グローバル変数が変更されない

**症状**: `run` 後に変数が期待値と異なる

**原因**: `run` はサブシェルで実行される

**解決**: 変数変更を確認する場合は直接実行

```bash
BUFFER=""
my_function
[[ "$BUFFER" == "expected" ]]
```

### trap: undefined signal: RETURN

**症状**: テスト実行時にエラー

**原因**: `RETURN` は zsh 専用

**解決**: `EXIT` に変更

```bash
trap "cleanup" EXIT
```

## 参考リンク

- [bats-core 公式ドキュメント](https://bats-core.readthedocs.io/)
- [bats-core GitHub](https://github.com/bats-core/bats-core)
- [TAP (Test Anything Protocol)](https://testanything.org/)
