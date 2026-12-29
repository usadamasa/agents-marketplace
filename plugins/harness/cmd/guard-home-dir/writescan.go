package main

import (
	"path/filepath"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// fileOpCommands は、引数に並べたパスへ書く・消す・移すコマンド。
// 値が true のコマンドは最後の引数だけが宛先で、手前の引数は持ち出し元 (読み取り) になる。
// false のコマンドは、どの引数も書き込み先とみなす。
var fileOpCommands = map[string]bool{
	"cp": true, "ln": true, "install": true, "rsync": true,
	"mv": false, "touch": false, "mkdir": false, "rmdir": false, "rm": false, "unlink": false,
	"chmod": false, "chown": false, "chgrp": false, "truncate": false, "tee": false, "dd": false,
}

// extractFileOpTargets は、ファイルを書く・消す・移すコマンド (fileOpCommands) の引数と、
// 出力のリダイレクト先を返す。paths は置き場の判定に渡すパスの全部で、writes はそのうちの書き込み先。
// 構文として読めないコマンドは対象にしない。
func extractFileOpTargets(command string, home string) (paths []string, writes []string) {
	return fileOpTargets(command, home, 0)
}

func fileOpTargets(command string, home string, depth int) (paths []string, writes []string) {
	file, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(command), "")
	if err != nil {
		return nil, nil
	}
	add := func(p string, write bool) {
		if !slices.Contains(paths, p) {
			paths = append(paths, p)
		}
		if write && !slices.Contains(writes, p) {
			writes = append(writes, p)
		}
	}
	syntax.Walk(file, func(n syntax.Node) bool {
		switch node := n.(type) {
		case *syntax.Redirect:
			if isFileOutput(node) {
				add(homePath(command, node.Word, home), true)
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
				p, w := fileOpTargets(script, home, depth+1)
				for _, x := range p {
					add(x, slices.Contains(w, x))
				}
			}
			name := filepath.Base(args[0])
			destLast, ok := fileOpCommands[name]
			if !ok {
				return true
			}
			// unwrap は先頭だけを落とすので、残った引数は node.Args の末尾に対応する。
			words := node.Args[len(node.Args)-len(args):]
			last := lastPositional(args)
			for i, arg := range args[1:] {
				word := words[i+1]
				if key, value, ok := assignedPath(command, word, home); ok {
					// dd の if= は読み取り元。ほかの `key=path` (dd の of=、--target-directory=) は書き込み先。
					add(value, key != "if")
					continue
				}
				if strings.HasPrefix(arg, "-") {
					continue
				}
				add(homePath(command, word, home), !destLast || i+1 == last)
			}
		}
		return true
	})
	return paths, writes
}

// isFileOutput は r がファイルへの出力かを返す。fd の複製 (`2>&1`) とプロセス置換 (`> >(cmd)`) は含めない。
func isFileOutput(r *syntax.Redirect) bool {
	switch r.Op {
	case syntax.RdrOut, syntax.AppOut, syntax.RdrAll, syntax.AppAll, syntax.RdrClob, syntax.RdrInOut:
	default:
		return false
	}
	if r.Word == nil {
		return false
	}
	for _, part := range r.Word.Parts {
		if _, ok := part.(*syntax.ProcSubst); ok {
			return false
		}
	}
	return true
}

// lastPositional は、`-` で始まらず `key=value` でもない最後の引数の位置を返す。無ければ -1。
func lastPositional(args []string) int {
	for i := len(args) - 1; i >= 1; i-- {
		if !strings.HasPrefix(args[i], "-") && !strings.Contains(args[i], "=") {
			return i
		}
	}
	return -1
}

// assignedPath は語が引用符の外の `key=` で始まるとき、key (先頭の `-` を除く) と、続くパスを返す。
// パスは `=` の直後がシェルの展開する `$HOME` `${HOME}` ならホームに置き換える。
// `=` の後ろの `~` は、コマンドの引数ではシェルが展開しないので置き換えない。
func assignedPath(src string, w *syntax.Word, home string) (key string, value string, ok bool) {
	if len(w.Parts) == 0 {
		return "", "", false
	}
	lit, isLit := w.Parts[0].(*syntax.Lit)
	if !isLit {
		return "", "", false
	}
	k, v, found := strings.Cut(lit.Value, "=")
	if !found || k == "" {
		return "", "", false
	}
	rest := &syntax.Word{Parts: w.Parts[1:]}
	text := v + wordText(src, rest)
	if text == "" {
		return "", "", false
	}
	if v == "" && len(rest.Parts) > 0 {
		if homePath(src, rest, home) != wordText(src, rest) {
			text = expandHome(text, home)
		}
	}
	return strings.TrimLeft(k, "-"), text, true
}
