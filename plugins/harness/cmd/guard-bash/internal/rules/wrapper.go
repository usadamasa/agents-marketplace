package rules

import (
	"slices"
	"strings"

	"github.com/usadamasa/agents-marketplace/plugins/harness/cmd/guard-bash/internal/argrule"
	"github.com/usadamasa/agents-marketplace/plugins/harness/cmd/guard-bash/internal/bashguard"
)

// findExecFlags は find の引数のうち、後ろにコマンドを取るもの。
var findExecFlags = []string{"-exec", "-execdir", "-ok", "-okdir"}

// findTerminators は find -exec のコマンドの終わりを示すトークン。
var findTerminators = []string{";", `\;`, "+"}

// wrappedCommand はラッパーの argv から、コマンドとして実行されうる部分を残す。
// 先頭のラッパー名は残す。内側の CLI が先頭に来ると、Head 限定の allow と gh の opt-in が効いてしまう。
// find は -exec 系より前が検索条件なので、`find . -name curl -delete` の -delete を curl のフラグと読まないよう落とす。
func wrappedCommand(args []string) []string {
	if args[0] != "find" {
		return args
	}
	i := slices.IndexFunc(args, func(a string) bool { return slices.Contains(findExecFlags, a) })
	if i < 0 {
		return args[:1]
	}
	return append([]string{args[0]}, args[i+1:]...)
}

// wrapperValueFlags は、ラッパーの短いフラグのうち値を取るもの (macOS と GNU の和)。
var wrapperValueFlags = map[string]string{
	"caffeinate": "tw",
	"env":        "CPSu",
	"exec":       "a",
	"nice":       "n",
	"stdbuf":     "eio",
	"timeout":    "ks",
	"xargs":      "EIJLPRSadns",
}

// wrapperLongFlags は、ラッパーの長いフラグを値の有無で分けたもの (GNU)。
// ここに無い長いフラグは値の有無が決まらないので、実行するコマンドの位置も決めない。
var wrapperLongFlags = map[string]struct{ value, plain []string }{
	"env": {
		value: []string{"--chdir", "--split-string", "--unset"},
		plain: []string{"--debug", "--ignore-environment", "--null"},
	},
	"nice": {value: []string{"--adjustment"}},
	"stdbuf": {
		value: []string{"--error", "--input", "--output"},
	},
	"timeout": {
		value: []string{"--kill-after", "--signal"},
		plain: []string{"--foreground", "--preserve-status", "--verbose"},
	},
	"xargs": {
		value: []string{"--arg-file", "--delimiter", "--eof", "--max-args", "--max-chars", "--max-lines", "--max-procs", "--process-slot-var"},
		plain: []string{"--exit", "--interactive", "--no-run-if-empty", "--null", "--open-tty", "--replace", "--show-limits", "--verbose"},
	},
}

// wrapperScan はラッパーの argv を読んだ結果。
type wrapperScan struct {
	// inner は実行されるコマンドの位置。無ければ -1。
	inner int
	// ambiguous は値の有無が分からないフラグがあり、inner を決められなかったか。
	ambiguous bool
	// placeholders は実行時に stdin の中身へ置き換わるトークン (xargs -I の置換文字列、find の {})。
	placeholders []string
}

// scanWrapper は、wrappedCommand を通したラッパーの argv から、実行されるコマンドの位置を求める。
// ラッパー自身のフラグとその値、env の NAME=VALUE、timeout の時間を飛ばす。
func scanWrapper(args []string) wrapperScan {
	name := args[0]
	switch {
	case name == "find":
		s := wrapperScan{inner: -1, placeholders: append([]string{"{}"}, findTerminators...)}
		if len(args) > 1 {
			s.inner = 1
		}
		return s
	case name == "command" && (slices.Contains(args, "-v") || slices.Contains(args, "-V")):
		// command -v / -V はコマンドを探すだけで実行しない
		return wrapperScan{inner: -1}
	}
	s := wrapperScan{inner: -1}
	durations := 0
	if name == "timeout" {
		durations = 1
	}
	for i := 1; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			if i+1 < len(args) {
				s.inner = i + 1
			}
			return s
		case strings.HasPrefix(a, "--"):
			flag, _, hasValue := strings.Cut(a, "=")
			long := wrapperLongFlags[name]
			switch {
			case flag == "--replace":
				s.placeholders = append(s.placeholders, replaceValue(a, hasValue))
			case hasValue || slices.Contains(long.plain, flag):
			case slices.Contains(long.value, flag):
				i++
			default:
				s.ambiguous = true
				return s
			}
		case strings.HasPrefix(a, "-") && len(a) > 1:
			var value string
			value, i = shortFlagValue(name, args, i)
			if name == "xargs" && (strings.HasPrefix(a, "-I") || strings.HasPrefix(a, "-J")) && value != "" {
				s.placeholders = append(s.placeholders, value)
			}
			if name == "xargs" && a == "-i" {
				s.placeholders = append(s.placeholders, "{}")
			}
		case name == "env" && strings.Contains(a, "="):
		case durations > 0:
			durations--
		default:
			s.inner = i
			return s
		}
	}
	return s
}

