package main

import (
	"path/filepath"
	"slices"
	"strings"
)

// extractScanTargets はコマンド文字列からファイルシステムスキャン対象パスを抽出する。
// ガード対象コマンド: find, du, tree, ls -R
// 戻り値: チェック対象パスのスライス (スキャンコマンドなしなら nil → 通過)
//
// 構文木と字面の両方を読む。字面の走査は、構文として読めない文字列と、
// シェルへ流し込む heredoc の中身のように、構文木では引数にならない文字列を拾う。
func extractScanTargets(command string, home string) []string {
	commands := syntaxCommands(command, 0)
	for _, seg := range splitCommands(command) {
		commands = append(commands, tokenize(strings.TrimSpace(seg)))
	}

	var targets []string
	for _, args := range commands {
		for _, p := range scanPaths(args, home) {
			if !slices.Contains(targets, p) {
				targets = append(targets, p)
			}
		}
	}
	return targets
}

// scanPaths は 1 つのコマンドの引数からスキャン対象パスを返す。スキャンコマンドでなければ nil。
func scanPaths(args []string, home string) []string {
	if len(args) == 0 {
		return nil
	}
	// パス付きのコマンド名はベース名で比べる
	switch filepath.Base(args[0]) {
	case "find":
		return parseFindPaths(args, home)
	case "du", "tree":
		return parseGenericPaths(args, home)
	case "ls":
		if hasRecursiveFlag(args) {
			return parseGenericPaths(args, home)
		}
	}
	return nil
}

// splitCommands は &&, ||, ;, | で分割して個別コマンドセグメントを返す。
// クォート内の区切り文字は無視する。
func splitCommands(command string) []string {
	var segments []string
	var current strings.Builder
	inSingle := false
	inDouble := false

	for i := 0; i < len(command); i++ {
		ch := command[i]

		// クォート状態の追跡
		if ch == '\'' && !inDouble {
			inSingle = !inSingle
			current.WriteByte(ch)
			continue
		}
		if ch == '"' && !inSingle {
			inDouble = !inDouble
			current.WriteByte(ch)
			continue
		}

		// クォート内なら区切り文字を無視
		if inSingle || inDouble {
			current.WriteByte(ch)
			continue
		}

		// && チェック
		if ch == '&' && i+1 < len(command) && command[i+1] == '&' {
			segments = append(segments, current.String())
			current.Reset()
			i++ // 2文字目をスキップ
			continue
		}

		// || チェック
		if ch == '|' && i+1 < len(command) && command[i+1] == '|' {
			segments = append(segments, current.String())
			current.Reset()
			i++ // 2文字目をスキップ
			continue
		}

		// 単一 | (パイプ)
		if ch == '|' {
			segments = append(segments, current.String())
			current.Reset()
			continue
		}

		// ; (セミコロン)
		if ch == ';' {
			segments = append(segments, current.String())
			current.Reset()
			continue
		}

		current.WriteByte(ch)
	}

	// 最後のセグメント
	if current.Len() > 0 {
		segments = append(segments, current.String())
	}

	return segments
}

// tokenize はクォートを考慮してトークン分割する。
// クォート文字自体は除去される。
func tokenize(s string) []string {
	var tokens []string
	var current strings.Builder
	inSingle := false
	inDouble := false

	for i := 0; i < len(s); i++ {
		ch := s[i]

		if ch == '\'' && !inDouble {
			inSingle = !inSingle
			continue
		}
		if ch == '"' && !inSingle {
			inDouble = !inDouble
			continue
		}

		if ch == ' ' && !inSingle && !inDouble {
			if current.Len() > 0 {
				tokens = append(tokens, current.String())
				current.Reset()
			}
			continue
		}

		current.WriteByte(ch)
	}

	if current.Len() > 0 {
		tokens = append(tokens, current.String())
	}

	return tokens
}

// expandHome は ~ と $HOME をホームディレクトリに展開する。
func expandHome(token string, home string) string {
	if token == "~" {
		return home
	}
	if strings.HasPrefix(token, "~/") {
		return home + token[1:]
	}
	if token == "$HOME" {
		return home
	}
	if strings.HasPrefix(token, "$HOME/") {
		return home + token[5:]
	}
	return token
}

// parseFindPaths は find コマンドからパス引数を抽出する。
// find [path...] [expression] の path 部分 (最初の - や ( や ! の前まで)
func parseFindPaths(tokens []string, home string) []string {
	if len(tokens) < 2 {
		return nil
	}

	var paths []string
	for _, tok := range skipFindGlobalOptions(tokens[1:]) {
		// リダイレクト (2>/dev/null 等) はスキップ
		if isRedirect(tok) {
			continue
		}
		// - で始まるオプション、(、!、\( はパスの終わり
		if strings.HasPrefix(tok, "-") || tok == "(" || tok == "!" || tok == "\\(" {
			break
		}
		paths = append(paths, expandHome(tok, home))
	}

	if len(paths) == 0 {
		return nil
	}
	return paths
}

// skipFindGlobalOptions は、find がパスより前に取るオプション (-H -L -P -O<level> -D <opts>) を飛ばす。
func skipFindGlobalOptions(args []string) []string {
	for len(args) > 0 {
		switch a := args[0]; {
		case a == "-D" && len(args) > 1:
			args = args[2:]
		case a == "-H", a == "-L", a == "-P", strings.HasPrefix(a, "-O"):
			args = args[1:]
		default:
			return args
		}
	}
	return nil
}

// parseGenericPaths は du/tree/ls のようなコマンドからパス引数を抽出する。
// オプション (- で始まるトークン) 以外の引数をパスとして扱う。
func parseGenericPaths(tokens []string, home string) []string {
	if len(tokens) < 2 {
		return nil
	}

	var paths []string
	// tokens[0] はコマンド名なので tokens[1] から開始
	for _, tok := range tokens[1:] {
		// リダイレクト はスキップ
		if isRedirect(tok) {
			continue
		}
		// - で始まるオプションはスキップ
		if strings.HasPrefix(tok, "-") {
			continue
		}
		paths = append(paths, expandHome(tok, home))
	}

	if len(paths) == 0 {
		return nil
	}
	return paths
}

// hasRecursiveFlag は ls コマンドに -R または --recursive フラグがあるか確認する。
func hasRecursiveFlag(tokens []string) bool {
	for _, tok := range tokens[1:] {
		if tok == "--recursive" {
			return true
		}
		// -R を含む短縮オプション (例: -laR, -Rl)
		if strings.HasPrefix(tok, "-") && !strings.HasPrefix(tok, "--") && strings.Contains(tok, "R") {
			return true
		}
	}
	return false
}

// isRedirect はトークンがリダイレクト (例: 2>/dev/null, >/dev/null) かどうか判定する。
func isRedirect(tok string) bool {
	return strings.Contains(tok, ">/") || strings.Contains(tok, ">&")
}
