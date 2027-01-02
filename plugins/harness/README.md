# harness

Claude Code のハーネス自体を運用する skill と hook をまとめた plugin。
ハーネスは、skill・hook・settings など、Claude Code の動きを決める周りの仕組みを指す。

| skill | 中身 |
| --- | --- |
| writing-skills | skill の書き方と、配布する前のテスト |
| auditing-token-usage | 過去のセッションを横断した token の浪費の監査 |
| auditing-component-usage | skill・slash command・agent・MCP server の利用回数から、外す候補の plugin と skill を選ぶ |
| sandbox-troubleshooting | strict sandbox で Bash が想定外に失敗したときの診断 |
| guard-bash | guard-bash が git・gh と Bash からのファイルの書き込みを deny / ask にした理由と、通る書き方 |
| dream | 記憶階層 (CLAUDE.md、auto memory、skill) を横断して重複・矛盾・陳腐化を除く consolidation |

| hook | イベント | 中身 |
| --- | --- | --- |
| guard-home-dir | PreToolUse (Read・Edit・Write・Glob・Grep・NotebookEdit・Bash) | ホーム配下の許していない置き場へのアクセスを deny する |
| guard-bash | PreToolUse (Bash) | Bash のコマンドを構文解析し、破壊的な操作と、sandbox の外で動くはずのコマンドが sandbox 内に落ちる形を deny / ask にする |
| guard-optin-env.sh | PreToolUse (Write・Edit・Bash) | gh の書き込みの opt-in キーをプロジェクトの settings へ書く操作を deny する |
| build-guards.sh・build-analyze-tokens.sh・build-dream.sh | SessionStart | Go のバイナリを、ソースが変わったときだけ用意する (Release から取るか、ビルドする) |
| dream-harvest.sh | Stop | dream の収集 (`dream harvest --incremental --detach`) を裏で起こす。バイナリが無ければ何もしない |

取り込んだ skill と移植したコードの出典は [NOTICE.md](NOTICE.md) にある。

```text
claude plugin install harness@usadamasa
```

## 前提

Go・jq・git が要る。guard-bash・guard-home-dir・analyze-tokens・dream は、SessionStart hook が
`~/.claude/plugins/data/harness-usadamasa/bin/` へ用意する。

hook はまず、plugin の版の GitHub Release (タグは `harness-<版>`) からビルド済みのバイナリを取る。
取った物は、plugin と一緒に配る `release-binaries.sha256` と sha256 が合うときだけ使う。
取れないとき、合わないとき、配っていない OS と CPU の組み合わせのときは、手元の Go でビルドする。
Release を使えなかった理由は、ビルドの log (`build-guards.log`、`build-analyze-tokens.log`、`build-dream.log`) に残る。

## guard が止めるとき

- guard の PreToolUse hook は、失敗したらツール呼び出しを止める (`onFailure: "block"`、Claude Code v2.1.295 以降で効く)。
  hook が 10 秒の timeout を超えたときも止まる
- guard-bash と guard-home-dir のバイナリが無い間は、対象のツール呼び出しがすべて deny される。
  deny の文言が、ビルドの log の場所と、ビルドし直す手順を示す

## 利用者の設定

### guard-home-dir の許す置き場

guard-home-dir は、ホーム配下のうち、cwd・`~/.claude`・次の YAML に書いたディレクトリだけを許す。

置き場: `${XDG_CONFIG_HOME:-$HOME/.config}/claude-harness/guard-home-dir.yaml`
(`XDG_CONFIG_HOME` が絶対パスでなければ `$HOME/.config` を使う)

```yaml
allowed_home_directories:
  - src
  - workspace
```

- Bash で見るのは次の 3 つ。`bash -c`・`eval`・`timeout` などのラッパーの中も読む
  - 走査 (`find` `du` `tree` `ls -R`) の対象
  - 中身を読むコマンド (`cat` `head` `rg` `jq` など。一覧は `cmd/guard-home-dir/readscan.go` の `readCommands`) の引数と、
    入力のリダイレクト元
  - ファイルを書く・消す・移すコマンド (`cp` `mv` `ln` `install` `rsync` `touch` `mkdir` `rm` `chmod` `tee` `dd` など。
    一覧は `cmd/guard-home-dir/writescan.go` の `fileOpCommands`) の引数と、出力のリダイレクト先。
    `cp` の持ち出し元のように、読むだけの引数も置き場の判定に渡す
