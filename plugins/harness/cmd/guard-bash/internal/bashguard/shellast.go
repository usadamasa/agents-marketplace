// Package bashguard は Bash コマンドの読み取りと判定を持つ。
//
// 構文解析 (AST)・AST から語やコマンド名を取り出すヘルパー・chain 分割と、
// それらの上に載る guard (ファイル書き換え / git config /
// main への commit / worktree 内のブランチ操作 / excludedCommands の照合外れ)
// までをここに閉じる。hook の入出力と段の順序は main が持つ。
package bashguard

// コマンド文字列の構文解析。
//
// guard は「シェルが解釈する前のテキスト」を受け取る。quote・heredoc・
// コマンド置換・リダイレクトの構造を自前の文字ループで追うと、判定ごとに
// 別々の近似パーサが増える。ここでは mvdan.cc/sh の
// bash パーサへ寄せ、各 guard は AST を歩くだけにする。
//
// ルール照合 (internal/rules) も簡単コマンドごとの argv で行う (CommandArgs)。
// `bash -c STR` は AST 上では「bash に文字列を 1 つ渡す」でしかないので、
// シェルへ文字列で渡す形だけは文字列を再解析して中のコマンドも並べる。
// heredoc やパイプでシェルへ流し込む形 (`bash <<EOF`) は辿らない。

import (
	"path"
	"slices"
	"strconv"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// Parse は Bash のコマンド文字列を AST へ読む。
// 解析に失敗するのは bash 自身も受け付けない形なので、呼び出し側は ask に落とす。
//
// ponytail: bash 方言だけを読む。Bash ツールが zsh を起動する環境では zsh 固有の
// 構文 (`${(f)x}` / `=cmd` / `repeat`) が解析に失敗して ask になる。素通りではなく
// 確認が増える側へ倒れるので実害は小さい。頻度が問題になったら
// syntax.Variant の切り替えを足す。
func Parse(cmd string) (*syntax.File, error) {
	return syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(cmd), "")
}

// WalkCallExprs は AST 中の全ての簡単コマンドを出現順に渡す。
func WalkCallExprs(node syntax.Node, fn func(*syntax.CallExpr)) {
	syntax.Walk(node, func(n syntax.Node) bool {
		if call, ok := n.(*syntax.CallExpr); ok {
			fn(call)
		}
		return true
	})
}

// CommandName は簡単コマンドの実行されるコマンド名 (basename) を返す。
// 変数展開などでコマンド名が静的に決まらないときは空文字を返す。
func CommandName(call *syntax.CallExpr) string {
	if len(call.Args) == 0 {
		return ""
	}
	lit := WordLit(call.Args[0])
	if lit == "" {
		return ""
	}
	return lit[strings.LastIndex(lit, "/")+1:]
}

// WordLit は展開を含まない語の文字列を返す。クォートは剥がす。
// 展開 (コマンド置換・変数展開) を含む語では空文字を返す。
func WordLit(w *syntax.Word) string {
	var sb strings.Builder
	for _, part := range w.Parts {
		switch p := part.(type) {
		case *syntax.Lit:
			sb.WriteString(p.Value)
		case *syntax.SglQuoted:
			sb.WriteString(p.Value)
		case *syntax.DblQuoted:
			for _, inner := range p.Parts {
				lit, ok := inner.(*syntax.Lit)
				if !ok {
					return ""
				}
				sb.WriteString(lit.Value)
			}
		default:
			return ""
		}
	}
	return sb.String()
}

// WordText は語をソース上の字面のまま返す (クォートを剥がさない)。
func WordText(src string, w *syntax.Word) string {
	return src[w.Pos().Offset():w.End().Offset()]
}

// CallArgs は簡単コマンドの引数を文字列で返す。args[0] はコマンド名 (basename)。
// 展開を含む引数は空文字になる。
func CallArgs(call *syntax.CallExpr) []string {
	if len(call.Args) == 0 {
		return nil
	}
	args := make([]string, 0, len(call.Args))
	args = append(args, CommandName(call))
	for _, a := range call.Args[1:] {
		args = append(args, WordLit(a))
	}
	return args
}

// shells は `-c` で文字列をコマンドとして実行するシェル。
var shells = map[string]bool{"bash": true, "sh": true, "zsh": true, "dash": true, "ksh": true}

// execWrappers は引数に並べたコマンドを実行するコマンド。後ろのどこかに実行対象の CLI が来る。
// xargs と find -exec は実行時に引数を足すので、見えている argv は実行される argv の一部になる。
var execWrappers = map[string]bool{
	"builtin": true, "caffeinate": true, "command": true, "env": true, "exec": true, "find": true,
	"nice": true, "nohup": true, "stdbuf": true, "timeout": true, "xargs": true,
}

// IsExecWrapper は name が引数に並べたコマンドを実行するコマンドかを返す。
func IsExecWrapper(name string) bool { return execWrappers[name] }

