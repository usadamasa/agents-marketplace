---
name: labeling-github-issues
description: >-
  自分の GitHub リポジトリで issue と PR にラベル (種類、機能の area、優先度、epic、保守の担当) を付ける・付け直すとき、
  リポジトリにラベル運用を新しく入れるとき、release note の分類がおかしいときに使う。
  起票先の判断は github-ops:filing-issues の担当。
---

# labeling-github-issues

issue と PR を次の軸のラベルで分け、PR のラベルから release note の category を作る。

| 軸 | ラベル | 付け方 |
| ---- | ---- | ---- |
| 種類 | `bug` `enhancement` `documentation` `refactor` `investigation` | issue に 1 つ |
| 機能 | `area: <機能>` | 1 つ以上。廃止した機能の issue には付けない |
| 優先度 | `priority: high` `priority: medium` `priority: low` | 利用者が付ける |
| epic | `epic` | sub-issue を束ねる親 issue に付ける |
| 担当 | `ktlo` | 保守 (keep the lights on) へ回す issue に付ける |

ラベルを作る経路は「ラベル運用を入れる」の手順 2 で決め、付ける判断と PR への写し方をこの skill が持つ。

適用するのは利用者が自分で運用するリポジトリに限る。
業務や organization のリポジトリには当てはめず、その repo の決めごとに従う。

## repo 固有の決めごとを読む

area の表と廃止した機能の列挙は repo ごとに違う。repo の `.claude/skills/*/SKILL.md`、`AGENTS.md`、
`CLAUDE.md`、`.claude/CLAUDE.md` のどれかに area の表があれば、それに従う。
無ければ「ラベル運用を入れる」の手順 1 で決める。

```sh
git grep -l 'area: ' -- AGENTS.md CLAUDE.md .claude/CLAUDE.md '.claude/skills/*/SKILL.md'
```

何も出なければ (exit 1) area の表はまだ無い。

## issue にラベルを付ける

### 1. ラベルの足りない issue を出す

```sh
gh issue list --state all --limit 1000 --json number,state,title,labels --jq '.[] | select(([.labels[].name | select(test("^(bug|enhancement|documentation|refactor|investigation)$"))] | length) == 0 or ([.labels[].name | select(startswith("area: "))] | length) == 0) | "\(.number)\t\(.state)\t\([.labels[].name] | join(","))\t\(.title)"'
```

area が無い closed issue のうち、廃止した機能のものはそのままでよい。題で決めきれない issue は
`gh issue view <番号>` で本文を読む。

### 2. 種類を決める

| ラベル | 当てる issue |
| ---- | ---- |
| `bug` | 今ある振る舞いが期待と違う。誤検知、取り違え、落ちる、競合 |
| `enhancement` | 新しい機能か、使い勝手と性能の改善 (結果は同じで、呼び出しや待ちを減らすものを含む) |
| `refactor` | 振る舞いを変えない整理。パッケージ構成、重複の除去、lint の違反、廃止した機能の撤去 |
| `documentation` | docs、skill、AGENTS.md、CLAUDE.md だけを変える |
| `investigation` | 結論を issue のコメントに残して閉じ、実装は別の issue に切るもの。検討、triage、前提の裏取り |

### 3. area を決める

repo 固有の area の表から選ぶ。複数の機能に掛かる issue には当たる area をすべて付ける。
見た目が変わっても機能が続いているなら同じ area に入れる。

- 廃止した機能の issue が open で残っていたら、area を付けずに close の候補として利用者に知らせる
- 今ある機能で当たる行が無いときは、近い area を付けて、area を足すかを利用者に確かめる

### 4. 保守へ回すかを決める

`ktlo` は種類・area と別の軸で、付いた issue は保守の担当が受け持つ。種類と area を付けた上で、次に当たる issue へ足す。

| 当てる issue | 例 |
| ---- | ---- |
| 壊れた所の修理 | 直し方に方針の判断が要らない bug |
| 追従 | 外部ツール・依存・端末の更新に合わせる |
| 片付け | lint の整備、文書の追記、構成の整理 |