- Bash で見ないのは、一覧 (`ls -l`) と実行、`cd` した先からの相対パス、変数に入れたパス、
  スクリプト言語 (`python3 -c` など) や `xargs` を経た読み書き、上の一覧に無いコマンド (`tar` `curl -o` `git` など)。
  字面の判定では塞げないので、塞ぐなら sandbox の `denyRead` と `allowWrite` で受ける
- guard-bash が Bash からの書き込み先として許す `~/tmp/` も、この YAML に `tmp` が無ければ deny になる
- 値はホームからの相対パス。cwd と `~/.claude` は書かなくても許す
- 次の値が 1 つでもあると、YAML 全体を読めないものとして扱う: `/` か `~` で始まる値・`..` を含む値・空の値・
  ホームそのものを指す値 (`.`)。`allowed_home_directories` が無いとき、知らないキー、一覧でない値も同じ
- 規則は [JSON Schema](schemas/guard-home-dir.schema.json) にもある。YAML の先頭に
  `# yaml-language-server: $schema=https://raw.githubusercontent.com/usadamasa/agents-marketplace/main/plugins/harness/schemas/guard-home-dir.schema.json`
  を書くと、対応するエディタが書いた時点で検査する
- YAML が無い・読めないときは、cwd と `~/.claude` だけを許す。deny の文言が YAML の置き場と書き方を示す
- YAML はユーザーが手で編集する。YAML のあるディレクトリへの Write・Edit・NotebookEdit と、
  Bash のファイル操作 (上の書く・消す・移すコマンドの宛先と、出力のリダイレクト先) は、YAML の中身によらず deny する

### dream の規約と state

dream は、PII の規則や skill の置き場のような利用者固有の値を、規約のファイルから受け取る。
規約のファイルのパスは、次の YAML の `policy` に並べる。YAML が無ければ規約なしで動く。

置き場: `${XDG_CONFIG_HOME:-$HOME/.config}/claude-harness/dream.yaml`
(`XDG_CONFIG_HOME` が絶対パスでなければ `$HOME/.config` を使う)

```yaml
policy:
  - ~/notes/dream-policy.json
```

- 規約のファイルの形と、読めないときの挙動は [dream skill の policy.md](skills/dream/references/policy.md) にある
- この YAML は guard-home-dir.yaml と同じディレクトリにあるので、Claude Code からは書き換えられない。ユーザーが手で編集する
- dream の state (収集の記録、候補、Stop hook のログ) は `${XDG_STATE_HOME:-$HOME/.local/state}/claude-harness/dream/` に置く。
  中身と、消す主体は [cli.md の「state の置き場」](skills/dream/references/cli.md#state-の置き場) にある

### sandbox

analyze-tokens に sandbox の設定は要らない。
読むのは `~/.claude/projects` の transcript だけで、書き込みとネットワークへの接続をしない。

dream は、`forget` だけを sandbox の外で動かす (`~/.claude/projects` の auto memory を消すため)。
settings に足す行は [dream skill の forget-sandbox.md](skills/dream/references/forget-sandbox.md) にある。
ほかのサブコマンドは sandbox の中で動く。ただし state の置き場 (`~/.local/state/claude-harness`) へ書くので、
sandbox の `allowWrite` にその置き場が要る。Stop hook が起こす `harvest` は sandbox の外で動く。

## 保守

dream の収集 (harvest) が並行に走るときの性質は、[models/harvest](models/harvest/README.md) の TLA+ のモデルが持つ。

guard-bash の照合外れの deny は、`scripts/sandboxexcluded-denies.sh` が transcript から週ごとに数える。
使いどころは
[sandbox-troubleshooting の maintenance.md](skills/sandbox-troubleshooting/references/maintenance.md) にある。
