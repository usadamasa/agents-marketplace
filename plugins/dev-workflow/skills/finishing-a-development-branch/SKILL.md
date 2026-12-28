---
name: finishing-a-development-branch
description: 実装が終わってテストが通り、作業ブランチを PR にするとき、PR のマージを指示されたときに使う。
---

# finishing-a-development-branch

作業ブランチを PR にして、指示されたらマージするまでの手順を扱う。統合は PR だけで行い、ローカルでマージしない。

## 1. base ブランチを確かめる

base ブランチは、この作業が分岐した元のブランチになる。たいていは計画、会話、ブランチの upstream に
書いてある。分からなければ、推測した分岐元を示して、それで合っているかを聞く。
`main` を前提にしない。stacked PR では下の PR のブランチが base になる。

## 2. base に追いつく

作業中に別のセッションのマージで base が進んでいることがある。CI は branch と base を merge した commit でテストを
実行するので、古い base の上で通したテストは CI での結果を保証しない。テストの前に base を取り込む。

```bash
git fetch origin <base-branch>
git merge-base --is-ancestor origin/<base-branch> HEAD
```

exit 0 なら base は取り込み済みで、手順 3 へ進む。exit 1 なら取り込む。やり方は branch を push 済みかで分ける。

| 状態 | 取り込み方 |
| ---- | ---- |
| upstream が無い (未 push) | `git rebase origin/<base-branch>` |
| upstream がある (push 済み) | `git merge origin/<base-branch>` |

競合したら解消し、解消の仕方に迷う箇所はユーザーに聞く。

## 3. テストを確かめる

プロジェクトのテスト一式 (`npm test` / `cargo test` / `pytest` / `go test ./...`) と lint を、これから push する
ツリーで実行する。手順 2 で取り込んだなら、取り込む前に通した結果は使わず実行し直す。
落ちたら失敗を報告して止まる。PR を作るのはテストが通ってから。

## 4. 残課題の扱いを決める

PR を作る前に、残課題を挙げる。残課題は、直していない箇所・確かめていない挙動・決めていない判断を指す。
挙げた件は 1 件ずつ扱いを決め、扱いの決まっていない件を残さない。扱いの決めごとが利用者の指示にあれば従う。
ここでツリーを変えたら、手順 3 のテストと lint を実行し直す。

## 5. PR を作る

dev-workflow:open-pr skill に従う (必須)。ユーザーへの報告は PR の URL、変更、検証結果で組む。

### CI を待つ

push したら、PR の head の commit の run を待つ。待つ対象は commit で決める
(APPENDIX「PR でなく commit で待つ理由」)。push したら、その場で `git rev-parse HEAD` の sha を控え、
PR の `headRefOid` と比べる。
push の直後は `headRefOid` が前の commit を返すことがあるので、控えた sha と一致するまで 30 秒ほど置いて
取り直す。5 分たっても一致しなければ、PR の head が別の commit を指しているとユーザーへ報告する。
`gh run list --commit` には、控えた sha (`git rev-parse HEAD` の出力) を 40 桁のまま渡す。`git pull` や
`git log --oneline` の出力に出る短い sha を渡すと、run があっても `[]` が返る。

```bash
gh pr view <num> --json headRefOid --jq .headRefOid
gh run list --commit <sha> --json databaseId,workflowName,status,conclusion,createdAt
```

1 つの commit に、workflow ごとの run が複数並ぶことがある。出力を上の行から順に当てはめる。

| 出力 | すること |
| ---- | ---- |
| `[]` (exit 0) | run がまだ作られていない。30 秒ほど置いて取り直す。5 分たっても `[]` なら、この commit では CI が起動しないとユーザーへ報告し、マージへ進むかはユーザーの判断を待つ |
| `status` が `completed` でない run がある | そのうち 1 つを `gh run watch <run-id> --exit-status` で待ち、終わったら exit code に依らず一覧を取り直す |
| どの run も `completed` | 30 秒ほど置いて一覧をもう 1 度取る。run が増えていれば、その一覧で表を当てはめ直す。増えていなければ、workflow ごとに `createdAt` が最も新しい run の `conclusion` を見る。どれも `success` か `skipped` なら通った。それ以外 (`failure`、`cancelled`、`timed_out` など) があれば、その run を落ちたものとして報告する |

`gh pr edit` で本文やラベルを変えた後も、同じ commit の一覧を取り直す (APPENDIX「PR でなく commit で待つ理由」)。