// ToolArgs は、words が tool を直接かラッパー越しに実行する形なら、tool の後ろの語を返す。
func ToolArgs(words []string, tool string) ([]string, bool) {
	i := slices.IndexFunc(words, func(w string) bool { return path.Base(w) == tool })
	if i < 0 || i > 0 && !execWrappers[path.Base(words[0])] {
		return nil, false
	}
	return words[i+1:], true
}

// findExecFlags は find が後ろの語をコマンドとして実行するフラグ。
var findExecFlags = map[string]bool{"-exec": true, "-execdir": true, "-ok": true, "-okdir": true}

// wrappedStarts は、ラッパーの argv の中で、包まれたコマンドの先頭になりうる位置を返す。
// args[0] がラッパーでなければ空になる。find は実行のフラグの次の語だけを返す
// (`-name git` のような条件の値をコマンドと読まない)。ほかのラッパーは、フラグが値を取るかを
// 追わず、後ろの全ての語を返す。
func wrappedStarts(args []string) []int {
	if len(args) == 0 || !execWrappers[args[0]] {
		return nil
	}
	var starts []int
	for i := 1; i < len(args); i++ {
		if args[0] != "find" || findExecFlags[args[i-1]] {
			starts = append(starts, i)
		}
	}
	return starts
}

// ToolInvocations は、args が tool を直接かラッパー越しに実行する形のそれぞれについて、tool の後ろの語を返す。
// args は CallArgs か CommandArgs の argv (args[0] は basename)。
func ToolInvocations(args []string, tool string) [][]string {
	if len(args) == 0 {
		return nil
	}
	if args[0] == tool {
		return [][]string{args[1:]}
	}
	var out [][]string
	for _, i := range wrappedStarts(args) {
		if path.Base(args[i]) == tool {
			out = append(out, args[i+1:])
		}
	}
	return out
}

// wrapperOperand はラッパーのフラグの値に見える語 (数値、時間、xargs の置換文字列) か。
func wrapperOperand(a string) bool {
	if a == "{}" {
		return true
	}
	_, err := strconv.ParseFloat(strings.TrimRight(a, "smhd"), 64)
	return err == nil
}

// WrappedCommand は、ラッパー越しに実行されるコマンドの argv を返す。args[0] がラッパーでないか、
// 包まれたコマンドを読めなければ nil。返す argv の先頭は basename。
//
// ToolInvocations と違い、コマンド名だけで判定が決まる guard のためのもので、包まれたコマンドの
// 引数に現れた名前 (`xargs grep docker`) を拾わない。フラグ、代入、フラグの値に見える語を飛ばした
// 最初の語をコマンドとみなす。値が語の形をしたフラグ (`timeout -s KILL`) の後ろは読み違える。
func WrappedCommand(args []string) []string {
	for _, i := range wrappedStarts(args) {
		a := args[i]
		if args[0] != "find" && (a == "" || strings.HasPrefix(a, "-") || strings.Contains(a, "=") || wrapperOperand(a)) {
			continue
		}
		return append([]string{path.Base(a)}, args[i+1:]...)
	}
	return nil
}

// MaxNest は `bash -c` / `eval` の再解析を辿る深さの上限。
const MaxNest = 4

// CommandArgs は AST 中の全ての簡単コマンドの argv を出現順に返す。
//
// `bash -c STR` と `eval STR...` と `trap STR SIGSPEC...` は、AST 上では「シェルに文字列を渡す」でしかなく、
// 中の危険操作が見えない。STR を再解析して、中の簡単コマンドも同じ列に並べる。
// 再解析できない文字列 (展開を含む・構文エラー) は辿らない。
//
// 同じコマンドの中で定義した関数の呼び出しは、引数を本体の位置引数に当てはめた argv も並べる
// (`g() { gh "$@"; }; g repo delete x` の定義の側だけでは、gh の引数が見えない)。
func CommandArgs(file *syntax.File) [][]string {
	c := argCollector{funcs: map[string]*syntax.FuncDecl{}, seen: map[string]bool{}}
	c.file(file, 0)
	return c.out
}

// NestedScripts は argv が実行する文字列を全て返す。
// 先頭がラッパーなら、後ろに現れたシェルと eval のそれぞれを先頭とみなす (`xargs sh -c '...'`)。
// 最初の 1 つに限ると、`find . -name sh -exec bash -c '...' \;` で -name の値を先頭と読み、
// 本当の文字列を見逃す。
func NestedScripts(args []string) []string {
	if len(args) == 0 || !execWrappers[args[0]] {
		if s, ok := NestedScript(args); ok {
			return []string{s}
		}
		return nil
	}
	var out []string
	for i, a := range args {
		if a == "env" {
			if s, ok := EnvSplitString(args[i:]); ok {
				out = append(out, s)
			}
		}
		if a != "eval" && a != "trap" && !shells[a] {
			continue
		}
		if s, ok := NestedScript(args[i:]); ok {
			out = append(out, s)
		}
	}
	return out
}

