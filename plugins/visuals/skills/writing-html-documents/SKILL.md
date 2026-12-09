---
name: writing-html-documents
description: >-
  計画・手順・依存・判断を説明する HTML のドキュメントを、visual-explainer の kit で 1 枚書くときに使う。
  スライド、動画、Mermaid の図だけを書く場面は対象外。
---

# writing-html-documents

visual-explainer の kit で書く 1 枚の HTML ドキュメントの、ページの組み立てと図の描き方の規範。

**前提:** visual-explainer:visual-explainer skill を使う (必須)。
skill の一覧に無ければ、visual-explainer plugin が入っていないことを利用者に伝えて止める。
kit の読み込み (`<link rel="stylesheet" href="kit.css" data-ve-kit>`)、register の選び方、
`<name>.src.html` から `<name>.html` への描画は、その skill の手順に従う。
この skill は、その上にページ固有の CSS と組み立てを重ねる。

## ページを組み立てる

`<main>` の中を次の順に並べる。1 と 2 はどのページにも置き、3 以降は中身があるときだけ置く。

1. `<header>`: `eyebrow` に題材、`<h1>` に結論を 1 文、`lead` に補足を 1〜2 文、`meta` に日付と本文の所在
2. 主役の図: `<figure id="deps">` に図を 1 枚と、`figcaption` と、要るなら HTML の凡例
3. 場合ごとの小さな図 (small multiples): 場合によって行うことが変わるときに、場合ごとに `case` を並べる
4. 判断の表: 決めることが残っているときに、`ve-table` の `<table>` に ID・問い・推奨を並べ、推奨に status chip (`chip ok` ほか) を付ける
5. 出典: 根拠にしたファイルや文書があるときに、`<section class="sources">` に並べる

h1 は、読み手が図を見る前に知るべき結論を書く。「〜の段取り」のような題名にしない。
全角 40 字前後に収め、1 行で読める長さにする。

## 文字の大きさと折り返しを整える

kit の既定の h1 は大きく (最大 4rem)、幅が 16ch で折れる。lead と段落は 65ch で折れ、日本語では 1 行が約 32 字になる。
ページ固有の CSS に次を置く。

```css
:root{--t-h1:2rem;--t-h2:1.375rem;--t-lead:1.0625rem}
h1{max-width:none;white-space:nowrap}
.lead,.meta,section>p,figcaption{max-width:120ch}
.lead b,code{white-space:nowrap}
```

識別子 (`code` と、lead の中で太字にした語) は途中で折らない。

## 主役の図を描く

図の形は、伝えたい内容で選ぶ。形ごとの描き方は visual-explainer:visual-explainer skill の references に従う。
どの形でも、次の 2 つは揃える。

- 図は本文の幅からはみ出させて、画面幅の 96% (最大 1900px) まで広げる。SVG は枠の幅に合わせて縮め、横スクロールを出さない
- 箱に入る日本語のラベルが、箱からはみ出さない幅にする

### 担い手や場所をまたぐ依存と手順を描くとき

横のレーンと箱と矢印で描く。

- レーンは担当か場所ごとに 1 本にし、色はレーンに持たせる。箱の枠線はレーンの色を継ぐ
- 箱の形で担い手を分ける: 角の四角、丸い四角 (`rx="20"`)、六角形、破線 (待ち)、点線 (変えないもの)
- 矢印には動詞か受け渡すもののラベルを付ける (「答え」「上げた」「合否」)。要の経路は `is-hot`、非同期の待ちは `is-async`
- 箱は幅 210、高さ 56、列の間隔 240 にする。幅 170 では日本語のラベルが箱からはみ出す
- 箱の中は 2 行まで: 1 行目に何をするか、2 行目 (`class="sub"`) に誰がどこで
- 凡例は図の下に HTML で置く。レーンの色と箱の形を 1 項目ずつ並べる

viewBox の幅は 1900 にする。`#deps` の 3 行は、レーンの図に限らず主役の図で使う。

