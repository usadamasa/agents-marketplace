// dream は Claude Code の記憶階層 (CLAUDE.md / auto memory / skill) の consolidation を支える CLI。
// いつ・何のために回すかは harness:dream skill が持ち、ここにあるのはその実行系になる。
//
// サブコマンド:
//
//	harvest   session JSONL を走査し、PII を除いて state へ集める (Stop hook が --incremental --detach で呼ぶ)
//	mine      集めた記録と memory・skill を照合して候補を出す
//	stage     候補を承認用の Markdown レポートにする
//	adopt     候補の作業ブランチを作り、手順を出す
//	forget    役目を終えた auto memory を消す
//	check     adopt の後の機械の点検
//	policy    利用者の規約 (dream.yaml の policy) を合わせて JSON で出す
//
// グローバルオプション --json は各サブコマンドの結果を JSON にする。
//
// このパッケージは flag と、環境を internal/dream の各 phase へ渡す配線だけを持つ。判定や組み立ての規則は internal/dream に置く。
package main

import (
	"fmt"
	"os"
)

func main() {
	if err := newRootCmd().Execute(); err != nil {
		// stderr が dream-harvest.log に向くこと (detach 起動した harvest) があるので、誰の行か分かる形にする。
		fmt.Fprintf(os.Stderr, "dream: %v\n", err)
		os.Exit(1)
	}
}
