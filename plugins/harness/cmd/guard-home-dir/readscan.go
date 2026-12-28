package main

import (
	"path/filepath"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// readCommands は、引数に並べたファイルの中身を出力へ流すコマンド。
// 一覧だけを出す ls と、中身を出さない cp・mv・wc は入れない。
var readCommands = map[string]bool{
	"cat": true, "bat": true, "head": true, "tail": true, "less": true, "more": true,
	"nl": true, "tac": true, "strings": true, "xxd": true, "hexdump": true, "od": true, "base64": true,
	"grep": true, "egrep": true, "fgrep": true, "rg": true, "ag": true,
	"sed": true, "awk": true, "gawk": true, "cut": true, "sort": true, "uniq": true,
	"jq": true, "yq": true, "diff": true,
}

// extractReadTargets は、ファイルの中身を読むコマンド (readCommands) の引数と、入力のリダイレクト元を返す。
// 構文として読めないコマンドは対象にしない。字面の走査は、検索のパターンに書いたホームのパスまで拾うため。
func extractReadTargets(command string, home string) []string {
	return readTargets(command, home, 0)
}

func readTargets(command string, home string, depth int) []string {
	file, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(command), "")
	if err != nil {
		return nil
	}
	var targets []string
	add := func(p string) {
		if !slices.Contains(targets, p) {
			targets = append(targets, p)
		}
	}
	syntax.Walk(file, func(n syntax.Node) bool {
		switch node := n.(type) {
		case *syntax.Redirect:
			if node.Op == syntax.RdrIn && node.Word != nil {
				add(homePath(command, node.Word, home))
			}
		case *syntax.CallExpr:
			if len(node.Args) == 0 {
				return true
			}
			texts := make([]string, len(node.Args))
			for i, w := range node.Args {
				texts[i] = wordText(command, w)
			}
			args := unwrap(texts)
			if len(args) == 0 {
				return true
			}
			if script := nestedScript(args); script != "" && depth < maxNest {
				for _, p := range readTargets(script, home, depth+1) {
					add(p)
				}
			}
			if !readCommands[filepath.Base(args[0])] {
				return true
			}
			// unwrap は先頭だけを落とすので、残った引数は node.Args の末尾に対応する。
			words := node.Args[len(node.Args)-len(args):]
			for i, arg := range args[1:] {
				if strings.HasPrefix(arg, "-") {
					continue
				}
				add(homePath(command, words[i+1], home))
			}
		}
		return true
	})
	return targets
}

// homePath は語をパスとして読み、シェルがホームへ展開する書き出しをホームに置き換える。
// 展開するのは、引用符の外の `~` `~/` と、単一引用符の外の `$HOME` `${HOME}`。
func homePath(src string, w *syntax.Word, home string) string {
	text := wordText(src, w)
	if len(w.Parts) == 0 {
		return text
	}
	first := w.Parts[0]
	if dq, ok := first.(*syntax.DblQuoted); ok {
		if len(dq.Parts) == 0 || !isHomeParam(dq.Parts[0]) {
			return text
		}
		return expandHome(text, home)
	}
	if lit, ok := first.(*syntax.Lit); ok {
		if lit.Value == "~" || strings.HasPrefix(lit.Value, "~/") {
			return expandHome(text, home)
		}
		return text
	}
	if isHomeParam(first) {
		return expandHome(text, home)
	}
	return text
}

// isHomeParam は part が `$HOME` か `${HOME}` かを返す。
func isHomeParam(part syntax.WordPart) bool {
	p, ok := part.(*syntax.ParamExp)
	if !ok || p.Param == nil || p.Param.Value != "HOME" {
		return false
	}
	return !p.Excl && !p.Length && !p.Width && p.Index == nil && p.Slice == nil && p.Repl == nil && p.Exp == nil
}
