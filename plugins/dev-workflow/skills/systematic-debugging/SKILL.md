---
name: systematic-debugging
description: バグ・テストの失敗・想定外の挙動の原因がまだ分からないとき、修正を提案する前に使う。
---

# systematic-debugging

症状を消す前に原因を突き止める。症状だけを直すと、原因が残って別の場所で再発する。

## 完了条件

- 原因を、それを示す観測 (ログ、再現手順、動くコードとの差分) と一緒に説明できる。
- 原因を直し、元の症状を再現した手順で症状が消えたことを確かめている。
- 原因が環境や外部にあってコードで直せないときは、下の「原因が環境や外部にあるとき」の扱い
  (除外した原因の記録、リトライやタイムアウト、ログ) を入れている。

回帰テストを書くときは dev-workflow:test-driven-development に従う。

## 原因に近づく手段

場面に合うものから使う。どの手段でも、変えるのは毎回 1 つだけにする。複数を同時に変えると、どの変更で結果が変わったか分からない。

- エラーを全部読む。stack trace、行番号、ファイルのパス、エラーコードに答えが出ていることが多い。
- 再現させる。毎回起きるか、何が条件か。再現しないなら、推測を重ねる前に観測を足す。
- 最近の変更を見る。git diff、最近の commit、依存や設定の変更、環境の差。
- 層の境界に計装を入れる。複数の層を通る処理 (CI → build → 署名、API → service → DB) は、境界ごとに入る値と
  出る値を記録してから処理を 1 回実行すると、どの層で壊れるかが分かる。

  ```bash
  # Layer 1: workflow
  echo "IDENTITY: ${IDENTITY:+SET}${IDENTITY:-UNSET}"
  # Layer 2: build script
  env | grep IDENTITY || echo "IDENTITY not in environment"
  # Layer 3: signing script
  security list-keychains
  security find-identity -v
  # Layer 4: actual signing
  codesign --sign "$IDENTITY" --verbose=4 "$APP"
  ```

- 値を逆向きに辿る。悪い値がどこで生まれたかを呼び出し元へ遡り、生まれた所で直す
  ([root-cause-tracing.md](root-cause-tracing.md))。
- 動いているコードと比べる。同じコードベースで動く経路との違いを全部挙げる。原因は「関係ないはず」の差に
  あることが多い。参照実装に合わせるなら、拾い読みせずに全部読む。

## 直しても直らないとき

次の形が続くなら、個々の仮説ではなく設計を疑う。

- 直すたびに、別の場所で問題が出る。
- 直すのに大きな書き換えが要る。

この形に気づいたら修正を重ねるのを止め、今の設計を続けるかをユーザーと話す。

## 原因が環境や外部にあるとき

タイミング、外部サービス、環境に原因があって、コードでは直せないこともある。そのときは、何を調べて除外したかを
残し、扱い (リトライ、タイムアウト、分かりやすいエラー) とログを足す。「原因は無い」という結論の多くは
調べ不足から出るので、上の「原因に近づく手段」で調べてから出す。

## 付属の技法

- [root-cause-tracing.md](root-cause-tracing.md): call stack を遡って最初のきっかけを探す。
- [find-polluter.sh](find-polluter.sh): テストがファイルなどの汚染を残すとき、テストファイルを 1 件ずつ `npm test` で
  実行して、汚染を残すテストを特定する。
  引数は汚染の印になるパスとテストの glob (`"${CLAUDE_SKILL_DIR}/find-polluter.sh" '.git' 'src/**/*.test.ts'`)。
- [defense-in-depth.md](defense-in-depth.md): 原因が分かった後に、層ごとに検証を足す。
- [condition-based-waiting.md](condition-based-waiting.md): 推測で決めた固定のタイムアウトを、条件の待ち合わせに置き換える。
