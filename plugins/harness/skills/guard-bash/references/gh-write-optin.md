# gh の PR / issue の書き込みの opt-in

guard-bash は PR / issue の状態を変える `gh` の書き込みを ask に落とす。
この文書は、プロジェクト単位でこの確認を省く opt-in の条件と、省いても残る ask / deny をまとめる。

opt-in が無くても、`gh pr edit [<PR>] [-R <owner>/<repo>] --add-label claude-review` と `--remove-label claude-review`、
`--add-reviewer @copilot` と `--remove-reviewer @copilot` は、ほかの値とフラグを伴わなければ通る。
対象が番号・URL なら自分の作成した PR、
書かない・ブランチ名ならプロジェクトのリポジトリのものと確定したときに限る。

自分が所有するリポジトリの issue の作成と、自分が作った issue の編集、自分の PR への種類と area のラベルの追加も通る。
範囲は [SKILL.md](../SKILL.md) の「自分のリポジトリの issue・ラベル・CI の再実行」節が持つ。

`gh pr ready <PR> [-R <owner>/<repo>]` も、次を全て確かめられたときは opt-in が無くても通る。ひとつでも欠けたら ask のまま。

| 条件 | 理由 |
| ---- | ---- |
| プロジェクトか自分が所有するリポジトリの、自分が作った PR (番号か URL を `ready` の直後に書く) | 他人のリポジトリと他人の PR へ広げない。複数のリポジトリを開いたセッションには、一致を確かめるプロジェクトのリポジトリが無い |
| 自動レビュー (claude-review) の最後の判定が、今の head の commit に対する `risk: low` | `high` は毎回ユーザーに確かめる。push しても外れないラベル `risk: low` は見ない |
| 単独のコマンドで実行する (`&&` や `;` でつながない) | 前段の push で head が進むと、確かめた判定が古くなる |
| リリース PR でない (ラベル `tagpr` が無く、head が `tagpr-from-` で始まらない) | リリースにつながる操作を通さない |
| auto-merge が設定されていない | Draft の解除がマージの引き金になる |

判定が `high`、レビューが無い、レビューの後に push した PR は ask になる。
opt-in が成立しているリポジトリでは、リスクを見ずに opt-in で通る。`high` の解除の前にユーザーへ確かめることは、ユーザーの指示で守る。

Draft へ戻す `--undo`、`merge`、`close`、`reopen` は、この条件を満たしても ask のまま。

## 有効化

キーは PR 用と issue 用で分かれ、片方を有効にしてももう片方は ask のまま。
プロジェクトの `.claude/settings.json` (または `settings.local.json`) にユーザーが手で書く。
キーの書き込みは hook が deny するので、Claude Code からは有効化できない。

```json
{ "env": { "CLAUDE_ALLOW_GH_ISSUE_WRITES": "1", "CLAUDE_ALLOW_GH_PR_WRITES": "1" } }
```

次の条件を全て満たしたときだけ成立し、ひとつでも欠けたら ask に落ちる (fail-closed)。

| 条件 | 理由 |
| ---- | ---- |
| 環境変数が `1` / `true` | 有効化の指定そのもの |
| プロジェクトスコープの settings の `env` に同じキーがある (実ファイルを読む) | シェルの `export` だけで有効化させない |
| `~/.claude/settings.json` の `env` に同じキーが無い | user スコープに書くと全プロジェクトへ効く |

## 判定

opt-in が成立していても、対象ごとに判定が分かれる。

| 対象 | 判定 |
| ---- | ---- |
| 自分が作った、プロジェクトのリポジトリの PR / issue | pass |
| 他人が作った PR / issue | deny (opt-in では覆せない) |
| 作成者を特定できない・照会に失敗 | ask |
| 別のリポジトリ (`-R` / URL / `GH_REPO`) | ask |
| リリース PR (ラベル `tagpr`)、ラベルを取れなかった PR | ask (リリース PR のマージだけは opt-in と関係なく通る) |
| `gh pr merge --admin` | ask |
| `--attach` を伴う `gh pr` / `gh issue` の `comment` / `create` / `edit` | ask |
| `gh pr close --delete-branch` | ask |
| `gh issue delete` / `transfer` | ask |

`gh pr merge --delete-branch` は通る。マージ済みの head を消すだけで、`delete_branch_on_merge` と同じ結果になる。

照会で確かめられずに ask へ落ちる形は、
[SKILL.md の「照会で確かめられない形と、照会が効く書き方」節](../SKILL.md) にある。

## 確認が省かれても変わらないこと

確認プロンプトが出なくなるのは操作の許可であって、判断の委譲ではない。
PR のマージと issue の close を進めてよいかは、opt-in の後もユーザーが決める。
PR の Draft 解除は、ユーザーの指示 (CLAUDE.md など) が任せている範囲でだけ進める。任せる指示が無ければ、ユーザーに確かめる。