- 新しい機能や仕組みを足す issue、方針の決定が要る issue、計測と検討の issue には付けない
- 進行中の作業の続きにあたる issue は、その作業の担当に残して付けない
- 迷う issue は付けず、理由を添えて利用者に確かめる
- `gh label list` に `ktlo` が無い repo では付けない (作る経路は「ラベル運用を入れる」の手順 2)

保守の担当は、受け持つ issue をラベルで拾う。

```sh
gh issue list --label ktlo
```

### 5. ラベルを付ける

issue ごとではなく、ラベルごとに番号をまとめて付ける。実行するコマンドがラベルの数で済む。

```sh
gh issue edit 392 393 395 --add-label "area: statusline"
```

### 6. epic を組む

親とする issue に `epic` を付け、子を sub-issue でつなぐ。

```sh
gh issue edit 88 --add-label epic
gh issue edit 88 --add-sub-issue 90,91
```

親の issue を新しく起票するのは、利用者が指示したときだけにする。close した epic に open の子が残っているときは、
付け替え先の候補を添えて利用者に知らせる。

### 7. 確かめる

手順 1 のコマンドをもう一度実行する。close の候補として知らせたものを除き、open の issue が出ないことを見る。

## PR にラベルを付ける

PR の本文に、閉じる issue を `Closes #N` で 1 行ずつ書く。
PR のラベル同期の workflow (「ラベル運用を入れる」の手順 5) が入っている repo では、
PR の open・edit・push のたびに issue の種類と area が PR へ足される。epic・priority・`ktlo` は写らない。

issue を閉じない PR は、作るときに種類と area を付ける。

```sh
gh pr create --draft --label refactor --label "area: dev" ...
```

作った後に足すなら `gh pr edit <番号> --add-label ...` を使う。

tagpr の Release PR の本文で「Other」に入った PR は種類が付いていないので、`gh pr edit` で足す。
Release PR の本文は次に main へ push されたときに作り直され、GitHub Release の note は tag を付けるときに作られる。
足したラベルはそのどちらかで反映されるので、Release PR の本文を手で直さなくてよい。

## ラベル運用を入れる

### 1. area を決める

README の役割の節か、実装の単位 (パッケージ、サブコマンド、plugin の skill) から機能を拾い、1 機能 1 area にする。
CI・lint・テスト・保守用の docs は `area: dev` にまとめる。
README と実装のどちらにも残っていない機能は廃止した機能として扱い、area を作らない。
area の表は「area」と「含むもの」の列で作り、案を利用者に見せて合意を取る。

決めた area の表と廃止した機能の列挙は、repo の `AGENTS.md`、`CLAUDE.md`、`.claude/CLAUDE.md`、
`.claude/skills/<name>/SKILL.md` のどれかに置く。
指示ファイルを `AGENTS.md`・`CLAUDE.md`・`.claude/CLAUDE.md` のうち 1 つだけ持つ repo では、その 1 つに置く。
この skill の「issue にラベルを付ける」の手順 3 が、そこを読む。

### 2. ラベルを宣言する

ラベルを作る経路は 1 つにする。利用者がラベルを宣言的に管理するツール (リポジトリ設定を YAML で配るものなど) を
使っているかは、github-ops の plugin の設定に入れた値で決まる。

- ラベルを宣言的に管理する: `${user_config.labels_declarative}`

値で経路を分ける。

- `false` なら `gh label create` で作る
- `true` なら `gh label create` で作らない。足すラベルの名前・色・description を示し、
  宣言を持つリポジトリで直して apply するよう利用者に案内する
- どちらでもなければ未設定。利用者に確かめ、github-ops の README の「利用者の設定」節にある入れ方を案内する

どちらの経路でも、ラベルの置き分けと見た目は次のようにそろえる。

- 種類・優先度・`epic`・`ktlo` と `duplicate` `wontfix` は全 repo で共通にする。宣言的に管理するなら、共通の設定に置いて全 repo へ配る
- repo ごとに置くのは `area:` のラベルと、ツールが付けるラベル (`dependencies` `tagpr` など)
- `area:` の色は揃え、description は area の表の「含むもの」を 1 句にする

