---
name: test-driven-development
description: 振る舞いを足す・変える実装 (機能、バグ修正) に取りかかるとき、実装コードを書く前に使う。
---

# test-driven-development

振る舞いを足す・変える変更では、先にテストを書いて落ちるのを見てから、通す最小限の実装を書く。

## 当てはめる範囲

- 機能の追加とバグ修正: 先にテストを書き、落ちるのを見る。
- リファクタリング: 振る舞いを変えないので、新しく落ちるテストは要らない。既存のテストが green のまま通ることで確かめる。
  振る舞いを守るテストが無い箇所なら、手を入れる前にそのテストを足す。
- 設定・文書・生成コード・使い捨ての試作: テストを書くかは自分で判断する。

## なぜ先に書くか

後から書いたテストは、書き終えたコードに引きずられる。思いついた場合だけを確かめ、最初の実行で通るので、
バグを検知できるかが分からない。落ちるのを見て初めて、そのテストが検知できると分かる。

先に実装を書いてしまったときは、mutation test でテストが検知できることを確かめる。

## 完了条件

- 足した振る舞いごとに、実装の後に通り、落ちるのも見たテストがある。落ちるのは、実装の前か mutation test で見る。
- テストスイート全体が通り、出力に想定外のエラーや警告が無い。

## 落ちるテストを書く

1 つの振る舞いを、その振る舞いを表す名前で、mock の呼び出しの記録ではなく、テスト対象が返す結果で確かめる。

```typescript
test('retries failed operations 3 times', async () => {
  let attempts = 0;
  const operation = () => {
    attempts++;
    if (attempts < 3) throw new Error('fail');
    return 'success';
  };

  const result = await retryOperation(operation);

  expect(result).toBe('success');
  expect(attempts).toBe(3);
});
```

次の形は、名前が振る舞いを表さず、`retryOperation` が返す結果を見ずに、mock の呼び出し回数だけを確かめている。

```typescript
test('retry works', async () => {
  const mock = jest.fn()
    .mockRejectedValueOnce(new Error())
    .mockRejectedValueOnce(new Error())
    .mockResolvedValueOnce('success');
  await retryOperation(mock);
  expect(mock).toHaveBeenCalledTimes(3);
});
```

テストを実行して、落ち方を見る。typo や import の失敗によるエラーではなく、機能が無いことによる失敗で、
期待したメッセージで落ちていればよい。最初から通るなら、既にある振る舞いを確かめているか、何も確かめていないので、
テストを見直す。

## 通す

テストを通す最も単純なコードを書く。テストが求めないオプションや、隣のコードの手直しは、次のテストか別の変更に回す。
通らないときは、テストではなく実装を直す。実装に合わせてテストを直すと、テストが確かめていた要件が消える。
テスト自体の誤りに気づいたら、実装を止めてテストを先に直す。

green になったら、テストを green に保ったまま重複を除き、名前を整える。

## テストの中身

テストを書く・直すとき、mock や test 用の helper を足すときは [writing-good-tests.md](writing-good-tests.md) を読む。
green だが何も確かめていないテストの型は dev-workflow:tautology-free-tests が持つ。

## 書きにくいとき

| 状況 | 対処 |
| ---- | ---- |
| どうテストするか分からない | 使いたい API を先に書き、assertion から書く |
| テストが複雑になる | interface が複雑。interface を単純にする |
| 何もかも mock しないと書けない | 結合が強い。依存を注入できる形にする |
| setup が大きい | helper に出す。それでも大きいなら設計を単純にする |