`run_in_background` で待つときは、返った task ID を控え、裏の待ちは 1 本だけにする。自分で終わった待ちは
止めなくてよい。動いている待ちは、次のときに `TaskStop <task-id>` で止めてから進む。

- 同じブランチへ push し直す前。前の commit の run を待っても、次の commit の結果は分からない
- PR がマージされた後、または閉じた後

## 6. PR をマージする

マージはユーザーが指示したときだけ行う。それまでに PR へ届いたフィードバックは、今の worktree で直す。
この手順は元のチェックアウトを変えない。worktree を使っていれば、その中に居たまま進める。

1. PR の commit を書き換える必要があるかを確かめる。

   ```bash
   git fetch origin <base-branch> <feature-branch>
   git merge-base --is-ancestor origin/<base-branch> HEAD
   git rev-list --count origin/<base-branch>..HEAD
   git rev-parse HEAD origin/<feature-branch>
   ```

   表は上の行から順に当てはめる。

   | 状態 | すること |
   | ---- | ---- |
   | exit 0、count が 1、rev-parse の 2 行が同じ | 書き換えない。CI で通った commit がそのままマージされる |
   | それ以外 (base が進んだ、PR の後に commit が増えた) | 手順 2、手順 3 を通し、dev-workflow:open-pr skill に従う。Draft の解除だけは open-pr skill で行わず、手順 6 の 3 で行う |

   どちらの行でも、済んだら `git rev-parse HEAD` の sha を控える。CI の待ち方は手順 6 の 3 で決め、待つときは手順 5 の「CI を待つ」を使う。
2. `gh pr list --base <branch> --state open` で、このブランチを base にしている PR を探す。あれば
   `gh pr edit <num> --base <マージ先>` で付け替える。stacked PR を畳むなら `gh stack merge --merge` を使う。
