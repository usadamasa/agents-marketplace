package bashguard

// 簡単コマンドごとの guard を出現順に当てる段。

import (
	"mvdan.cc/sh/v3/syntax"
)

// PerCommand は簡単コマンドごとの guard を出現順に当てる。通過なら nil。
// deny があれば最初の deny、無ければ最初の ask を返す (ask で打ち切ると後ろの deny を見落とす)。
//
// cwd はコマンドが動き始めるディレクトリ。空ならプロセスの cwd で判定する。
// chain の途中の cd は、以降のコマンドが動くリポジトリを変える。ネストしたクローンでは
// cwd と実際に操作されるリポジトリが食い違うため、commit の判定には cd を追跡して渡す。
//
// 各 guard には、字面ではなく実行されるコマンドの argv を渡す。関数へ引数で渡す形
// (`g() { git "$@"; }; g config user.name x`)、`bash -c STR` の中、ラッパーで包む形
// (`xargs git config user.name x`) を、素の形と同じ判定にするため。
func PerCommand(file *syntax.File, cwd string) *Verdict {
	targetDir := cwd
	scopes := cdScopeRanges(file)
	resolver := newResolver(file)
	var deny, ask *Verdict
	WalkCallExprs(file, func(call *syntax.CallExpr) {
		if deny != nil {
			return
		}
		if !inRanges(scopes, call.Pos().Offset()) {
			targetDir = resolveCdTarget(call, targetDir)
		}
		checks := []func([]string) *Verdict{
			gitConfig,
			func(args []string) *Verdict { return gitCommitMain(args, targetDir) },
			func(args []string) *Verdict { return worktreeBranch(args, cwd) },
		}
		for _, args := range resolver.resolve(call) {
			for _, check := range checks {
				v := check(args)
				switch {
				case v == nil:
					continue
				case v.Decision == "deny":
					deny = v
					return
				case ask == nil:
					ask = v
				}
			}
		}
	})
	if deny != nil {
		return deny
	}
	return ask
}

// cdScopeRanges は cd を追跡しない範囲を返す。
//
// subshell `( ... )`・コマンド置換・プロセス置換・関数定義の中の cd は、抜けた後の
// コマンドには効かない。追跡すると `(cd nested && true) && git commit` を nested の
// リポジトリで判定してしまい、cwd 側のブランチを見ない分だけ甘くなる。
// 中を追いかけて元へ戻すこともできるが、cd の効果が閉じる位置を静的に決められない
// 形 (`cd $x`、関数呼び出し) が残るため、範囲ごと追跡しない。
func cdScopeRanges(file *syntax.File) [][2]uint {
	var ranges [][2]uint
	syntax.Walk(file, func(n syntax.Node) bool {
		switch n.(type) {
		case *syntax.Subshell, *syntax.CmdSubst, *syntax.ProcSubst, *syntax.FuncDecl:
			ranges = append(ranges, [2]uint{n.Pos().Offset(), n.End().Offset()})
		}
		return true
	})
	return ranges
}

func inRanges(ranges [][2]uint, offset uint) bool {
	for _, r := range ranges {
		if offset >= r[0] && offset < r[1] {
			return true
		}
	}
	return false
}
