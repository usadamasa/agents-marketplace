# 条件で待つ

成否が実行ごとに変わるテストは、推測で決めた固定の待ち時間で、処理が終わるのを待っていることが多い。
速いマシンでは通り、負荷の高いときや CI では落ちる競合状態になる。待ち時間を推測せず、確かめたい条件そのものが
成り立つまで待つ。

## 使う場面

```dot
digraph when_to_use {
    "Test uses setTimeout/sleep?" [shape=diamond];
    "Testing timing behavior?" [shape=diamond];
    "Document WHY timeout needed" [shape=box];
    "Use condition-based waiting" [shape=box];

    "Test uses setTimeout/sleep?" -> "Testing timing behavior?" [label="yes"];
    "Testing timing behavior?" -> "Document WHY timeout needed" [label="yes"];
    "Testing timing behavior?" -> "Use condition-based waiting" [label="no"];
}
```

次のテストで使う。

- 推測で決めた固定の待ち時間 (`setTimeout`、`sleep`、`time.sleep()`) を入れている
- 成否が実行ごとに変わる (負荷が高いときに落ちる)
- 並列に実行するとタイムアウトする
- 非同期の処理が終わるのを待っている

時間そのものの振る舞い (debounce や throttle の間隔) を確かめるテストでは使わない。そのテストには、
固定の待ち時間が要る理由をコメントで残す。理由が無いと、次の読み手が条件の待ち合わせへ置き換えてしまう。

## 基本の形

```typescript
// 置き換える前: 待ち時間を推測している
await new Promise(r => setTimeout(r, 50));
const result = getResult();
expect(result).toBeDefined();

// 置き換えた後: 条件が成り立つまで待つ
await waitFor(() => getResult() !== undefined);
const result = getResult();
expect(result).toBeDefined();
```

## よく使う条件

| 待つもの | 書き方 |
|----------|---------|
| イベント | `waitFor(() => events.find(e => e.type === 'DONE'))` |
| 状態 | `waitFor(() => machine.state === 'ready')` |
| 件数 | `waitFor(() => items.length >= 5)` |
| ファイル | `waitFor(() => fs.existsSync(path))` |
| 複数の条件 | `waitFor(() => obj.ready && obj.value > 10)` |

## 実装

汎用の polling 関数は次のとおり。

```typescript
async function waitFor<T>(
  condition: () => T | undefined | null | false,
  description: string,
  timeoutMs = 5000
): Promise<T> {
  const startTime = Date.now();

  while (true) {
    const result = condition();
    if (result) return result;

    if (Date.now() - startTime > timeoutMs) {
      throw new Error(`Timeout waiting for ${description} after ${timeoutMs}ms`);
    }

    await new Promise(r => setTimeout(r, 10)); // Poll every 10ms
  }
}
```

ドメインに合わせた helper (`waitForEvent`、`waitForEventCount`、`waitForEventMatch`) を含む実装は、同じディレクトリの
[condition-based-waiting-example.ts](condition-based-waiting-example.ts) にある。実際のデバッグで書いたもの。

## 誤りやすい点

| 誤り | 起きること | 直し方 |
|------|------------|--------|
| polling の間隔が短すぎる (`setTimeout(check, 1)`) | CPU を浪費する | 10ms ごとに確かめる |
| タイムアウトが無い | 条件が成り立たないと、ループが終わらない | 条件の名前を入れたエラーを投げるタイムアウトを付ける |
| ループの前に状態を読んでいる | 古い値を見続ける | ループの中で getter を呼ぶ |

## 固定の待ち時間が正しいとき

```typescript
// Tool ticks every 100ms - need 2 ticks to verify partial output
await waitForEvent(manager, 'TOOL_STARTED'); // First: wait for condition
await new Promise(r => setTimeout(r, 200));   // Then: wait for timed behavior
// 200ms = 2 ticks at 100ms intervals - documented and justified
```

固定の待ち時間を使うのは、次の条件がすべてそろうときだけにする。

1. 先に、きっかけになる条件が成り立つまで待っている。
2. 待ち時間が、推測ではなく既知の間隔 (上の例では 100ms ごとの tick) から決まっている。
3. その待ち時間が要る理由をコメントに書いている。