3. リポジトリの設定、base の必須チェック、PR が Draft かを見る。Draft でも、ここではまだ解除しない。

   ```bash
   gh api repos/{owner}/{repo} --jq .full_name,.allow_auto_merge,.delete_branch_on_merge
   gh api repos/{owner}/{repo}/rules/branches/<base-branch>
   gh pr view <num> --json isDraft,headRefOid
   ```

   1 つ目のコマンドは 3 行を出す。その 1 行目 (`<owner>/<repo>`) を、下の `gh pr merge` の `--repo` に渡す。
   2 つ目のコマンドの出力に `type` が `required_status_checks` の要素があれば、base に必須チェックがある。
   旧来の branch protection のリポジトリでは `gh api repos/{owner}/{repo}/branches/<base-branch>/protection` の
   `required_status_checks` を見る (`Branch not protected` の 404 なら無い)。
   マージ方式のフラグ (`<方式>`) はリポジトリの指示に従う。

   | 状態 | 実行すること |
   | ---- | ---- |
   | 2 つの設定が `true` で、base に必須チェックがある | `gh pr merge <num> --repo <owner>/<repo> --auto <方式>` |
   | それ以外 | PR の最新の commit の run が通るのを手順 5 の「CI を待つ」で待ってから `gh pr merge <num> --repo <owner>/<repo> --delete-branch <方式>`。マージしたら手順 7 へ進む |

   Draft が外れている PR では、表の `gh pr merge` だけを実行する。Draft の PR では、表の `gh pr merge` の前に解除をつなぎ、
   1 回の Bash 呼び出しで実行する。Draft 解除はマージの指示に含まれる。Draft のままでは auto-merge を
   付けられない (`Pull request is a draft (enablePullRequestAutoMerge)`)。

   ```bash
   gh pr ready <num> --repo <owner>/<repo> && gh pr merge <num> --repo <owner>/<repo> <表のフラグ> --match-head-commit <sha>
   ```

   - `<sha>` には、手順 6 の 1 で控えた sha を 40 桁のまま渡す。レビューを確かめた commit と、CI を待ったならその commit も、
     この sha と同じになる。`headRefOid` がこの sha と違えば、実行せずに止めて報告する (push の直後は手順 5 の
     「CI を待つ」のとおり取り直す)。確かめた後に PR の head が変わっていれば、GitHub がマージを拒む。
   - `--auto` を使わない行では、CI が通るのを Draft のまま待ってから実行する。
   - Draft の間は CI の job を飛ばすリポジトリ (CI の workflow の job に `github.event.pull_request.draft` を見る `if:` がある) では、
     Draft のまま待っても CI の結果を得られない。1 回にまとめず、`gh pr ready` の後に CI が通るのを待ってからマージする。
     `ready_for_review` のトリガーがあるだけの workflow (auto-merge-low など) は CI の job を飛ばさないので、1 回にまとめる。
   - `--auto` のマージが `is in clean status (enablePullRequestAutoMerge)` で失敗したら、`state` が `OPEN` のままなのを確かめ、
     同じ `gh pr merge` を同じ `<sha>` で 1 回だけ実行し直す。解除の直後は gh の読む状態が遅れることがあり、
     すぐマージできる PR に auto-merge を付けようとして拒まれる。
   - それ以外の理由か、実行し直しても、解除だけが成功してマージが失敗したら、`gh pr view <num> --json state,isDraft` で状態を確かめて、失敗の文と一緒に報告する。
     Draft へ戻す操作と、別のマージ方法は試さない。

   `gh pr` が GraphQL を拒まれて使えないクラウドのセッションでは、同じ 1 回の呼び出しを `gh api` で書く。
   `ccr/` の付くパスはクラウドのセッションにしか無いので、手元の端末では上の `gh pr` の形を使う。

   ```bash
   gh api -X POST repos/<owner>/<repo>/pulls/<num>/ccr/ready_for_review && gh api -X PUT repos/<owner>/<repo>/pulls/<num>/merge -f merge_method=<merge | squash | rebase> -f sha=<sha>
   ```

   - `sha` が `--match-head-commit` に当たる。`--auto` に当たる指定は無いので、CI が通るのを Draft のまま待ってから実行する。
     Draft の間は CI の job を飛ばすリポジトリの扱いと、マージだけが失敗したときの扱いは、`gh pr` の形と同じにする。
   - リモートのブランチは `delete_branch_on_merge` が消す。無効のリポジトリでは残ることを報告に書く。

   ユーザーが複数の PR のマージをまとめて指示したら、PR ごとの解除とマージを `&&` で並べ、全体を 1 回の呼び出しにする
   (`gh pr` の形も同じ)。許可の確認が 1 回で済む。並べるのは、指示で名指しされ、`<sha>` の CI が通っている PR だけにする。
   途中で失敗すると後ろは実行されないので、PR ごとに `state` を確かめ、マージできた PR とできなかった PR を分けて報告する。

   `gh pr merge` には `--repo` を付ける。付けると gh は手元のブランチ削除 (マージ先への checkout と pull、
   `git branch -D`、ほかの worktree の `git worktree remove`) を飛ばし、`--delete-branch` ではリモートのブランチだけを消す。
   付けないと、cwd で作業ブランチを checkout しているとき、gh がマージ先へ切り替えて pull してしまう。
   `--auto` は、必須チェックが通っていなければ auto-merge を付けて CI 待ちを GitHub に任せ、通っていれば
   その場でマージする。必須チェックが無い base や `allow_auto_merge` が無効のリポジトリでは、CI の途中でも
   その場でマージするので、`--auto` を付けない ([cli/cli#8792](https://github.com/cli/cli/issues/8792))。`--auto` では gh がブランチを消さず、リモートのブランチは
   `delete_branch_on_merge` によってマージ時に GitHub が消す。
4. `--auto` を付けて実行したら、`gh pr view <num> --json state,autoMergeRequest` で結果を見る。

   | 結果 | 報告 |
   | ---- | ---- |
   | `state` が `MERGED` | マージした。裏で CI を待っていれば `TaskStop` で止め、手順 7 へ進む |
   | `autoMergeRequest.mergeMethod` が入っている | auto-merge を設定し、必須チェックの通過を待っている。マージ済みとは書かず、worktree と元のチェックアウトはマージ後に手順 7 で片付けると書く。次に呼ばれたとき `MERGED` を確かめてから手順 7 へ進む |

   待っている間に CI が落ちても auto-merge は外れない。直して push すれば、通った時点でマージされる。
   PR を Draft に戻すと auto-merge は外れる。auto-merge が待つのは必須チェックだけで、必須でないチェックが
   落ちてもマージは止まらない。

手順 6 の 2 を飛ばして、ほかの PR が base にしているブランチを消すと、GitHub はその PR を retarget せずに閉じる。
閉じた PR は base を変えられず、reopen もできない ([cli/cli#14223](https://github.com/cli/cli/issues/14223))。

## 7. 元のチェックアウトを揃える

元のチェックアウト (ブランチ、HEAD、作業ツリー、ローカルのブランチ) を変えるのは、この手順だけになる。
`gh pr view <num> --json state --jq .state` が `MERGED` を返してから始める。

1. cwd が worktree なら `ExitWorktree` の `remove` で抜ける。`remove` は worktree のブランチも消す。
   未マージのコミットを理由に拒否されたら、push 済みであることを確かめて `discard_changes: true` で抜ける。
   自分のセッションの worktree を `git worktree remove` で手で消さない (セッションがその worktree を追い続け、ロックが残る)。
   `Another Claude Code session (process N) is running in this worktree` で拒否されたら、その worktree を cwd にする
   別のプロセスが居る。commit や push の後に hook が裏で起こすプロセス (セキュリティレビューなど) は十数秒で終わるので、
   `sleep 20` を `run_in_background` で実行し、終わりの通知を受けてから同じ `remove` を呼び直す。3 回拒否されたら、
   `keep` で抜けず、拒否の文に出た process の番号を添えて依頼元へ返す。
   アプリが作った worktree のように、`ExitWorktree` で元のチェックアウトへ戻れないときは、2 の代わりに次を行って 3 へ進む。
   利用者の指示に、元のチェックアウトのマージ先だけを進める方法があれば従い、結果を報告する。無ければ、元のチェックアウトが
   未同期であることを報告する。
2. 元のチェックアウトのマージ先のブランチを origin に揃える。元のチェックアウトは、worktree を使ったなら 1 で戻った cwd、
   使っていなければ作業した cwd になる。どちらでも cwd で次を打つ。

   ```bash
   git branch --show-current
   git status --porcelain
   ```

   元のチェックアウトは別のセッションも使うので、利用者の作業に触れない打ち方を、上の行から順に当てはめて選ぶ。

   | 状態 | 実行すること |
   | ---- | ---- |
   | `git status --porcelain` が空でない | 揃えずに止まる。未同期であることと、出力のファイルを報告する |
   | ブランチがマージ先 | `git fetch origin <base-branch>`、`git merge --ff-only origin/<base-branch>` |
   | ブランチが今マージした作業ブランチ | `git switch <base-branch>`、`git fetch origin <base-branch>`、`git merge --ff-only origin/<base-branch>` |
   | それ以外 (detached HEAD を含む) | `git fetch origin <base-branch>:<base-branch>`。checkout を変えずにローカルのマージ先を fast-forward で進める。`origin/<base-branch>` も同じ fetch で進む |

   `git switch`、`--ff-only`、`git fetch origin <base-branch>:<base-branch>` が拒否されたら (ローカルのマージ先が
   分岐している、別の worktree がマージ先を checkout している)、そのまま止めて拒否の文を報告する。揃えるために
   reset や force は使わない。
3. 2 の表の行を実行した後 (止まった行でも)、今マージした作業ブランチを片付ける。1 の `remove` が既に消していることも、
   git が削除を拒んで残っていることもあるので、残っているかを次の項目で確かめてから消す。

   - `git branch --list <feature-branch>` が空なら、既に消えているので、することは無い。
   - `git worktree list` のどの行にも `[<feature-branch>]` が無ければ、`git branch -d <feature-branch>` で消す。
     あれば消さずに、checkout している worktree のパスを報告する (別のセッションの worktree は外さない)。
   - `-d` が `not fully merged` で拒否されたら (squash や rebase でマージした、マージ先を揃えずに止まった)、
     `git rev-parse <feature-branch>` と PR の `headRefOid` を比べる。同じなら `git branch -D <feature-branch>` で消し、
     違えば消さずに報告する。

## APPENDIX: PR でなく commit で待つ理由

`gh pr checks <num> --watch` は、PR に付いたチェックが全部終わるまで抜けない。push で新しい run が足されると
それも待ち続けるので、どの commit を待っているかが決まらない。push のたびに立て直すと、古い待ちが
マージの後まで残る。新しい commit の run が作られる前に始めると、pending のまま exit 8 で抜けることもある。
push の後に `gh pr edit` で本文を変えると、`edited` でも起動する CI が push の run を取り消し、同じ commit に
新しい run を作る。ラベルを足したときも、`labeled` で起動する workflow の run が同じ commit に足される。
`gh pr checks` は取り消された job を fail と出す。commit の一覧では、取り消された run より新しい run が
同じ workflow に並ぶので、最も新しい run で判断できる。ただし取り消しから新しい run が作られるまでの間があり、
`pull_request_target` のように遅れて作られる workflow の run もあるので、通ったと決める前に一覧を 1 度取り直す。

`gh run watch --exit-status` の exit code は、`success` で終われば 0、`failure`、`cancelled`、`skipped` の run と
存在しない run ID では 1 になる。`skipped` も 1 になるので、通ったかどうかは exit code でなく一覧の `conclusion` で
決める。
