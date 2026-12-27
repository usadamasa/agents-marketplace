package bashguard

import (
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// ChangesDir は、argv がカレントディレクトリを変えるか、別のディレクトリでコマンドを実行する形か。
// args[0] はコマンド名 (CallArgs と同じ)。
func ChangesDir(args []string) bool {
	if len(args) == 0 {
		return false
	}
	switch args[0] {
	case "cd", "pushd", "popd":
		return true
	case "builtin", "command":
		i := slices.IndexFunc(args[1:], func(a string) bool { return !strings.HasPrefix(a, "-") })
		if i < 0 || slices.Contains(args[1:1+i], "-v") || slices.Contains(args[1:1+i], "-V") {
			return false
		}
		return ChangesDir(args[1+i:])
	case "find":
		return slices.Contains(args, "-execdir") || slices.Contains(args, "-okdir")
	}
	if !execWrappers[args[0]] {
		return false
	}
	for i, a := range args {
		if a == "env" && envChangesDir(args[i+1:]) {
			return true
		}
	}
	return false
}

// envChangesDir は env の引数が -C / --chdir (短縮、束ねた形を含む) を持つか。
func envChangesDir(args []string) bool {
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			return false
		case strings.HasPrefix(a, "--"):
			name, _, hasValue := strings.Cut(a, "=")
			if strings.HasPrefix("--chdir", name) {
				return true
			}
			if !hasValue && strings.HasPrefix("--unset", name) {
				i++
			}
		case strings.HasPrefix(a, "-"):
			v := strings.IndexAny(a, envShortValueFlags+"S")
			if v < 0 {
				continue
			}
			if a[v] == 'C' {
				return true
			}
			if v == len(a)-1 {
				i++
			}
		case !strings.Contains(a, "="):
			return false
		}
	}
	return false
}

// RunsOutOfOrder は、書いた順と違う順に実行されうる構文 (関数の定義、ループ) があるか。
// `bash -c` と eval の文字列の中も見る。
func RunsOutOfOrder(file *syntax.File) bool { return runsOutOfOrder(file, 0) }

func runsOutOfOrder(file *syntax.File, depth int) bool {
	found := false
	syntax.Walk(file, func(n syntax.Node) bool {
		switch n := n.(type) {
		case *syntax.FuncDecl, *syntax.ForClause, *syntax.WhileClause:
			found = true
		case *syntax.CallExpr:
			if depth >= MaxNest {
				break
			}
			for _, script := range NestedScripts(CallArgs(n)) {
				if f, err := Parse(script); err == nil && runsOutOfOrder(f, depth+1) {
					found = true
				}
			}
		}
		return !found
	})
	return found
}
