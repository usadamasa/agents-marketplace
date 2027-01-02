# dream forget を sandbox の外で動かす

`dream forget` は auto memory (`~/.claude/projects/<project>/memory/*.md`) を消す。
このディレクトリは Claude Code 組み込みの sandbox 保護対象で、`allowWrite` で再許可する表現が無いため、
sandbox の中では `operation not permitted` になる。`dream forget` だけを `sandbox.excludedCommands` で外に出す。
`rm` を出さない理由と削除範囲の制約は [layer-auto-memory](layer-auto-memory.md)。

## 足す行

利用者の `~/.claude/settings.json`。settings を別のファイルから生成している環境では、その原本に足す。
生成物に手で足しても次の生成で消える。

```json
{
  "sandbox": {
    "excludedCommands": ["~/.claude/plugins/data/harness-usadamasa/bin/dream forget *"]
  }
}
```

`CLAUDE_CONFIG_DIR` を設定している環境では、`~/.claude` をその値に読み替える (呼ぶ側のコマンドも同じ)。

## 照合の規則

- 要素は `Bash(...)` の許可ルールと同じ構文で、`*` は任意の文字列に当たる。呼び出しの文字列そのものと照合するので、
  basename だけの `dream forget *` は絶対パスで呼んだコマンドに当たらない
- 先頭は `~/.claude/` で固定し、`*` は末尾にだけ置く。`*/harness-usadamasa/bin/dream forget *` のように
  先頭を `*` にすると、cwd の下に作った偽の `x/harness-usadamasa/bin/dream` にも当たり、sandbox の外で動く
- 呼ぶ側は `~/.claude/plugins/data/harness-usadamasa/bin/dream forget <name>` と literal のパスで打つ。
  `"$HOME/.claude/..."` のように command name が変数から来る呼び出しは、要素に当たっても
  sandbox に残る。`cd` や `$(...)` や `>` を同じ呼び出しに混ぜても同じ
- 除外しても permission flow は通る (auto mode なら classifier、Manual なら prompt)

## 確かめ方

Manual mode に切り替えて、消してよい memory 1 件で `dream forget <name>` を打ってもらう。要素に当たっていれば
権限プロンプトの題名が「Bash command (unsandboxed)」になり、承認すると消えて `MEMORY.md` の索引行も消える。
題名にそれが無ければ sandbox の中で動き、`operation not permitted` で失敗する。
消してよい memory が無ければ、settings の行の有無だけで判定し、その旨を報告に残す。
