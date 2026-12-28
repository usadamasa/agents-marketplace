---
name: auditing-component-usage
description: >-
  使っていない skill や plugin を外す候補を選ぶとき、`/skill-doctor` (`/plugin stats`) が「未使用」と出したものを
  確かめるときに使う。
---

# auditing-component-usage

`/skill-doctor` の skill の行は、Skill ツールと slash command の回数だけを数える。
MCP の tool や agent として使っている plugin も 0 回と出るので、外す候補は `analyze-tokens --components` の結果で決める。
この CLI は transcript (`~/.claude/projects/**/*.jsonl`) から skill・slash command・agent・MCP server の呼び出しを数える。
transcript は自分で開かない。大きく、本文を会話へ写すことになる。

## 手順

### 1. CLI を実行する

```bash
~/.claude/plugins/data/harness-usadamasa/bin/analyze-tokens --components --all
```

期間を絞るなら `--all` の代わりに `--days N` を渡す。期間より前の呼び出しは数えない。
バイナリが無いときの扱いは harness:auditing-token-usage skill の「CLI を実行する」と同じ。

### 2. 出力を読む

- `plugins`: plugin ごとの回数。`skill` / `slash` / `agent` / `mcp` の内訳、合計の `uses`、最後に使った日の `last_used`
- `components`: 種類 (`kind`) と名前ごとの回数。`plugin` が空の行は、plugin 由来でない skill・組み込みの agent と command・
  plugin が配っていない MCP server
- `bare_name_uses` / `bare_name_last_used`: 同じ種類で、plugin の接頭辞を除いた名前での回数。
  plugin へ移す前の呼び出しはこちらに残るので、`uses` と足して読む。同名の project の skill の呼び出しもここに入る
- `period.from` / `period.to`: 数えた呼び出しの最初と最後の日 (UTC)

一覧に無い plugin と component は、期間内に 1 回も呼ばれていない。

### 3. 外す候補を決める

次のどれにも当たらない plugin と skill だけを候補にする。

| 確かめること | 確かめ方 |
| ---- | ---- |
| 期間内に呼ばれている | `plugins` か `components` に行がある |
| hook か LSP を配っている | install 先に `hooks/hooks.json`、`.lsp.json`、`plugin.json` の `hooks` / `lspServers` がある。transcript に呼び出しが残らないので、回数では判定できない |
| ほかの端末・claude.ai・アプリで使っている | 利用者に尋ねる。claude.ai から同期された skill は、この端末で 0 回でもほかで使っていることがある |
| transcript が期間の全体を覆っていない | settings の `cleanupPeriodDays` より前は消えている。`period.from` と比べる |

候補は、種類別の回数と最後に使った日を添えて利用者に示す。外すかどうかは利用者が決める。

## 数え方の前提

- resume と fork で写された履歴は 1 回だけ数える (assistant は message の id、slash command は行の uuid で見分ける)
- slash command は、本文の先頭が command のタグで始まる user 行だけを数える
- MCP server の plugin 名は `plugin_<plugin>_<server>` の最初の `_` までを採る。名前に `_` を含む plugin は途中で切れる
- `/skill-doctor` は transcript とは別の記録を数えるので、回数は一致しない。0 回かどうかと最後に使った日で比べる
