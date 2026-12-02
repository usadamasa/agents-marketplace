---
name: writing-pr-review-comments
description: >-
  GitHub の PR へレビューの指摘を書き込むとき (review の本文、行への review comment、指摘を含む返信) に使う。
  自分用のコードレビューで PR へ書き込まないときは対象外。
---

# writing-pr-review-comments

PR へ書き込むレビューの指摘の先頭に、温度感を示すラベルのバッジを付ける。
読み手は、対応必須の指摘か意見かを、本文を読む前にバッジで見分ける。

## ラベルを選ぶ

指摘 1 件にラベルを 1 つ選ぶ。

| ラベル | 選ぶ指摘 | バッジ |
| ---- | ---- | ---- |
| must | 対応しないとマージを認めない (バグ、データの破損、セキュリティ、要件の欠落) | `![must](https://img.shields.io/badge/review-must-red.svg)` |
| imo | 自分ならこう書くが、今のままでも誤りではない | `![imo](https://img.shields.io/badge/review-imo-orange.svg)` |
| ask | 実装の意図を確かめる質問。答えしだいで指摘になるかが決まる | `![ask](https://img.shields.io/badge/review-ask-blue.svg)` |
| nits | 細かい指摘 (整形、不要な改行、typo) | `![nits](https://img.shields.io/badge/review-nits-green.svg)` |
| suggestion | 別のやり方の具体的な提案。採るかは作者が決める | `![suggestion](https://img.shields.io/badge/review-suggestion-blue.svg)` |

迷ったときは次で決める。

- マージを止めたい → must。止めたくないなら must にしない
- 書き換え後のコードか手段を示す → suggestion。好みを述べるだけ → imo
- 質問の形でも、答えを待たずに直してほしいなら ask にせず、その指摘のラベルにする

## コメントを書く

1. 本文の 1 行目をバッジで始め、半角スペースを置いて指摘を続ける。
2. 1 件のコメントに指摘を 1 件だけ書く。温度感の違う指摘が同じ行にあるときは、コメントを分ける。
3. review の本文 (`gh pr review --body`、reviews API の `body`) で指摘を並べるときは、箇条書きの各項目を
   バッジで始める。指摘を含まない総評 (「LGTM」、承認の一言) にはバッジを付けない。
4. スレッドへの返信は、新しい指摘を出すときだけバッジを付ける。質問への回答や「直りました」の確認には付けない。

バッジの文字列は上の表のとおりに写す。alt テキスト・色・URL を変えない。

行への review comment を reviews API でまとめて出す例:

```json
{
  "event": "COMMENT",
  "body": "3 件コメントしました。must の 1 件はマージ前に直してください。",
  "comments": [
    {
      "path": "src/cache.go",
      "line": 42,
      "body": "![must](https://img.shields.io/badge/review-must-red.svg) エラーの経路で `mu.Unlock()` が呼ばれず、次の呼び出しで deadlock します。`defer mu.Unlock()` にしてください。"
    },
    {
      "path": "src/cache.go",
      "line": 57,
      "body": "![imo](https://img.shields.io/badge/review-imo-orange.svg) `t` より `ttl` のほうが読みやすいと思います。"
    },
    {
      "path": "src/cache.go",
      "line": 80,
      "body": "![nits](https://img.shields.io/badge/review-nits-green.svg) 末尾の空行は不要です。"
    }
  ]
}
```

`gh api repos/<owner>/<repo>/pulls/<number>/reviews --input <file>` で渡す。

## ツールが投稿するコメント

`/code-review --comment` のように、ツールが自分で本文を組んで投稿するコメントは、ツールの書式に任せる。
その後に Claude が書き足す指摘とまとめのコメントには、この skill のバッジを付ける。

## APPENDIX: 由来

ラベルとバッジは記事 [Text Blaze を使って PR レビューのコメントにラベルを付ける](https://qiita.com/iganin/items/aee297eade84849cc9cd)
のスニペットに揃えてある。人のレビュアーは Chrome 拡張の Text Blaze で同じバッジを入れる
(ショートカットは `/must` `/imo` `/ask` `/nits` `/suggestion`)。Claude と人のコメントが同じ見た目になるよう、
文字列を変えずに使う。
