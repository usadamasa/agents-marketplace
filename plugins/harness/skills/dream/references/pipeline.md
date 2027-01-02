# 実行 pipeline と実施モデル

dream の実行系。どのレイヤーを触るかではなく、どの順に何を走らせるかを扱う。

## dream コマンドの起動

実行系は harness plugin が同梱する Go のバイナリ `dream`。バイナリは PATH に載らないので絶対パスで呼ぶ。
置き場は `~/.claude/plugins/data/harness-usadamasa/bin/dream` で、plugin の SessionStart hook が用意する。

```sh
~/.claude/plugins/data/harness-usadamasa/bin/dream harvest --incremental
~/.claude/plugins/data/harness-usadamasa/bin/dream mine --project -Users-x-src-repo
~/.claude/plugins/data/harness-usadamasa/bin/dream stage --project -Users-x-src-repo
```

バイナリが無ければ、次を実行して用意する。Go が無い、ビルドに失敗したときは、その出力をユーザーへ伝える。
hook での失敗の原因は `~/.claude/plugins/data/harness-usadamasa/build-dream.log` にある。

```sh
CLAUDE_PLUGIN_DATA="${CLAUDE_PLUGIN_DATA}" "${CLAUDE_PLUGIN_ROOT}/scripts/build-dream.sh"
```

`CLAUDE_CONFIG_DIR` を設定している環境では、`~/.claude` をその値に読み替える。パスは literal で書き、
変数展開で command name を組まない (変数から来る command name は `excludedCommands` に当たっても sandbox に残り、
`forget` が消せなくなる)。各 subcommand の flag は `--help` を参照。
以下の表と references では `dream <phase>` と略記する。

state は `${XDG_STATE_HOME:-~/.local/state}/claude-harness/dream/` に置く (`harvest/`、`candidates/`)。
90 日より古いファイルは `harvest` が消す。

`dream forget` は sandbox の保護下にある auto memory を消すので、settings の `sandbox.excludedCommands` に
登録して sandbox の外で動かす。登録する行と確かめ方は [forget-sandbox](forget-sandbox.md)。
他の phase は sandbox の中で動く (`stage` は cwd の `./tmp/dream/` に書く)。

出力 schema・PII 規則・repo 判定などの実装詳細は [cli.md](cli.md) にある。

## 5-phase pipeline

| Phase | 実行方法 | 手動実行コマンド |
|-------|---------|--------------|
| 1 Harvest | Stop hook で自動 (plugin の `hooks/dream-harvest.sh`) | `dream harvest` |
| 2 Mine | Go CLI (grep-based coverage) | `dream mine` |
| 3 Consolidate | 手動 (SKILL.md の「進め方」) | memory 削除のみ `dream forget` |
| 4 Stage | Go CLI (Markdown 承認レポート、`./tmp/dream/<date>-<slug>.md`) | `dream stage` |
| 5 Adopt | Go CLI (branch 作成 + LLM 向け指示文) | `dream adopt` |

Harvest → Mine → Stage は 1 回で順に実行する。Adopt は candidate 単位で個別に実行する。

`dream adopt` は `kind: unhomed` の candidate を拒否する。行き先を決めてから呼ぶ
([layer-auto-memory](layer-auto-memory.md))。

Adopt の Edit の後、commit の前に `dream check --project <canonical>` を通す。
落ちたら直してから commit する (点検の項目は [cli.md](cli.md) の「`dream check`」)。

## 本環境での実施モデル

Anthropic Dreams API は入力 store を非破壊で扱い、出力を別 store に書いて、opt-in のレビューを経て採用する。
Claude Code には Managed Agents API が無いため、論理単位ごとの commit とユーザーレビューで代替する。

- 入力非破壊 ≒ 後で revert できる状態を保つ
  - グローバル設定や skill が git 管理下にあるなら (例: `~/.claude/` を dotfiles リポジトリへ
    symlink している場合)、その実体パスのリポジトリで commit 単位に分ける
  - git 管理外なら、編集前に該当ファイルをコピーしてバックアップを取る (`cp foo.md foo.md.bak`)
- opt-in 採用 ≒ push (および symlink 経由の反映) は明示指示まで保留し、ユーザーが diff を見て判断する
- 出力鵜呑み禁止 ≒ dream で生成した記述に hallucination が混入し得るので、削除も追記も
  diff レビューを通してから採用する

## 実体パスの解決

1. 編集対象が `~/.claude/CLAUDE.md` や `~/.claude/skills/<name>/SKILL.md` の場合、`readlink` で
   symlink 先を辿り、実体ファイルを編集する。
2. 実体が git 管理下のリポジトリにあれば、そのリポジトリで作業ブランチを切って編集し commit する。
   worktree 環境なら `git rev-parse --git-dir` と `--git-common-dir` を比較して、編集先パスが
   想定どおりか確認する。
3. 実体が git 管理外なら、編集前にバックアップを取り、変更後に diff をユーザーへ提示する。