```css
.a-dev{--c:oklch(0.58 0.13 250)}
.a-ops{--c:oklch(0.62 0.13 70)}
.a-none{--c:var(--text-dim)}
.lane{fill:color-mix(in oklch,var(--c) 9%,transparent);stroke:none}
.lane-t{fill:var(--c);font:600 12px var(--mono);text-anchor:start}
.ve-n[class*="a-"] .sh{stroke:var(--c);stroke-width:1.75}
.ve-n.a-none .sh{stroke:var(--text-dim);stroke-dasharray:2 3;fill:none}
.ve-n.wait .sh{stroke-dasharray:6 4}
#deps{width:min(96vw,1900px);position:relative;left:50%;margin-left:calc(min(96vw,1900px) / -2)}
#deps .frame{overflow:visible}
#deps .frame svg{width:100%;min-width:0;height:auto}
.legend{display:grid;grid-template-columns:repeat(auto-fill,minmax(260px,1fr));gap:var(--s-2) var(--s-5);margin-top:var(--s-4)}
.legend div{display:flex;align-items:center;gap:var(--s-2);font-size:var(--t-small)}
.sw{fill:color-mix(in oklch,var(--c) 18%,transparent);stroke:var(--c);stroke-width:1.5}
.shp{fill:none;stroke:var(--text);stroke-width:1.5}
```

```html
<g class="a-dev"><rect class="lane" x="0" y="110" width="1900" height="80"/><text class="lane-t" x="12" y="130">開発</text></g>
<path class="ve-e" d="M330 178 V302"/><text class="ve-el r" x="338" y="240">設定</text>
<g class="ve-n a-dev"><rect class="sh" x="225" y="122" width="210" height="56"/><text x="330" y="146">ビルド設定を書く</text><text class="sub" x="330" y="164">エージェント · write</text></g>
```

凡例の 1 項目は、小さな SVG の見本と文字を並べる。

```html
<div class="legend" aria-label="凡例">
<div class="a-dev"><svg width="28" height="16" viewBox="0 0 28 16" aria-hidden="true"><rect class="sw" x="1" y="1" width="26" height="14"/></svg>開発</div>
<div><svg width="28" height="16" viewBox="0 0 28 16" aria-hidden="true"><rect class="shp" x="1" y="1" width="26" height="14" rx="7"/></svg>丸い四角: 人の手作業と判断</div>
</div>
```

## 場合ごとの小さな図を組む

場合によって行うことが変わるときだけ組む。文字の入る小さな箱は SVG で描かず、HTML の grid で組む。kit の `ve-mini` の SVG では `ve-tag` の文字が箱の中央に揃わず、
日本語のラベルが箱からはみ出す。

```css
.ops{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:var(--s-2);list-style:none;padding:0;margin:var(--s-3) 0}
.ops li{border:1.5px solid var(--border-bright);border-radius:var(--r-1);padding:var(--s-2) var(--s-1);text-align:center;font-size:var(--t-small);overflow-wrap:anywhere}
.ops li.on{background:var(--accent-dim);border-color:var(--accent)}
.ops li.off{border-style:dashed;color:var(--text-dim)}
.ops li.off::before{content:"しない ";color:var(--text-dim)}
.ops li.deny::after{content:" ✕";color:var(--risk)}
.case-note{font-size:var(--t-small);color:var(--text-dim);margin:0}
```

```html
<div class="cases">
<div class="case" data-st="ok"><span class="chip ok">全部の段</span><h3>公開サイト</h3>
<ul class="ops" aria-label="公開サイトでは、ビルド・証明書・DNS の切り替えを行う"><li class="on">ビルド</li><li class="on">証明書</li><li class="on">DNS</li></ul>
<p class="case-note">DNS はドメイン移管の後</p></div>
</div>
```

`ul` の `aria-label` には、その場合で何をして何をしないかを 1 文で書く。

## 描画した後に確かめる

画面幅 1440px で、次を見る。

- h1 が 1 行に収まっている
- 主役の図の幅が画面幅の 96% まで広がり、`document.documentElement.scrollWidth` が `innerWidth` を超えていない
- 箱の `<text>` が、どれも箱の枠の内側にある (`getBBox()` で比べる)

ブラウザで見られないときは、見ていないことを報告に書く。
