---
name: guard-bash
description: Bash の guard (guard-bash) が git・gh のコマンドや Bash からのファイルの書き込みを deny / ask にした理由と通る書き方を調べるとき、gh の PR / issue の書き込みの確認をプロジェクト単位で省く opt-in を扱うときに使う。
---

# guard-bash

guard-bash は Bash の PreToolUse hook で、どのプロジェクトでも git・gh のコマンドと、
Bash からのファイルの書き込みを判定する。
git・gh の判定のうち字面で決まらないものは、コマンドが動くリポジトリや GitHub へ照会して決める。
この skill は、deny / ask になった理由の調べ方と通る書き方、gh の書き込みの確認を省く opt-in をまとめる。

GitHub での作業の進め方 (issue の起票、ラベル、PR の作成とマージ) は扱わない。それぞれを扱う skill に従う。

## 判定を読む

git・gh の今のルールの一覧は、バイナリが自分で出す。
バイナリは、セッションの開始時に harness plugin のデータの置き場へビルドされる。

```sh
~/.claude/plugins/data/harness-usadamasa/bin/guard-bash -rules-doc
```

ルールは allow → deny → ask の順に評価し、最初に当たった判定で確定する。
deny と ask の理由文は、一覧の `gh` と `git` の節の 1 行に対応する。
ファイルの書き込みの判定は一覧に無く、「ファイルを書き換える」節が持つ。

ask には 2 種類ある。

| 種類 | 対処 |
| ---- | ---- |
| 一覧の ask のルールに当たった (タグの送信、リリース PR への書き込みなど) | 形を変えずに、ユーザーの確認を受ける |
| 照会で確かめられなかった | 「照会で確かめられない形と、照会が効く書き方」の節にある書き方で実行し直す |

## git と gh

### 照会で決まる判定

照会で確かめられなかったときは ask に落ちる (fail-closed)。

| 判定 | 照会 |
| ---- | ---- |
| PR / issue が自分の作成か、リリース PR か、auto-merge を設定済みか | `gh pr view --json author,labels,headRefName,headRefOid,autoMergeRequest,url`、`gh api user`。`gh api` で指した PR / issue は `gh api repos/<owner>/<repo>/pulls/<n>` か `.../issues/<n>` |
| 再実行する run が PR の検査か | `gh api repos/<owner>/<repo>/actions/runs/<id>` |
| 自動レビューが今の head を `risk: low` と判定したか (`gh pr ready` のとき) | `gh api repos/<owner>/<repo>/pulls/<n>/reviews` |
| gh の対象がプロジェクトのリポジトリか | cwd とプロジェクトの `git-common-dir` |
| push する名前がタグか | `git for-each-ref refs/tags/<name>` |
| 設定が push にタグを足すか | `git config` (`push.followTags`、`remote.<name>.push`、`remote.<name>.mirror`) |
| push が送る履歴にリリース PR の head があるか | `git for-each-ref --merged` / `--contains` |

リリース PR は、gh の側ではラベル `tagpr`、git の側では head ブランチ名の接頭辞 `tagpr-from-` で見分ける。
opt-in なしで通す `gh pr ready` では、gh の側でも両方を見る。

リリース PR のマージは確認なしで通る。条件は次のすべて。

- ラベル `tagpr` と head の接頭辞 `tagpr-from-` が揃い、作成者が bot か自分
- プロジェクトか自分が所有するリポジトリの PR
- `gh pr merge <番号か URL> [--merge | --squash | --rebase] [-R <owner>/<repo>]` か、REST の `PUT .../pulls/<n>/merge`

`--admin`・`--auto`・`--delete-branch` を伴う形と、リリース PR へのほかの書き込みは ask か deny のまま。

### 照会で確かめられない形と、照会が効く書き方

次の形は、照会で確かめられないので ask になる。右の列の書き方で実行し直すと、照会の結果で判定が決まる。

