# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## このリポジトリの役割

Claude Code plugin の marketplace。plugin は 2 種類ある。

- 外部リポジトリの plugin: 実体 (skill・hook・daemon のコード) は各 plugin のリポジトリに置き、
  ここでは `.claude-plugin/marketplace.json` で所在を宣言するだけにする。本体の修正はそのリポジトリで行う。
- このリポジトリ内の plugin: `plugins/<name>/` に置く。

リポジトリは公開されている。仕事用の plugin と、業務や個人の情報を含む skill は置かない。

## plugin を追加・変更するとき

- このリポジトリ内の plugin: `plugins/<name>/` を変えた PR では version を毎回上げる。
  上げ方、plugin の追加・削除、skill の移行、検査は maintaining-in-repo-plugins skill に従う。
- 外部リポジトリの plugin: `.claude-plugin/marketplace.json` の `plugins` と README の「plugin 一覧」の表を同じ変更で揃える。
  `source` は `{"source": "github", "repo": "<owner>/<repo>"}` とし、`ref` / `sha` でバージョンを固定しない
  (既定ブランチの最新を配る方針)。変更後は `claude plugin validate --strict .` を通す。

## issue と PR のラベル

種類と area のラベルで分ける。付け方は `github-ops:labeling-github-issues` skill に従う。
ラベルは [usadamasa/gh-manage](https://github.com/usadamasa/gh-manage) で宣言的に管理しており、`gh label create` では作らない。

| area | 含むもの |
| ---- | ---- |
| `area: dev-workflow` | plugins/dev-workflow |
| `area: shellscript` | plugins/shellscript |
| `area: toolchain` | plugins/toolchain |
| `area: github-ops` | plugins/github-ops |
| `area: harness` | plugins/harness (guard、sandbox、writing-skills、dream) |
| `area: visuals` | plugins/visuals (cleanshot-capture ほか) |
| `area: leadership` | plugins/leadership |
| `area: marketplace` | marketplace.json、README の plugin 一覧、外部リポジトリの plugin の宣言 |
| `area: dev` | CI、validate スクリプト、リポジトリの skill |

廃止した plugin: なし。

- 本文に、閉じる issue を `Closes #N` で 1 行ずつ書く。pr-labels workflow が issue の種類と area のラベルを PR へ写す。
- issue を閉じない PR は、`gh pr create --label` で種類と area のラベルを付けて作る。