// replaceValue は xargs --replace[=R] の置換文字列を返す。値が無ければ既定の {}。
func replaceValue(a string, hasValue bool) string {
	if !hasValue {
		return "{}"
	}
	_, v, _ := strings.Cut(a, "=")
	return v
}

// shortFlagValue は args[i] の短いフラグの束を getopt と同じ規則で読み、値と、読み終えた位置を返す。
// 値を取るフラグの後ろに文字が続けばそれが値 (`-n1`、`-I{}`)、続かなければ次のトークンが値 (`-0n 1`)。
func shortFlagValue(name string, args []string, i int) (string, int) {
	a := args[i]
	for j := 1; j < len(a); j++ {
		if !strings.ContainsRune(wrapperValueFlags[name], rune(a[j])) {
			continue
		}
		if j+1 < len(a) {
			return a[j+1:], i
		}
		if i+1 < len(args) {
			return args[i+1], i + 1
		}
		return "", i
	}
	return "", i
}

// innerCall は、ラッパーの入れ子 (`env A=1 xargs gh`) を辿り着いた一番内側のラッパーの argv と、その読み。
type innerCall struct {
	args []string
	scan wrapperScan
	// viaXargs は途中に xargs があったか。xargs は実行時に stdin から引数を足す。
	viaXargs bool
}

// resolveInner は、先頭がラッパーの argv から一番内側のラッパーまで辿る。
func resolveInner(args []string) innerCall {
	c := innerCall{args: args}
	for {
		c.viaXargs = c.viaXargs || c.args[0] == "xargs"
		c.scan = scanWrapper(c.args)
		if c.scan.ambiguous || c.scan.inner < 0 || !bashguard.IsExecWrapper(c.args[c.scan.inner]) {
			return c
		}
		c.args = wrappedCommand(c.args[c.scan.inner:])
	}
}

// guardedTools は、実行されうるガード対象の CLI の位置を返す。
// 値の有無が分からないフラグがあれば実行するコマンドの位置が決まらないので、ガード対象の CLI 名のトークンを全て候補にする。
func (c innerCall) guardedTools() []int {
	if c.scan.ambiguous {
		var out []int
		for j := 1; j < len(c.args); j++ {
			if isGuardedTool(c.args[j]) {
				out = append(out, j)
			}
		}
		return out
	}
	if c.scan.inner >= 0 && isGuardedTool(c.args[c.scan.inner]) {
		return []int{c.scan.inner}
	}
	return nil
}

// stdinOnlyTool は、ラッパーが実行するコマンドがガード対象の CLI で、その後ろに引数が無いとき、その CLI を返す。
// 置換文字列だけが後ろにある形 (`xargs -I{} gh {}`) も、操作が全部 stdin から来るので含める。
func stdinOnlyTool(args []string) (string, bool) {
	if !bashguard.IsExecWrapper(args[0]) {
		return "", false
	}
	c := resolveInner(args)
	for _, j := range c.guardedTools() {
		if onlyPlaceholders(c.args[j+1:], c.scan.placeholders) {
			return c.args[j], true
		}
	}
	return "", false
}

// xargsTool は、xargs を通して実行されるガード対象の CLI を返す。
// xargs は stdin から引数を足すので、`xargs gh repo` が実行時に `gh repo delete x --yes` になりうる。
func xargsTool(args []string) (string, bool) {
	if !bashguard.IsExecWrapper(args[0]) {
		return "", false
	}
	c := resolveInner(args)
	if tools := c.guardedTools(); c.viaXargs && len(tools) > 0 {
		return c.args[tools[0]], true
	}
	return "", false
}

// envSplitUnreadable は、argv の env -S の文字列に、bash と違う規則で語に分けうるものがあるかを返す。
// 再解析した中身が実際に実行される語と食い違いうるので、ルールで判定できない。
func envSplitUnreadable(args []string) bool {
	for i, a := range args {
		if a != "env" {
			continue
		}
		if s, ok := bashguard.EnvSplitString(args[i:]); ok && bashguard.EnvSplitDiffers(s) {
			return true
		}
	}
	return false
}

// isGuardedTool は name がどれかの group の tool かを返す。
func isGuardedTool(name string) bool {
	return slices.ContainsFunc(all, func(g *argrule.Group) bool { return g.Tool == name })
}

// onlyPlaceholders は rest が空か、置換文字列だけかを返す。
func onlyPlaceholders(rest, placeholders []string) bool {
	return !slices.ContainsFunc(rest, func(a string) bool { return !slices.Contains(placeholders, a) })
}