| ask になる形 | 照会が効く書き方 |
| ---- | ---- |
| chain に `cd` / `pushd` / `popd` がある (`command cd` や `builtin cd` も同じ)、`env -C` や `find -execdir` で実行する | 対象のリポジトリを cwd にして、素の 1 文で実行する。`cd` が先頭の 1 つだけなら、`cd <絶対パス> && <コマンド>` でも移った先のリポジトリを照会する |
| 関数の定義かループがあるコマンドの、どこかに `cd` がある | 同上 |
| `git -C` / `--git-dir` / `--work-tree` 付き、`GIT_DIR` / `GIT_CONFIG_*` の代入 | 同上。コマンド全体が `git -C <絶対パス> <verb> ...` だけなら、`-C` の先のリポジトリを照会する |
| `GH_REPO` / `GH_HOST` の代入 | `-R <owner>/<repo>` で対象を渡す |
| 引数に変数やコマンド置換がある (`git push origin "$BRANCH"`) | ブランチ名や番号を字面で書く |
| gh の番号や URL を verb の直後に置いていない (`gh pr merge --squash 5`) | `gh pr merge 5 --squash` |
| ブランチと同名のローカルのタグがある | `refs/heads/<name>` で完全修飾する |
| `push.followTags` が true のリポジトリでの push | `--no-follow-tags` を付ける |

`cd <絶対パス> &&` で照会が効くのは、全体を `&&` だけでつなぎ、パスに変数・`..`・glob を書かない形に限る。
`git -C <絶対パス>` で照会が効くのは、ほかのコマンド・リダイレクト・代入を伴わない単独のコマンドで、
`-C` を `git` の直後に 1 つだけ置き、パスに変数・`..`・glob を書かない形に限る。
この形でも、force の指定 (`-f`、`--force*`、`+<refspec>`) がある push と、main / master / remote の既定ブランチ宛ての push は ask になる。
パスを読めない `cd` でも、`&&` か `;` で順につないだ `gh api repos/<owner>/<repo>/...` は、対象が字面で決まるので照会する。
strict sandbox の環境では、cwd の外への `cd` を `git` / `gh` の前に置くと、照合が外れて deny になる
(harness:sandbox-troubleshooting skill)。そこで通るのは、cwd 自身への `cd` だけになる。
`git -C` を前置した書き込みも、同じ環境では照合が外れて deny になる。

`.envrc` などが `GH_REPO` / `GH_HOST` / `GIT_DIR` を Bash のシェルにだけ載せているセッションでは、
どの書き方でも ask になる。hook から値が見えないためで、実行し直しても通らない。
ユーザーの確認を受けて進め、どの変数が載っているかをユーザーへ伝える。

env ファイル (`CLAUDE_ENV_FILE`) が別のファイルやコマンドの出力を読み込む (`source`、`eval "$(...)"`) か、
構文として読めないときも、何が載るか決まらないので同じ扱いになる。

### 設定の置き場を差し替える形

git の hook を飛ばす形と、引数に現れないオプションを curl へ足せる形も止める。この判定は `-rules-doc` の一覧に無い。

| 止まる書き方 | 判定 | 通る書き方 |
| ---- | ---- | ---- |
| `core.hooksPath` を `git -c`、`--config-env`、`GIT_CONFIG_KEY_<n>`、`GIT_CONFIG_PARAMETERS`、`git config` で差し替える | deny | 差し替えを外し、hook が落ちる原因を直す |
| `CURL_HOME` を代入する | deny | 要るオプションを curl の引数に書く |
| `HOME` か `XDG_CONFIG_HOME` を代入したコマンドの中で curl を実行する | ask | curl を別のコマンドに分ける |

### 作成者と添付で決まる判定

| 書き込み | 判定 |
| ---- | ---- |
| 他人が作った PR / issue の状態を変える (`edit` `close` `reopen` `merge` など)、他人が書いた review comment を `gh api` で編集・削除する | deny (作成者本人に頼む) |
| 他人の PR / issue へコメントを投稿する (`gh pr comment`、`gh issue comment`) | 通る |
| bot が作った PR の `gh pr merge`、他人の issue へ sub-issue を登録するだけの `gh issue edit` | ask |
| 作成者を照会で特定できない | ask |
| `--attach` を伴う `gh pr` / `gh issue` の `comment` / `create` / `edit` | ask (上げるファイルを名指しで確かめる) |

