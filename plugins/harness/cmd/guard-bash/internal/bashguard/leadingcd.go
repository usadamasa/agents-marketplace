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

// SoleGitDashC は、コマンド全体が `git -C <絶対パス> ...` の単独のコマンドのとき、-C の先を返す。
//
// git はそのディレクトリへ移ってから動くので、`cd <絶対パス> && git ...` と同じ場所のリポジトリを操作する。
// パスの条件は LeadingCd と同じ。ほかのコマンドと並べた形、リダイレクトや代入の付く形は先を決めない。
func SoleGitDashC(file *syntax.File) (dir string, ok bool) {
	if len(file.Stmts) != 1 {
		return "", false
	}
	stmt := file.Stmts[0]
	if stmt.Negated || stmt.Background || stmt.Coprocess || len(stmt.Redirs) > 0 {
		return "", false
	}
	call, isCall := stmt.Cmd.(*syntax.CallExpr)
	if !isCall || len(call.Assigns) > 0 || len(call.Args) < 3 {
		return "", false
	}
	if WordLit(call.Args[0]) != "git" || WordLit(call.Args[1]) != "-C" {
		return "", false
	}
	dir = CallArgs(call)[2]
	if !literalDirRe.MatchString(dir) || filepath.Clean(dir) != dir {
		return "", false
	}
	return dir, true
}

// IsSequence は、コマンド全体が && と ; (改行) だけで順につないだ 2 つ以上のコマンドか。
//
// どの文も書いた順に前から動き、前のコマンドの結果で飛ばされることはあっても、別の文へは分かれない。
func IsSequence(file *syntax.File) bool {
	chained := len(file.Stmts) > 1
	for _, stmt := range file.Stmts {
		head, inChain := andSpineHead(stmt)
		if head == nil {
			return false
		}
		chained = chained || inChain
	}
	return chained
}

// andChainHead は、&& だけでつないだ 1 文の先頭のコマンドを返す。それ以外の形は nil。
func andChainHead(file *syntax.File) *syntax.Stmt {
	if len(file.Stmts) != 1 {
		return nil
	}
	head, chained := andSpineHead(file.Stmts[0])
	if !chained {
		return nil
	}
	return head
}

// andSpineHead は、stmt が && だけでつないだ文か単独のコマンドのとき、先頭のコマンドと、&& があったかを返す。
// 否定、バックグラウンド、|| を含む形は nil。
func andSpineHead(stmt *syntax.Stmt) (head *syntax.Stmt, chained bool) {
	for {
		if stmt.Negated || stmt.Background || stmt.Coprocess {
			return nil, false
		}
		bin, ok := stmt.Cmd.(*syntax.BinaryCmd)
		if !ok {
			return stmt, chained
		}
		if bin.Op != syntax.AndStmt {
			return nil, false
		}
		stmt, chained = bin.X, true
	}
}
