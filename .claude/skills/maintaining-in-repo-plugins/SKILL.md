---
name: maintaining-in-repo-plugins
description: >-
  この marketplace の `plugins/<name>/` に置いた plugin を変えるとき、
  skill を `plugins/<name>/skills/` へ移すとき、plugin を足す・消すときに使う。
---

# maintaining-in-repo-plugins

このリポジトリ内の plugin (`marketplace.json` の `source` が `./plugins/<name>`) を変える PR の手順。
外部リポジトリの plugin と、plugin 一般の作り方 (変数の置換、名前解決) は packaging-claude-plugins skill の担当。

## version を毎回上げる

`plugins/<name>/` 配下を 1 文字でも変えた PR では、その plugin の `plugin.json` の `version` を同じ PR で上げる。
`version` が変わらないと、`claude plugin update` と自動更新のどちらでも、install 済みのコピーは置き換わらない。
skill の本文・references・scripts・`plugin.json` の description のどれを変えても同じ。

- 形式は calver の `YYYY.0M0D.MICRO`。月日は 0 埋めし、MICRO は 0 埋めしない (例 `2026.1115.0`)。
- 今の値の日付が今日より前なら、今日の日付の `.0` にする。今日の日付なら MICRO を 1 足す。
- 上げるのは変えた plugin だけ。変えていない plugin の `version` は触らない。
- `marketplace.json` のエントリには `version` を書かない (`plugin.json` の値が優先され、食い違うと validate が落ちる)。

## Go を変えたら sha256 を更新する

Go を同梱する plugin (`plugins/<name>/go.mod` がある) は、ビルド済みのバイナリを plugin の版ごとの GitHub Release
(タグは `<name>-<版>`) から配る。main へ入ると `release.yaml` が、まだ Release の無い版に作って載せる。
利用者の手元の `build-*.sh` は、Release から取った物を `plugins/<name>/release-binaries.sha256` と照合し、
合うときだけ使う (`scripts/fetch-release-bin.sh`)。合わなければ今までどおり go でビルドする。

- plugin の Go のソース、埋め込むファイル、`go.mod`、`go.sum` を変えたら、同じ PR で次を実行して
  `release-binaries.sha256` を更新する。CI の go-test が同じ物を作り直して突き合わせ、合わなければ落ちる。

  ```sh
  scripts/release-checksums.sh <name>
  ```

- `cmd/` にコマンドを足したら、同じスクリプトが載せる物に加える。`build-*.sh` から
  `fetch-release-bin.sh <コマンド> <置き先>` を呼ぶ。
- `scripts/fetch-release-bin.sh` は Go を同梱する plugin の間で同じ内容にする (`tests/fetch-release-bin.bats` が見る)。
- version を上げずに Go を変えると、その版の Release は古いバイナリのままになる。手元では sha256 が合わず、go のビルドに戻る。

## skill を移すとき

1. 中身を公開してよいか確かめる。このリポジトリは公開されている。
   仕事用の skill (勤務先のサービス名・社内の手順・社内 URL を含むもの) は移さず、agents-config の
   private marketplace に残す。個人の情報 (1Password の vault や item の名前、メールアドレス、端末のパス) は
   一般化してから移す。
2. `plugins/<name>/skills/<skill>/` に置く。`~/.claude/skills/<skill>` を直書きしたパスは `${CLAUDE_SKILL_DIR}` へ替える。
3. 同じ plugin の skill や agent を呼ぶ箇所は `<plugin>:<name>` で書く。bare 名で呼ぶと、plugin の外に同名の skill が無ければ
   plugin 側に当たるが、plugin の外に同名の skill があるとそちらに当たる (project の skill で確認)。
4. plugin の skill は、他の plugin を前提にせず、特定の環境にしか無い hook も前提にしない。
   前提にしていた中身が要るなら、1〜2 行で本文に持たせる。
5. 上の「version を毎回上げる」に従って `version` を上げる。
6. 移した元 (agents-config) の参照の書き換えと旧コピーの削除は、agents-config 側の PR で行う。

## plugin を足すとき

1. `plugins/<name>/.claude-plugin/plugin.json` を置く。`name`・`version` (今日の `YYYY.0M0D.0`)・`description`・
   `author`・`repository`・`license` を書く。`version` が無いと `validate --strict` が落ちる。
2. `.claude-plugin/marketplace.json` の `plugins` に `{"name", "source": "./plugins/<name>", "description", "category"}` を足す。
3. README の「plugin 一覧」の表に行を足す。置き場の列は `[plugins/<name>](plugins/<name>)` にする。
4. 名前が他の marketplace の plugin と重ならないか確かめる (`github` は公式 marketplace に同名がある)。
   同名の plugin を両方有効にすると、skill の `<plugin>:` 名前空間がぶつかる。
5. CLAUDE.md の area の表に `area: <name>` の行を足す。ラベルの作り方は github-ops:labeling-github-issues に従い、
   宣言を足して apply する作業は gh-manage を cwd にした peer へ依頼する (agents-daemon:peer-sessions)。
6. PR には種類 `enhancement` と `area: <name>` を付ける。apply の前に PR を作ったら、ラベルができてから
   `gh pr edit --add-label` で足す。

## plugin を消すとき

1. `plugins/<name>/` をディレクトリごと消す。
2. `.claude-plugin/marketplace.json` の `plugins` からその項目を消す。
3. README の「plugin 一覧」の表からその行を消す。
4. ほかに plugin 名を名指す所を `rg -n --hidden -g '!.git' -w '<name>'` で探して消す。
   workflow の分岐は直さなくてよい (対象の決め方は `validate.yml` の `changes` ジョブのコメントにある)。
   workflow のコメントやほかの plugin の skill に残った名指しも、この検索で拾う。
5. PR 本文に、install していた利用者がマージ後に実行する `claude plugin uninstall <name>@usadamasa` を書く。
6. CLAUDE.md の area の表から `area: <name>` の行を外し、表の下の「廃止した plugin」へ名前を足す。
   ラベルの扱いは github-ops:labeling-github-issues に従い、宣言から外す作業は gh-manage を cwd にした peer へ
   依頼する (agents-daemon:peer-sessions)。
7. PR には種類 `refactor` と `area: marketplace` を付ける。消す plugin の area は付けない。

## 検査

PR を出す前に両方を通す。

```sh
claude plugin validate --strict .
./scripts/validate-plugins.sh
```

- 1 つ目は marketplace.json と、そこから辿れる plugin.json を検査する。`source` のディレクトリが無くても通る。
- 2 つ目は相対パスの `source` を 1 つずつ `validate --strict` にかけ、ディレクトリが無ければ落ちる。
  SKILL.md の `${user_config.<key>}` と `userConfig` の宣言の食い違いでも落ちる。
  説明のための例は、キーを `KEY` と書けば検査の対象から外れる。
- `ICON_MISSING` の警告は結果に影響しない。
- `version` を上げ忘れても検査は落ちない。差分に `plugins/<name>/` があるなら、その `plugin.json` の差分も
  あるかを自分で見る。
