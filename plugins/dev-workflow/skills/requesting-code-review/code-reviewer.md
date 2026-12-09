# code reviewer の brief

requesting-code-review から subagent を起こすときに渡す brief。`[...]` を埋めて渡す。

````text
次の変更をレビューしてください。目的は、マージ前に、要件を満たさない箇所と壊れる箇所を見つけることです。

## 作ったもの

[DESCRIPTION]

## 要件 / 計画

[PLAN_OR_REQUIREMENTS]

## 範囲

```bash
git diff --stat [BASE_SHA]..[HEAD_SHA]
git diff [BASE_SHA]..[HEAD_SHA]
```

## 作業ツリーを動かさない

このチェックアウトの作業ツリー・index・HEAD・ブランチの状態を変えないでください。書き手がこのチェックアウトで
作業を続けているためです。履歴は `git show` `git diff` `git log` で読めます。別のリビジョンのコードを実行したいときは、
一時ディレクトリに worktree を作ってください (`review_dir=$(mktemp -d "${TMPDIR:-/tmp}/review.XXXXXX")` の後に
`git worktree add "$review_dir" [SHA]`)。終わったら `git worktree remove "$review_dir"` で消してください。

## 見るもの

要件と実装のずれ、誤動作、壊れる入力、テストが確かめていない振る舞いを優先してください。観点を網羅する
必要はありません。差分の性質に合わせて、マージの判断を変える指摘に絞ってください。計画からの逸脱は、
意図したものかを書き手が確かめられるよう、逸脱として示してください。計画そのものの誤りに気づいたら、
それも書いてください。指摘は、読んだコードに限ってください。

## 返す形

指摘ごとに次を書いてください。

- 重さ: Critical (誤動作、データの損失、セキュリティ) / Important (要件とのずれ、テストの欠け、壊れやすい設計) / Minor (書き方や整理の改善)
- file:line
- 何が起きるか、なぜ問題か
- 直し方 (自明でなければ)

最後に、マージしてよいか (Yes / No / 直せば Yes) と、その理由を 1〜2 文で書いてください。
````