// envShortValueFlags は env の短いフラグのうち値を取るもの (S を除く)。
const envShortValueFlags = "CPu"

// EnvSplitString は `env -S STR ARGS...` が実行するコマンド行を返す。args[0] は env。
// env は STR を語に分けてコマンドとして実行するので、STR の 1 トークンに危険な操作が隠れうる。
// フラグは GNU env と同じ規則で読む (短いフラグの束、値を取るフラグ、長いフラグの短縮)。
func EnvSplitString(args []string) (string, bool) {
	for k := 1; k < len(args); k++ {
		a := args[k]
		switch {
		case a == "--":
			return "", false
		case strings.HasPrefix(a, "--"):
			name, value, hasValue := strings.Cut(a, "=")
			switch {
			case len(name) > 2 && strings.HasPrefix("--split-string", name):
				if hasValue {
					return joinSplit(value, args[k+1:]), true
				}
				if k+1 < len(args) {
					return joinSplit(args[k+1], args[k+2:]), true
				}
				return "", false
			case !hasValue && len(name) > 2 && (strings.HasPrefix("--unset", name) || strings.HasPrefix("--chdir", name)):
				k++
			}
		case strings.HasPrefix(a, "-") && len(a) > 1:
			for j := 1; j < len(a); j++ {
				c := a[j]
				if c != 'S' && !strings.ContainsRune(envShortValueFlags, rune(c)) {
					continue
				}
				rest := a[j+1:]
				if c == 'S' {
					if rest != "" {
						return joinSplit(rest, args[k+1:]), true
					}
					if k+1 < len(args) {
						return joinSplit(args[k+1], args[k+2:]), true
					}
					return "", false
				}
				if rest == "" {
					k++
				}
				break
			}
		case strings.Contains(a, "="):
		default:
			return "", false
		}
	}
	return "", false
}

// joinSplit は -S の文字列と、その後ろの引数を 1 行のコマンドにする。
func joinSplit(s string, rest []string) string {
	return strings.Join(append([]string{s}, rest...), " ")
}

// EnvSplitDiffers は、env -S の文字列を bash と違う規則で語に分けうるかを返す。
// env -S はバックスラッシュのエスケープ、${VAR} の展開、# のコメントを独自に扱い、
// 再解析した結果と実際に実行される語が食い違いうる。
func EnvSplitDiffers(s string) bool {
	if strings.ContainsAny(s, `\#`) || strings.Contains(s, "${") {
		return true
	}
	_, err := Parse(s)
	return err != nil
}

// NestedScript は argv が文字列をコマンドとして実行する形なら、その文字列を返す。
func NestedScript(args []string) (string, bool) {
	if len(args) < 2 {
		return "", false
	}
	if args[0] == "eval" {
		return strings.Join(args[1:], " "), true
	}
	if args[0] == "trap" {
		return trapAction(args[1:])
	}
	if !shells[args[0]] {
		return "", false
	}
	// `-c` は `-ec` `-lc` のように束ねられる。最初の非オプション引数が文字列になる。
	for i, a := range args[1:] {
		if !strings.HasPrefix(a, "-") || strings.HasPrefix(a, "--") {
			continue
		}
		if strings.Contains(a, "c") && i+2 < len(args) && args[i+2] != "" {
			return args[i+2], true
		}
	}
	return "", false
}

// trapAction は `trap [--] ACTION SIGSPEC...` の ACTION を返す。rest は trap の後ろの語。
// ACTION はシグナルを受けたときに eval と同じくコマンドとして実行される。
// 次の形はコマンドを登録しないので返さない。
//   - `-l` / `-p` (表示だけ)
//   - ACTION が `-` (既定へ戻す) か空文字列 (無視する。展開を含む語も空文字列になる)
//   - 語が 1 つだけか、先頭が番号 (どちらも ACTION を省いた形で、シグナルを既定へ戻す)
func trapAction(rest []string) (string, bool) {
	if len(rest) > 0 && rest[0] == "--" {
		rest = rest[1:]
	} else if len(rest) > 0 && strings.HasPrefix(rest[0], "-") && rest[0] != "-" {
		return "", false
	}
	if len(rest) < 2 || rest[0] == "-" || rest[0] == "" {
		return "", false
	}
	if _, err := strconv.Atoi(rest[0]); err == nil {
		return "", false
	}
	return rest[0], true
}

// HasExpansion は語が展開 (変数展開・コマンド置換・算術展開) を含むか。
func HasExpansion(w *syntax.Word) bool {
	found := false
	syntax.Walk(w, func(n syntax.Node) bool {
		switch n.(type) {
		case *syntax.ParamExp, *syntax.CmdSubst, *syntax.ArithmExp, *syntax.ProcSubst:
			found = true
			return false
		}
		return true
	})
	return found
}