deny の行と `--attach` の行は、opt-in が成立していても判定が変わらない。
`--attach` はローカルのファイルを GitHub へ上げるので、確認ではどのファイルが出ていくかを見る。

### 自分のリポジトリの issue・ラベル・CI の再実行

自分のアカウントが所有するリポジトリでは、次の操作が opt-in なしで通る。`gh api` の形も同じになる。

| 操作 | 通る形 |
| ---- | ---- |
| issue の作成 | `gh issue create`、`POST repos/<owner>/<repo>/issues` |
| 自分が作った issue の編集 (題、本文、assignee、ラベル、milestone、type) | `gh issue edit <n>`、`PATCH .../issues/<n>`、`.../issues/<n>/labels` |
| 自分が作った PR に種類 (`bug` `chore` `documentation` `enhancement` `investigation` `refactor`) と `area: *` のラベルを足す | `gh pr edit <n> --add-label <ラベル>`、`POST .../issues/<n>/labels` (どちらも、ほかの変更を混ぜない) |
| 自分を assignee に足す (PR / issue の作成者を問わない) | `gh pr edit <n> --add-assignee @me`、`POST .../issues/<n>/assignees` (どちらも、ほかの変更を混ぜない) |
| 自分が起こした PR の検査の再実行 | `POST .../actions/runs/<id>/rerun-failed-jobs`、`.../rerun` (フィールドは付けない) |

issue の close・reopen・delete・transfer は ask になる。
PR では、ほかのラベル (リリースのバージョンを決める `tagpr:*`、判定を表す `risk:*` など) を足す操作と、ラベルを外す操作も ask になる。

`gh api` での再実行が通るのは、event が `pull_request` の run と CodeQL の run だけになる。次の run は ask になる。

| run | 再実行で起きること |
| ---- | ---- |
| main への push の run (gh-manage の Settings、tagpr など) | 設定の反映やリリースが進む |
| 自動レビュー (claude-review) | 回数の上限に数えられずに Claude を呼ぶ |
| 手動か定期で起動した run | Claude を呼ぶ評価や、更新の PR の作成が動く |
| bot が起こした run | 検査が通ると、予約済みの auto-merge がマージやリリースを進めうる |

workflow の起動 (`gh workflow run`、`POST .../actions/workflows/<file>/dispatches`) は、どのリポジトリでも ask になる。
`gh api` の形では、フィールドを `-f ref=<ref>` と `-f 'inputs[<name>]=<値>'` だけにする。ほかのフィールドと `--input` を伴う形は deny になる。

### gh pr と同じ操作を gh api で行う

`gh pr` は GraphQL を使うので、REST しか通らない環境 (Claude Code のクラウドのセッション) では失敗する。
次の REST の形は、同じ操作の `gh pr` / `gh issue comment` と同じ基準で判定する。

| 操作 | REST の形 | 判定 |
| ---- | ---- | ---- |
| PR の作成 | `POST repos/<owner>/<repo>/pulls` | 通る |
| コメント | `POST .../issues/<n>/comments` | 通る |
| 題・本文 | `PATCH .../pulls/<n>` に `title` / `body` だけ | 自分の PR なら通る |
| assignee | `POST` / `DELETE .../issues/<n>/assignees` | 自分の PR / issue なら通る。自分が所有するリポジトリで自分だけを足す `POST` は、作成者を問わず通る |
| `claude-review` の付け外し | `POST .../issues/<n>/labels`、`DELETE .../issues/<n>/labels/claude-review` | 自分の PR なら通る |
| 種類と `area: *` のラベルの追加 | `POST .../issues/<n>/labels` | 自分が所有するリポジトリの、自分の PR なら通る |
| Draft の解除 | `POST .../pulls/<n>/ccr/ready_for_review` (クラウドのセッション専用) | `gh pr ready` と同じ条件で通る。外れたら ask |
| マージ | `PUT .../pulls/<n>/merge` | ask |
| close、reopen、base、ほかのラベル、Draft へ戻す | `PATCH .../pulls/<n>`、`.../labels`、`.../ccr/convert_to_draft` | ask |