```sh
gh label create "area: statusline" --color 1d76db --description "statusline の描画と state file への集約"
```

### 3. 使われていない既定ラベルを整理する

GitHub が repo 作成時に入れる既定ラベルのうち、共通のラベルに入れていないものを見る
(`good first issue` `help wanted` `invalid` `question`)。そのうち、付いている issue と PR が無いものを出す。

```sh
gh issue list --state all --label invalid --limit 1 --json number
gh pr list --state all --label invalid --limit 1 --json number
```

消すかどうかを利用者に確かめ、消すと決まったら `gh label delete` を実行する。消すと付いていた issue と PR からも外れる。

### 4. 過去の issue に付ける

手順 2 のラベルが repo にできてから、「issue にラベルを付ける」の手順を、closed の issue も含めて回す。
release note は過去の PR に遡らないが、
area ごとの issue の検索と、廃止した機能の issue を拾うのに closed の issue も使う。

### 5. PR と release note へ写す

次を repo に置く。

| 置き場 | 中身 |
| ---- | ---- |
| `.github/workflows/pr-labels.yaml` | PR の open・edit・push で、閉じる issue の種類と `area:` のラベルを PR へ足す workflow |
| `.github/release.yml` | `${CLAUDE_SKILL_DIR}/release.yml` の写し。Dependencies の labels を dependabot が付けるラベルに揃える |

ラベル同期の workflow は、PR の closing issue を引いてラベルを足すだけにし、PR に手で付けたラベルを消さない。
fork と dependabot の PR は token に書き込み権限が無いので対象から外す。
複数の repo で同じ workflow を使うなら、1 つの repo に reusable workflow として置き、各 repo からは `uses:` で呼ぶ。
呼び出し側の雛形は、次のコマンドで出るリポジトリのうち、`.github/workflows/` でラベル同期の workflow を
`uses:` しているものから写す。呼び方はその `uses:` の参照先の README に従う。

```sh
gh repo list ${user_config.shared_ci_owner} --topic ${user_config.shared_ci_topic}
```

コマンドの owner か topic が値に置き換わっていなければ未設定。利用者に確かめ、
github-ops の README の「利用者の設定」節にある入れ方を案内する。
`release.yml` は GitHub Release の自動生成 note が読む。tagpr を使う repo では Release PR の本文にも効く。

### 6. PR の決めごとを repo に書く

repo の `AGENTS.md` (無ければ `CLAUDE.md` か `.claude/CLAUDE.md` のある方) に次の行を置く。

```markdown
- 本文に、閉じる issue を `Closes #N` で 1 行ずつ書く。pr-labels workflow が issue の種類と area のラベルを PR へ写す。
- issue を閉じない PR は、`gh pr create --label` で種類と area のラベルを付けて作る。選び方は `github-ops:labeling-github-issues` skill。
```

## 機能を足す・廃止する

機能を足したら、`area:` のラベルを「ラベル運用を入れる」の手順 2 の経路で作り、repo 側の area の表に行を足す。

機能を廃止したら、repo 側の表から行を外して廃止した機能の列挙へ足す。ラベルの宣言から外すかと、
ラベルを消すかは利用者に確かめる (消すと closed issue からも外れる)。

## APPENDIX: なぜこの運用にするか

優先度はいつ着手するかの判断で、題と本文からは決まらないので利用者に残す。

保守へ回す issue を種類や area で表すと、1 つの issue に種類が 2 つ付くか、機能の検索から外れる。
担当は別の軸のラベルにして、種類と area をそのまま残す。

release note の category は PR のラベルで決まり、issue のラベルは見ない。PR ごとに手で付けると漏れるので、
closing issue から写す。

ラベルを `gh label create` と宣言的な管理ツールの両方で作ると、色と説明の正がどちらか分からなくなり、
ツールの plan に差分が出続ける。作る経路を 1 つにする。
