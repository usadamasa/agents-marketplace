---
name: open-pr
description: 作業ブランチの PR を open (Ready for review) にするときに使う。
---

# open-pr

作業ブランチの commit を 1 つにまとめて push し、本文を書き直した PR を open にする。
squash した commit の `--force-with-lease` での push は、改めて確かめずに行う。

## 1. 状態を確かめる

```bash
git status --short --branch
gh pr view --json number,state,isDraft,baseRefName,url,title,body
```

- base ブランチは、PR があれば `baseRefName`、無ければこの作業が分岐した元のブランチにする。
- 今のブランチが base か、PR の `state` が `OPEN` 以外なら、止めて報告する。
- 未 commit の変更のうち、この作業のものは `git add <path>` で stage する。関係の無いものは残して報告する。

## 2. squash する

```bash
git fetch origin
git log --oneline HEAD..origin/<feature-branch>
git merge-base origin/<base-branch> HEAD
```

`git log` は push 済みのときだけ実行する。commit が出たら、手元に無い commit がリモートにあるので、止めて報告する。

`git merge-base` が出した sha まで戻して、1 つの commit にする。`origin/<base-branch>` へ直接戻すと、
base が進んでいるときに base 側の変更を打ち消す commit になる。

```bash
git reset --soft <sha>
git commit
```

commit message は `git diff --cached` から、変更の全体を表すものを書く。

同じツリーでテストと lint を通していなければ、ここで実行する。落ちたら、push せずに止めて報告する。

## 3. push する

このブランチの GitHub Actions を監視している background task があれば止める。

| 状態 | 実行すること |
| ---- | ---- |
| 未 push | `git push -u origin <feature-branch>` |
| push 済み | `git push --force-with-lease origin <feature-branch>` |

拒否されたら、原因を調べて報告する。

## 4. 本文を書き直す

`git diff origin/<base-branch>...HEAD` を読み、タイトルと本文を新しく書く。既存の本文からは、
`Closes #N` のような issue の参照と画像だけを引き継ぐ。

- タイトル: 意義 (なぜこの変更をするのか、何ができるようになるか) を主題にする。
- 本文: 「意義」「変更」「検証」の順に組み、「意義」を主にする。「変更」は、意義を実現する要点だけにする。
- リポジトリに PR のテンプレートやタイトルの形式があれば、その枠の中で意義を主題にする。

「検証」には、今の commit で確かめた結果だけを書く。

本文をファイルに書いて proofread し、反映したファイルを PR の有無で分けて渡す。

| 状態 | 実行すること |
| ---- | ---- |
| PR がある | `gh pr edit <num> --title <title> --body-file <file>` |
| PR が無い | `gh pr create --draft --base <base-branch> --title <title> --body-file <file>` |

## 5. open にする

push した commit の CI が通るのを待つ。落ちたら、Draft のまま止めて報告する。

| 状態 | 実行すること |
| ---- | ---- |
| ユーザーが `/open-pr` を呼んだか、Draft 解除かマージを指示した | `gh pr ready <num>` |
| ユーザーの指示 (CLAUDE.md など) が Draft 解除を任せていて、その条件を満たしている | `gh pr ready <num>` |
| それ以外 | Draft のままにする |

```bash
gh pr view <num> --json url,isDraft,headRefOid,mergeable
```

`isDraft` が表のとおりで、`headRefOid` が `git rev-parse HEAD` と同じことを確かめ、PR の URL を報告する。
`mergeable` が `CONFLICTING` なら、base と競合していることも報告する。
