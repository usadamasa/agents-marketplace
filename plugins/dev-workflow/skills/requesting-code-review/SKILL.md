---
name: requesting-code-review
description: まとまった変更をマージする前や、自分の読みに引きずられない読みが欲しいときに、コードレビューを subagent へ頼むときに使う。
---

# requesting-code-review

書いた本人とは別の reviewer (subagent) が変更を読み、マージ前に欠陥を見つける。

## 頼むとき

- まとまった変更をマージする前。仕上がった差分に対して 1 回頼む。
- 自分の読みが前提に縛られていそうなとき (同じ箇所を何度も直した、詰まった)。

小さな変更や、自分で diff を読めば足りる変更は、自分で読む。reviewer を起こすと、文脈を渡す手間と待ち時間がかかる。

## 頼み方

1. 範囲の SHA を決める。`<base-branch>` は作業ブランチの分岐元。

   ```bash
   BASE_SHA=$(git merge-base origin/<base-branch> HEAD)
   HEAD_SHA=$(git rev-parse HEAD)
   ```

2. [code-reviewer.md](code-reviewer.md) の brief を埋めて subagent を起こす。
   作ったもの (`[DESCRIPTION]`)、要件 (`[PLAN_OR_REQUIREMENTS]`、計画のファイルのパスかタスクの本文)、
   SHA の範囲を渡す。書き手が考えた経緯から reviewer の読みを切り離せるよう、
   会話の履歴は渡さず、成果物と要件だけを渡す。
3. 返ってきた指摘への対応は dev-workflow:receiving-code-review に従って決める。

## 完了条件

マージの判断を変える指摘 (誤動作、データの損失、セキュリティ、要件とのずれ) が、直っているか、
直さない理由をユーザー (PR なら PR の本文) に書いてある。
