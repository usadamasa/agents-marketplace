---
name: building-slidev-decks
description: >-
  発表や説明のためのスライド (deck) を Slidev で作る・直すとき、スライドを PNG や PDF に書き出すときに使う。
  1 枚ものの図解は visuals:typst-infographic の担当。
---

# building-slidev-decks

Slidev (Markdown から作るスライド) で日本語の deck を作り、書き出した画像を自分で見て直すまでの規範。
Slidev の記法と CLI の一覧は持たない。[Slidev の docs](https://sli.dev/guide/) と `slidev <command> --help` で確かめる。

## deck を置く

deck ごとに 1 つのディレクトリを作り、`slides.md` と `package.json` を置く。
利用者が場所を言わなければ、作業ディレクトリの `tmp/slides/<deck 名>/` に置く。

`package.json` の依存は `@slidev/cli`、使う theme (`@slidev/theme-default` ほか)、`playwright-chromium` の 3 つ。
`playwright-chromium` は PNG と PDF の書き出しにだけ要る。

依存は `PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD=1 npm install` で入れる。この変数が無いと、`playwright-chromium` の postinstall が
Chromium を取りにいき、ネットワークを絞った sandbox の中では `npm install` ごと落ちる。

## headmatter を書く

`slides.md` の先頭の YAML に、次を置く。

```yaml
---
theme: default
title: 依存の更新を週次にまとめる
colorSchema: light
favicon: /favicon.png
fonts:
  provider: none
  sans: Noto Sans CJK JP, Hiragino Sans
  mono: Noto Sans Mono CJK JP, Menlo
htmlAttrs:
  lang: ja
---
```

- `fonts.provider: none` は、Google Fonts からの取得をやめて手元のフォントを使う指定になる。
  `sans` には、その端末にある和文フォントのうち bold を持つものを先に書く (`fc-list :lang=ja` で確かめる)。
  bold の無いフォントでは `**太字**` も見出しも太く見えない。bold を持つ和文フォントが 1 つも無い端末では、強調を太字でなく色で付ける
- `favicon` を書かないと、既定の画像を外の CDN から取りにいく。deck の `public/favicon.png` に置いた画像を指す。
  置く画像が無ければ、この行ごと消す (書き出した画像には影響しない)
- `colorSchema` は `light` か `dark` に固定する。`auto` のままだと、書き出しと利用者の画面で配色が変わる

## 1 枚に載せる量を決める

Slidev は、中身が 1 枚からあふれてもエラーを出さず、はみ出た分を切る。

次の数は default theme での目安で、theme を替えたら書き出して確かめ直す。

- 1 枚に 1 つの主張を置き、見出しにその主張を書く。表紙の `#` は全角 14 字まで、各枚の `##` は全角 25 字まで。
  長い見出しは語の途中で折れる
- 箇条書きは 1 枚に 10 行まで、1 行は全角 40 字まで
- コードは 1 枚に 20 行まで。それより長ければ、見せたい所だけを抜く
- Mermaid の図は 1 枚に 1 つ。大きさは ` ```mermaid {scale: 0.7} ` の `scale` で決める。右端か下端で切れたら、
  ノードを減らすか `scale` を下げる。図の中の字が本文より小さければ `scale` を上げる。
  図の中の字は `fonts.sans` に従わず、Mermaid 自身のフォントで出る。図の記法は visuals:writing-mermaid skill に従う
- 下半分が空く枚は、2 枚を 1 枚にまとめるか、`layout: two-cols-header` (見出しは全幅、その下が 2 列) で図か表を横に置く

## 書き出して確かめる

```sh
npx slidev export --format png --output png
```

`png/` に 1 枚ずつ画像が出る。**最後に書き出した版の PNG を全部 Read で見てから、できたと報告する。**
途中の版で見た枚も、その後に `slides.md` を変えたなら見直す。見るのは次の点。

- 文字や図が、右端と下端で切れていない
- 見出しが語の途中で折れていない
- 和文が □ や明朝体に化けておらず、強調した語がほかの語と見分けられる
- 図の中の文字が、本文の文字より極端に小さくない

直したら書き出し直して、変えた枚をもう一度見る。見られなかった枚があれば、どの枚かを報告に書く。

## 書き出しの形を選ぶ

| 欲しいもの | コマンド | browser |
| ---- | ---- | ---- |
| 1 枚ずつの PNG | `slidev export --format png --output <dir>` | 要る |
| PDF | `slidev export --output <file>.pdf` | 要る |
| クリックごとの段階を 1 枚ずつ | 上のどちらかに `--with-clicks` | 要る |
| ブラウザで開いて発表する静的サイト | `slidev build` (`dist/` に出る) | 要らない |

書き出しは、`playwright-chromium` が探す版の Chromium を起動する。次のときは `--executable-path <Chromium の実行ファイル>` で、
手元にある Chromium を指す。

- `Executable doesn't exist at ...` で落ちる (手元の Chromium と `playwright-chromium` の版が合っていない)
- 動画などで、同梱の Chromium に無いコーデックが要る

`slidev export` は、手元に立てたサーバーの port で listen し、そこへ Chromium をつなぐ。Chromium に起動の引数は渡せない。
sandbox の中では、listen が止められて `GetPortError: Unable to find a random port on any host` で落ちるか、
Chromium が起動せずに落ちる。そのときは `slidev export` だけを sandbox の外で動かす。`slidev build` は sandbox の中で通る。
外で動かせなければ `slidev build` までを行い、画像では確かめていないことを報告に書く。
