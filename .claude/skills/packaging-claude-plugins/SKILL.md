---
name: packaging-claude-plugins
description: >-
  Claude Code の plugin を作るとき、marketplace として公開するとき、
  `~/.claude/skills/` の skill や agent を別リポジトリの plugin へ切り出すときに使う。
  plugin.json の `version` の付け方 (calver)、setup skill の同梱もここで決める。
  plugin の変数が置換されない、update のたびにビルドや symlink が作り直しになる、
  plugin の skill や agent を名前で呼べない・旧版に当たる、
  install 先のパスが安定しない、sandbox 内で plugin の install が失敗する、といった症状にも引く。
---

# packaging-claude-plugins

公式ドキュメントに書かれた仕様は要約とリンクに留め、本体には実機で確かめた挙動を置く。
記載の挙動は Claude Code 2.1.280 で、local directory marketplace から user scope へ install して確かめたもの。
Claude Code を更新して挙動が記載と食い違ったら、末尾の「挙動の再確認」で確かめ直す。

## 公式ドキュメントの要点

| ページ | 要点 |
| ---- | ---- |
| [plugins-reference](https://code.claude.com/docs/en/plugins-reference.md) | `.claude-plugin/plugin.json` のフィールド。skill は `skills/` が推奨で `commands/` は legacy |
| [plugin-marketplaces](https://code.claude.com/docs/en/plugin-marketplaces.md) | `.claude-plugin/marketplace.json` の書式と `source` の種類 |
| [discover-plugins](https://code.claude.com/docs/en/discover-plugins.md) | settings の `extraKnownMarketplaces` (`{autoUpdate, source: {source: github, repo}}`) と `enabledPlugins` (`"<plugin>@<marketplace>": true`) |
| [skills](https://code.claude.com/docs/en/skills.md) | SKILL.md の frontmatter と置換される変数 |
| [hooks](https://code.claude.com/docs/en/hooks.md) | plugin の `hooks/hooks.json`。Stop hook は matcher を持たない |

ドキュメントから読み落としやすい点が 2 つある。

- GitHub 由来の plugin は、`enabledPlugins` に書いただけでは新しい端末で自動 install されない。
  端末ごとに `claude plugin install` が要る。
- install 時に実行される lifecycle hook は無い。npx や Go バイナリのような外部依存は、
  README に前提として書くか、SessionStart hook で用意する。

## バージョン

新しく作る plugin は、最初の commit から `plugin.json` の `version` を calver で書く。

- 書式は maintaining-in-repo-plugins skill に従う (例 `2026.0926.0`)。
  この marketplace の `plugins/<name>/` に置く plugin は、変更する PR で手で上げる手順も同じ skill に従う。
- `version` は semver として検査されない。月日を 0 埋めした calver も `claude plugin validate --strict` を通る (2.1.283 で確認)。
- `version` を書くと、利用者はその値が変わるまで同じバージョンに留まる。配りたい変更を入れるたびに `version` を上げる。
- marketplace.json のエントリにも `version` を書けるが、plugin.json の値が優先される。plugin.json だけに書く。
- `version` を書かないと `claude plugin validate --strict` が警告で落ちる。

## 変数の置換

| 変数 | SKILL.md 本文 | agents/*.md 本文 |
| ---- | ---- | ---- |
| `${CLAUDE_PLUGIN_ROOT}` | 置換される | 置換される |
| `${CLAUDE_SKILL_DIR}` | 置換される | **置換されず字面のまま残る** |
| `${CLAUDE_PLUGIN_DATA}` | 置換される | (未確認) |
| `${user_config.KEY}` | 置換される。未設定なら `default` があっても字面のまま残る。`sensitive` の値はプレースホルダになる | (未確認) |

- agent から自 plugin の references を指すときは `${CLAUDE_PLUGIN_ROOT}/skills/<skill>/references/...` と書く。
- `${CLAUDE_PLUGIN_DATA}` の値は `~/.claude/plugins/data/<plugin>-<marketplace>/` (例 `github-ops-usadamasa`)。
- 置換は Claude が読むテキストに対して行われるだけで、Bash の環境変数としては export されない。
  本文に `"${CLAUDE_PLUGIN_ROOT}/scripts/foo.sh"` と書けば、実パスに置き換わって Claude に見える。
  一方で、Claude が組み立てた ad-hoc なコマンドの中で `$CLAUDE_PLUGIN_ROOT` を展開させても空になる。
- `${user_config.KEY}` は shell 形式の hook の `command` では参照できず、hook がエラーで起動しない。
  hook へは exec 形式の `args` で渡すか、hook の中で環境変数 `CLAUDE_PLUGIN_OPTION_<KEY>` を読む。

## 利用者の値を受ける

利用者ごとに違う値は、`plugin.json` の `userConfig` で口を宣言し、skill の本文は `${user_config.KEY}` で読む。
利用者の CLAUDE.md の見出しを名指しで読まない。口にするのは型のある値 (リポジトリ名、真偽値) だけにし、
判断の文 (どの課題をどこへ起票するか) は skill の本文に置く。

- 値は user settings の `pluginConfigs."<plugin>@<marketplace>".options` に書く。
  例は `pluginConfigs."github-ops@usadamasa".options.harness_repo`。project と local の settings の値は読まれない。
- skill は、字面の `${user_config.` が残っていることで未設定を見分け、利用者に値を聞く。
  `default` は置換に使われず、宣言の無いキーの参照も `claude plugin validate` は落とさない (2.1.332 で確認)。

## 名前解決

`Skill` と `Agent` で規則が違う。

| 呼び出し | bare 名 (`proofread`) | namespaced 名 (`<plugin>:proofread`) |
| ---- | ---- | ---- |
| `Skill` ツール | 解決する。ただし `~/.claude/skills/` を先に探す | 解決する |
| `Agent` ツールの `subagent_type` | **plugin の agent には解決しない** | 解決する |

- `Skill` の bare 名で呼び出せるのは、同じ plugin の skill、別 plugin の skill、`~/.claude/skills/` の user skill のどれか。
  同じ名前が複数あると `~/.claude/skills/` が勝つので、旧コピーが残っていると plugin 版ではなく旧版が読み込まれる。
- `Agent` の bare 名は plugin の agent を探さない。`Agent type 'proofreader' not found` で失敗し、
  同名の `~/.claude/agents/proofreader.md` があればそちらの旧版に当たる。
  plugin 内の skill から自 plugin の agent を dispatch するときは、常に `<plugin>:<agent>` と書く。
- `Skill` ツールはファイルパスを受け付けない。skill 内の `references/*.md` を読ませる手順は `Read` で書く。

## install 先

- `claude plugin install` は `~/.claude/plugins/cache/<marketplace>/<plugin>/<version>/` にコピーを作る。
  `<version>` は plugin.json の `version`、無ければ commit hash の先頭 12 桁。
- パスがバージョンごとに変わるので、他のツール (agy など) から symlink で参照する先には向かない。
  ghq の clone のような安定したパスを参照する。
- plugin が生成して update 後も使い続けるもの (ビルドしたバイナリ、`$HOME` 配下から symlink で張るファイル) は
  `${CLAUDE_PLUGIN_ROOT}` ではなく `${CLAUDE_PLUGIN_DATA}` に置く。`${CLAUDE_PLUGIN_ROOT}` は update のたびに
  別のディレクトリへ替わり、置いたものは作り直しになる。
  - 置き場のディレクトリは誰も作らない。書き込む側が `mkdir -p` する。
  - hook へは `hooks.json` の command で明示して渡す。
    書き方は `CLAUDE_PLUGIN_DATA="${CLAUDE_PLUGIN_DATA}" "${CLAUDE_PLUGIN_ROOT}/hooks/<hook>.sh"` の形。
    SKILL.md から script を呼ぶ手順でも、
    変数をこの書き方で明示して渡す (上の「変数の置換」のとおり export されないため)。
  - 実例: [japanese-writer#11](https://github.com/usadamasa/japanese-writer/pull/11)。この PR は writing-gate のバイナリと
    crit の prompt を `${CLAUDE_PLUGIN_DATA}` へ移し、SessionStart hook で入力が変わったときだけ作り直す。
- local directory marketplace (`claude plugin marketplace add <絶対パス>`) から install すると、cache にコピーを作る。
  ただし `${CLAUDE_PLUGIN_ROOT}` はソースディレクトリそのものを指す (cwd によらない)。
  ソースを編集すると install し直さずに反映されるので、開発中の動作確認はこの形で行う。
- ローカル install のコピーには `.gitignore` 対象の `tmp/` なども含まれる。GitHub 由来なら git の中身だけになる。

## ビルドの入口

ビルドが要る plugin は、plugin の root に `scripts/plugin-build.sh` を実行ビット付きで置く。
plugin をまとめて更新するスクリプトなどから、どの plugin のビルドも同じ名前で呼べるようにするため。
ビルドが要らない plugin には置かない。

- 引数は無い。cwd に依存せず、plugin の root は自分の置き場から求める。
- 呼ぶ側は、環境変数 `CLAUDE_PLUGIN_DATA` でその plugin の data ディレクトリの絶対パスを渡す。
- その plugin が要る成果物をすべて foreground でビルドし、終わってから戻る。
- 終了コードは、成果物がそろっていれば 0、1 つでもビルドできなければ非 0 (go が無い場合を含む)。
  失敗の理由は stderr に出す。

中身は既存のビルドスクリプトを呼ぶだけにする。SessionStart hook は、これまでどおりビルドスクリプトを直接呼ぶ。
hook のために失敗しても 0 で終わるフラグ (`--if-stale` など) は、入口からは付けない。

## リポジトリの構成

marketplace は [usadamasa/agents-marketplace](https://github.com/usadamasa/agents-marketplace) に集約する。
plugin は専用のリポジトリか、marketplace の `plugins/<name>/` に置く。
専用のリポジトリに marketplace.json は置かない。
`plugins/<name>/` の plugin は `"source": "./plugins/<name>"` で宣言する。
以下は専用リポジトリの構成。

```text
<plugin-repo>/
  .claude-plugin/
    plugin.json
  skills/<skill>/SKILL.md
  agents/<agent>.md
  scripts/plugin-build.sh   # ビルドが要る plugin だけ
```

- plugin 側は `claude plugin validate --strict <plugin-repo>` で plugin.json を検査する。
- marketplace 側は `.claude-plugin/marketplace.json` の `plugins` に
  `{"source": "github", "repo": "<owner>/<plugin-repo>"}` を足し、`claude plugin validate --strict .` を通す。
- install 名は `<plugin.json の name>@<marketplace.json の name>` の形になる。
  この marketplace の name が `usadamasa` なので、`<plugin>@usadamasa` と書く。

## setup skill を同梱する

plugin が外部コマンド・ビルド・利用者の設定への配線を前提にするなら、`skills/setup/` を同梱する。
README には前提の一覧と `/<plugin>:setup` への案内だけを残し、手順は書かない。

- 自動で済む準備は SessionStart hook で行う。setup skill には、その失敗時の受け皿と、
  利用者の同意が要る操作 (`$HOME` 配下への symlink、利用者の設定ファイルの編集) を持たせる。
- 構成・検査の順序・README から移す先は [references/setup-skill.md](references/setup-skill.md) を読む。

## user scope の skill を plugin へ切り出す

1. plugin 内の skill と agent からの呼び出しは、`Skill` と `Agent` のどちらも `<plugin>:<name>` で書く。
   bare 名のままだと、移行期の `~/.claude/` に残った旧版へ当たる。
2. agent 本文の `${CLAUDE_SKILL_DIR}` を `${CLAUDE_PLUGIN_ROOT}/skills/<skill>/...` へ書き換える。
3. `claude plugin validate --strict` を通し、local directory marketplace から install して動作を確かめる。
4. `~/.claude/skills/<name>` と `~/.claude/agents/<name>.md` の旧コピーを外す。
   構成管理リポジトリから symlink しているなら、リポジトリ側の実体も消す。

## sandbox との関係 (このハーネス固有)

- `claude plugin marketplace add` と `claude plugin install` は `~/.claude/plugins/` へ書き込む。
  そのため strict sandbox の Bash からは EPERM で失敗する。
  ユーザーに `! claude plugin install ...` の形で実行してもらう。
- `claude -p` での headless 実行も同じ理由で、ユーザーの `!` 経由になる。
- `claude plugin validate` は読み取りだけなので sandbox 内で通る。

## 挙動の再確認

「変数の置換」と「名前解決」の表が古くなっていないかを確かめる手順。

1. 使い捨ての plugin を作る。probe skill の SKILL.md 本文に、3 つの変数を字面のまま並べて
   「見えた値をそのまま出力する」と書く。probe agent の本文にも同じ変数を並べる。
2. caller skill を作り、次の 4 通りで呼ぶ手順を書く。probe skill を `Skill` で bare 名と `<plugin>:probe` で呼ぶ。
   probe agent を `Agent` で bare 名と `<plugin>:probe-agent` で呼ぶ。
3. `claude plugin validate --strict <dir>` を通す。
4. ユーザーに `! claude plugin marketplace add <dir の絶対パス>` と
   `! claude plugin install <plugin>@<marketplace>` を実行してもらう。
5. ユーザーに caller skill を呼ぶ prompt を `! claude -p "..."` で実行してもらい、置換された値と、
   各呼び出しが解決したかを読む。
6. 確かめ終えたら `claude plugin uninstall` と `claude plugin marketplace remove` で使い捨ての plugin を外す (これもユーザーの `!` 経由)。
