package main

import (
	"path/filepath"
	"regexp"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// maxNest は `bash -c` / `eval` の文字列を読み直す深さの上限。
const maxNest = 4

// execWrappers は引数に並べたコマンドを実行するコマンド。
var execWrappers = map[string]bool{
	"caffeinate": true, "command": true, "env": true, "exec": true, "nice": true,
	"nohup": true, "stdbuf": true, "sudo": true, "timeout": true, "xargs": true,
}

// shells は `-c` で文字列をコマンドとして実行するシェル。
var shells = map[string]bool{"bash": true, "dash": true, "ksh": true, "sh": true, "zsh": true}

// numericValue は、ラッパーのフラグの値か timeout の時間とみなすトークン。
var numericValue = regexp.MustCompile(`^[0-9.]+[smhd]?$`)

// syntaxCommands はコマンド文字列を bash の構文で読み、簡単コマンドの引数を出現順に返す。
// `bash -c STR` と `eval STR` は STR の中も読む。構文として読めなければ nil。
func syntaxCommands(command string, depth int) [][]string {
	file, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(command), "")
	if err != nil {
		return nil
	}
	var out [][]string
	syntax.Walk(file, func(n syntax.Node) bool {
		call, ok := n.(*syntax.CallExpr)
		if !ok || len(call.Args) == 0 {
			return true
		}
		args := make([]string, len(call.Args))
		for i, w := range call.Args {
			args[i] = wordText(command, w)
		}
		args = unwrap(args)
		if len(args) == 0 {
			return true
		}
		out = append(out, args)
		if script := nestedScript(args); script != "" && depth < maxNest {
			out = append(out, syntaxCommands(script, depth+1)...)
		}
		return true
	})
	return out
}

// unwrap は先頭に並ぶラッパーと、そのフラグ・代入・数値を落とす。
func unwrap(args []string) []string {
	for len(args) > 0 && execWrappers[filepath.Base(args[0])] {
		args = args[1:]
		for len(args) > 0 && (strings.HasPrefix(args[0], "-") || strings.Contains(args[0], "=") || numericValue.MatchString(args[0])) {
			args = args[1:]
		}
	}
	return args
}

// nestedScript は args が文字列をコマンドとして実行する形なら、その文字列を返す。
func nestedScript(args []string) string {
	name := filepath.Base(args[0])
	if name == "eval" {
		return strings.Join(args[1:], " ")
	}
	if !shells[name] {
		return ""
	}
	for i, a := range args[1:] {
		if strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.Contains(a, "c") && i+2 < len(args) {
			return args[i+2]
		}
	}
	return ""
}

// wordText は語のクォートとエスケープを外した文字列を返す。
// ホームは expandHome が読む `$HOME` に揃え、ほかの展開は字面のまま残す。
func wordText(src string, w *syntax.Word) string {
	var b strings.Builder
	writeParts(&b, src, w.Parts, false)
	return b.String()
}

func writeParts(b *strings.Builder, src string, parts []syntax.WordPart, quoted bool) {
	for _, part := range parts {
		switch p := part.(type) {
		case *syntax.Lit:
			b.WriteString(unescape(p.Value, quoted))
		case *syntax.SglQuoted:
			b.WriteString(p.Value)
		case *syntax.DblQuoted:
			writeParts(b, src, p.Parts, true)
		default:
			text := src[part.Pos().Offset():part.End().Offset()]
			if text == "${HOME}" {
				text = "$HOME"
			}
			b.WriteString(text)
		}
	}
}

// unescape はバックスラッシュのエスケープを外す。二重引用符の中では一部の文字の前だけが対象になる。
func unescape(s string, quoted bool) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) && (!quoted || strings.IndexByte("$`\"\\\n", s[i+1]) >= 0) {
			i++
			if s[i] == '\n' {
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
