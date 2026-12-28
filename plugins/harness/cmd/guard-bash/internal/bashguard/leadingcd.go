package bashguard

import (
	"path/filepath"
	"regexp"

	"mvdan.cc/sh/v3/syntax"
)

// literalDirRe は、シェルの展開を受けないと字面で決まる絶対パス。
var literalDirRe = regexp.MustCompile(`^(/[A-Za-z0-9._@+-]+)+$`)

// LeadingCd は、コマンド全体が `cd <絶対パス> && ...` の 1 文のとき、その行き先を返す。
//
// && だけでつないだ 1 文なら、cd が失敗すると後ろは動かない。後ろのコマンドは必ず行き先で始まる。
// パスが展開を含む形、`..` を含む形、cd にフラグやリダイレクトの付く形は行き先を決めない。
func LeadingCd(file *syntax.File) (dir string, ok bool) {
	first := andChainHead(file)
	if first == nil || len(first.Redirs) > 0 {
		return "", false
	}
	call, isCall := first.Cmd.(*syntax.CallExpr)
	if !isCall || len(call.Assigns) > 0 {
		return "", false
	}
	args := CallArgs(call)
	if len(args) != 2 || WordLit(call.Args[0]) != "cd" || !literalDirRe.MatchString(args[1]) || filepath.Clean(args[1]) != args[1] {
		return "", false
	}
	return args[1], true
}

// IsAndChain は、コマンド全体が && でつないだ 1 文か。
func IsAndChain(file *syntax.File) bool { return andChainHead(file) != nil }

// andChainHead は、&& だけでつないだ 1 文の先頭のコマンドを返す。それ以外の形は nil。
func andChainHead(file *syntax.File) *syntax.Stmt {
	if len(file.Stmts) != 1 {
		return nil
	}
	stmt, chained := file.Stmts[0], false
	for {
		if stmt.Negated || stmt.Background || stmt.Coprocess {
			return nil
		}
		bin, ok := stmt.Cmd.(*syntax.BinaryCmd)
		if !ok {
			break
		}
		if bin.Op != syntax.AndStmt {
			return nil
		}
		stmt, chained = bin.X, true
	}
	if !chained {
		return nil
	}
	return stmt
}
