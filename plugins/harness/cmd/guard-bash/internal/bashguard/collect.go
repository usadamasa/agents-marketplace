package bashguard

import (
	"strconv"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// argCollector は CommandArgs の途中の状態。
type argCollector struct {
	out [][]string
	// funcs はここまでに見つけた関数の定義。
	funcs map[string]*syntax.FuncDecl
	// seen は並べた argv。関数の展開が同じ argv を繰り返すのを止める。
	seen map[string]bool
}

func (c *argCollector) file(file *syntax.File, depth int) {
	syntax.Walk(file, func(n syntax.Node) bool {
		if fn, ok := n.(*syntax.FuncDecl); ok && fn.Name != nil {
			c.funcs[fn.Name.Value] = fn
		}
		return true
	})
	WalkCallExprs(file, func(call *syntax.CallExpr) { c.add(CallArgs(call), depth) })
}

// add は argv を並べ、それが実行する文字列と関数の中も辿る。
func (c *argCollector) add(args []string, depth int) {
	c.out = append(c.out, args)
	c.seen[argvKey(args)] = true
	if depth >= MaxNest || len(args) == 0 {
		return
	}
	for _, script := range NestedScripts(args) {
		if f, err := Parse(script); err == nil {
			c.file(f, depth+1)
		}
	}
	fn, ok := c.funcs[args[0]]
	if !ok {
		return
	}
	for _, expanded := range expandFunction(fn, args[1:]) {
		if !c.seen[argvKey(expanded)] {
			c.add(expanded, depth+1)
		}
	}
}

// resolver は簡単コマンド 1 つを、実行されるコマンドの argv へ解く。
type resolver struct {
	funcs map[string]*syntax.FuncDecl
}

// newResolver は file で定義された関数を集める。
func newResolver(file *syntax.File) resolver {
	funcs := map[string]*syntax.FuncDecl{}
	syntax.Walk(file, func(n syntax.Node) bool {
		if fn, ok := n.(*syntax.FuncDecl); ok && fn.Name != nil {
			funcs[fn.Name.Value] = fn
		}
		return true
	})
	return resolver{funcs: funcs}
}

// resolve は call の argv と、それが実行する文字列 (`bash -c STR`) の中の argv、
// 関数の呼び出しなら引数を本体に当てはめた argv を返す。CommandArgs が file の全体について返すものを、
// 簡単コマンド 1 つについて返す。
func (r resolver) resolve(call *syntax.CallExpr) [][]string {
	c := argCollector{funcs: r.funcs, seen: map[string]bool{}}
	c.add(CallArgs(call), 0)
	return c.out
}

func argvKey(args []string) string { return strings.Join(args, "\x00") }

// expandFunction は、関数の本体のうち位置引数を使う簡単コマンドを、params を当てはめた argv で返す。
//
// shift と `${@:n}` は、いくつ飛ばすかを追わず、先頭から 0 個以上を落とした全ての形を返す。
func expandFunction(fn *syntax.FuncDecl, params []string) [][]string {
	var calls []*syntax.CallExpr
	offsets := 1
	syntax.Walk(fn.Body, func(n syntax.Node) bool {
		switch n := n.(type) {
		case *syntax.CallExpr:
			if CommandName(n) == "shift" {
				offsets = len(params) + 1
			}
			if usesPositional(n) {
				calls = append(calls, n)
			}
		case *syntax.ParamExp:
			if n.Slice != nil {
				offsets = len(params) + 1
			}
		}
		return true
	})
	var out [][]string
	for _, call := range calls {
		for skip := range offsets {
			var args []string
			for _, w := range call.Args {
				args = append(args, expandWord(w, params[skip:])...)
			}
			if len(args) == 0 {
				continue
			}
			args[0] = args[0][strings.LastIndex(args[0], "/")+1:]
			out = append(out, args)
		}
	}
	return out
}

// usesPositional は簡単コマンドの引数が位置引数を含むか。
func usesPositional(call *syntax.CallExpr) bool {
	found := false
	for _, w := range call.Args {
		syntax.Walk(w, func(n syntax.Node) bool {
			if p, ok := n.(*syntax.ParamExp); ok && p.Param != nil {
				_, isIndex := positionalIndex(p)
				found = found || isIndex || isAllParams(p)
			}
			return !found
		})
	}
	return found
}

// expandWord は語に params を当てはめる。`"$@"` だけの語は params の数だけの語になる。
// 値の決まらない展開を含む語は、CallArgs と同じく空文字になる。
func expandWord(w *syntax.Word, params []string) []string {
	parts := w.Parts
	if len(parts) == 1 {
		if q, ok := parts[0].(*syntax.DblQuoted); ok && len(q.Parts) == 1 {
			parts = q.Parts
		}
		if p, ok := parts[0].(*syntax.ParamExp); ok {
			if isAllParams(p) {
				return params
			}
			if i, ok := positionalIndex(p); ok && i > len(params) && p.Exp == nil {
				return nil
			}
		}
	}
	text, ok := expandParts(w.Parts, params)
	if !ok {
		return []string{""}
	}
	return []string{text}
}

func expandParts(parts []syntax.WordPart, params []string) (string, bool) {
	var b strings.Builder
	for _, part := range parts {
		switch p := part.(type) {
		case *syntax.Lit:
			b.WriteString(p.Value)
		case *syntax.SglQuoted:
			b.WriteString(p.Value)
		case *syntax.DblQuoted:
			s, ok := expandParts(p.Parts, params)
			if !ok {
				return "", false
			}
			b.WriteString(s)
		case *syntax.ParamExp:
			s, ok := expandParam(p, params)
			if !ok {
				return "", false
			}
			b.WriteString(s)
		default:
			return "", false
		}
	}
	return b.String(), true
}

// expandParam は語の一部に現れた位置引数の値を返す。値が決まらなければ ok が false。
func expandParam(p *syntax.ParamExp, params []string) (string, bool) {
	if isAllParams(p) {
		for _, v := range params {
			if v == "" {
				return "", false
			}
		}
		return strings.Join(params, " "), true
	}
	i, ok := positionalIndex(p)
	if !ok || i > len(params) || params[i-1] == "" || p.Slice != nil || p.Repl != nil {
		return "", false
	}
	return params[i-1], true
}

func isAllParams(p *syntax.ParamExp) bool {
	return p.Param != nil && !p.Length && !p.Excl && (p.Param.Value == "@" || p.Param.Value == "*")
}

// positionalIndex は $1 以降の番号を返す。
func positionalIndex(p *syntax.ParamExp) (int, bool) {
	if p.Param == nil || p.Length || p.Excl {
		return 0, false
	}
	i, err := strconv.Atoi(p.Param.Value)
	return i, err == nil && i > 0
}