- 他人の PR / issue への書き込みは、コメントを除いて deny になる。
- フィールドは `-f` / `-F` で渡す。ファイルから読めるのは `-F body=@<file>` だけになる。
- `--input`、`--header`、`--hostname` を付けた形と、owner / repo を `{owner}` / `{repo}` で書いた形は deny になる。
- opt-in は `gh pr` の形にだけ効き、`gh api` の ask は省けない。

### gh api graphql の文書をファイルで渡す

`gh api graphql -F query=@<file>` の文書は、guard が読んで判定する。読むのは素の 1 文のときだけで、
ファイルは cwd の配下 (`./tmp` など) に置く。cwd の外のファイルは読まず、allow に当たらないので deny になる。
ファイルを書く Write と `gh` の呼び出しは別の応答に分ける (同じ応答だと、guard が書き込み前の中身を読んで判定しうる)。

### gh の PR / issue の書き込みの opt-in

gh の PR / issue の書き込みは ask に落ちる。自動レビューが `risk: low` と判定した自分の PR の `gh pr ready` のように、
opt-in が無くても通る形もある。その条件と、プロジェクト単位でこの確認を省く opt-in の条件と、
省いても残る ask / deny は [references/gh-write-optin.md](references/gh-write-optin.md) が持つ。

## ファイルを書き換える

ファイルの変更は、Edit ツール (既存ファイルの一部を直す) か Write ツール (新規作成・全体の置き換え) で行う。
Bash から書くのは、一時ファイルの置き場へ出力を保存するときと、置き場のファイルを入力として渡すときだけにする。
Bash からの書き換えは差分が残らず、既存の内容を読まずに上書きしやすく、途中で失敗すると部分適用のまま残る。

| 通る形 | 例 |
| ---- | ---- |
| 置き場へのリダイレクトと `tee` | `task test > ./tmp/test.log 2>&1` |
| 置き場のファイルの in-place 編集 | `sed -i '' 's/a/b/' ./tmp/work.txt` |
| fd の複製、プロセス置換、`/dev/null` などの特殊ファイル | `go build ./... 2>&1`、`ls foo 2>/dev/null` |
| 長い入力を、Write ツールで置き場へ書いてからリダイレクトで渡す | `cmd < ./tmp/input.json` |

置き場は、パスの字面が次で始まるものに限る。

`./tmp/` `tmp/` `../tmp/` `/tmp/` `/private/tmp/` `$TMPDIR/` `${TMPDIR}/` `~/tmp/` `$HOME/tmp/` `${HOME}/tmp/`

判定は字面で行い、変数とチルダを展開しない。そのため、次の形は置き場を指していても置き場として扱われない。

- 宛先を変数で渡す (`> "$OUT"`)
- 置き場を、上の一覧に無い絶対パスで書く (`~/tmp` を展開した絶対パス、リポジトリの `tmp` の絶対パス)
- 途中に `..` を含む (`./tmp/../AGENTS.md`)
- 置き場のディレクトリそのものを指す (`> ~/tmp`)

| deny される形 | 例 |
| ---- | ---- |
| `>` / `>>` (`&>` `>\|` を含む) の宛先が置き場の外 | `jq '.a = 1' settings.json > settings.json.new` |
| `tee` の引数が置き場の外 | `cmd \| tee -a AGENTS.md` |
| `sed` / `perl` / `ruby` の in-place 編集 (`-i`、`-i.bak`、`-pi`、`--in-place`) の対象が置き場の外 | `perl -pi -e 's/a/b/' README.md` |
| 出力が置き場の外のファイルへ向く heredoc | `cat <<'EOF' > docs/note.md` |

heredoc は、出力をファイルへ向けたときだけ `>` の行に当たる。コマンドの標準入力へ渡す形は、この判定の対象外。

`sandbox.excludedCommands` に置いたコマンドは、リダイレクトを付けると置き場へ向けても sandbox の外で動く形から外れる。
guard-bash はその形を別のルールで deny する (read-only の git などは除く)。
出力の受け方は harness:sandbox-troubleshooting skill に従う。

## 実装の所在

ルールと照会の実装は harness plugin の [`cmd/guard-bash`](../../cmd/guard-bash) にある。
ファイルの書き込みの判定は
[`internal/bashguard/inlineedit.go`](../../cmd/guard-bash/internal/bashguard/inlineedit.go) にある。
