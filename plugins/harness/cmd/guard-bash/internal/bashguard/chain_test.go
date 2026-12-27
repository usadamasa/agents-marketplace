package bashguard

import (
	"slices"
	"testing"
)

// CommandArgs は chain・subshell・置換の中まで、簡単コマンドを出現順に並べる。
// コマンド名は架空のものにする (判定ルールの変更に左右されないため)。
func TestCommandArgs(t *testing.T) {
	tests := []struct {
		name string
		cmd  string
		want [][]string
	}{
		{"単独", "a x y", [][]string{{"a", "x", "y"}}},
		{"空文字列", "", nil},
		{"&& と ||", "a && b || c", [][]string{{"a"}, {"b"}, {"c"}}},
		{"; とパイプ", "a ; b | c", [][]string{{"a"}, {"b"}, {"c"}}},
		{"改行", "a\nb", [][]string{{"a"}, {"b"}}},
		{"バックグラウンド", "a &", [][]string{{"a"}}},
		{"subshell", "(cd d && a)", [][]string{{"cd", "d"}, {"a"}}},
		{"クォートの中のセパレータは分けない", "a 'x && y'", [][]string{{"a", "x && y"}}},
		{"コマンド置換の中", "a --opt=$(b c)", [][]string{{"a", ""}, {"b", "c"}}},
		{"プロセス置換の中", "a <(b)", [][]string{{"a", ""}, {"b"}}},
		{"パスはコマンド名に", "/usr/bin/a x", [][]string{{"a", "x"}}},

		// シェルへ文字列で渡したコマンドは再解析する
		{"bash -c", "bash -c 'a && b'", [][]string{{"bash", "-c", "a && b"}, {"a"}, {"b"}}},
		{"束ねた -ec", "sh -ec 'a'", [][]string{{"sh", "-ec", "a"}, {"a"}}},
		{"eval", "eval a x", [][]string{{"eval", "a", "x"}, {"a", "x"}}},
		{"入れ子", `bash -c "sh -c 'a'"`, [][]string{{"bash", "-c", "sh -c 'a'"}, {"sh", "-c", "a"}, {"a"}}},
		{"展開を含む文字列は辿らない", `bash -c "$X"`, [][]string{{"bash", "-c", ""}}},
		{"-c の無いシェル", "bash s.sh", [][]string{{"bash", "s.sh"}}},
		{"ラッパーの後ろのシェル", "xargs -I{} sh -c 'a {}'", [][]string{{"xargs", "-I{}", "sh", "-c", "a {}"}, {"a", "{}"}}},
		{"ラッパーの後ろの eval", "env X=1 eval a x", [][]string{{"env", "X=1", "eval", "a", "x"}, {"a", "x"}}},
		{"ラッパーの引数に現れたシェル名を飛ばす", `find . -name sh -exec bash -c 'a' \;`, [][]string{{"find", ".", "-name", "sh", "-exec", "bash", "-c", "a", `\;`}, {"bash"}, {"a"}}},
		{"env -S の文字列", "env -S 'a x'", [][]string{{"env", "-S", "a x"}, {"a", "x"}}},
		{"env -S に続けた文字列", "env '-Sa x'", [][]string{{"env", "-Sa x"}, {"a", "x"}}},
		{"env --split-string=", "env '--split-string=a x'", [][]string{{"env", "--split-string=a x"}, {"a", "x"}}},
		{"env --split-string", "env --split-string 'a x'", [][]string{{"env", "--split-string", "a x"}, {"a", "x"}}},
		{"env -u の値の後ろの -S", "env -u X -S 'a x'", [][]string{{"env", "-u", "X", "-S", "a x"}, {"a", "x"}}},
		{"env --unset の値の後ろの -S", "env --unset X -S 'a x'", [][]string{{"env", "--unset", "X", "-S", "a x"}, {"a", "x"}}},
		{"env の束ねた -iS", "env -iS 'a x'", [][]string{{"env", "-iS", "a x"}, {"a", "x"}}},
		{"env --split-string の短縮", "env --split 'a x'", [][]string{{"env", "--split", "a x"}, {"a", "x"}}},
		{"env のコマンドの後ろの -S は文字列ではない", "env a -S 'b x'", [][]string{{"env", "a", "-S", "b x"}}},
		{"builtin の後ろの eval", "builtin eval a x", [][]string{{"builtin", "eval", "a", "x"}, {"a", "x"}}},

		// 同じコマンドの中で定義した関数は、呼び出しの引数を本体に当てはめた形も並べる
		{"関数の \"$@\"", `f() { a "$@"; }; f x y`, [][]string{{"a", ""}, {"f", "x", "y"}, {"a", "x", "y"}}},
		{"関数の $1 と ${2}", "f() { a $1 -b ${2}; }; f x y", [][]string{{"a", "", "-b", ""}, {"f", "x", "y"}, {"a", "x", "-b", "y"}}},
		{"無い位置引数は消える", "f() { a $1 $2; }; f x", [][]string{{"a", "", ""}, {"f", "x"}, {"a", "x"}}},
		{"語の途中の位置引数", `f() { a "p/$1" --k=$2; }; f x y`, [][]string{{"a", "", ""}, {"f", "x", "y"}, {"a", "p/x", "--k=y"}}},
		{"引数をコマンドとして実行する関数", `f() { "$@"; }; f a x`, [][]string{{""}, {"f", "a", "x"}, {"a", "x"}}},
		{"位置引数のコマンド名はベース名", `f() { "$@"; }; f /bin/a x`, [][]string{{""}, {"f", "/bin/a", "x"}, {"a", "x"}}},
		{"shift の後ろの \"$@\"", `f() { shift; "$@"; }; f x a`, [][]string{{"shift"}, {""}, {"f", "x", "a"}, {"x", "a"}, {"a"}}},
		{"切り出した ${@:2}", `f() { "${@:2}"; }; f x a`, [][]string{{""}, {"f", "x", "a"}, {"x", "a"}, {"a"}}},
		{"関数の中の bash -c", `f() { bash -c "$1"; }; f 'a x'`, [][]string{{"bash", "-c", ""}, {"f", "a x"}, {"bash", "-c", "a x"}, {"a", "x"}}},
		{"関数から関数を呼ぶ", `g() { a "$@"; }; f() { g "$@"; }; f x`, [][]string{{"a", ""}, {"g", ""}, {"f", "x"}, {"g", "x"}, {"a", "x"}}},
		{"呼び出しの後ろで定義した関数", `f x; f() { a "$@"; }`, [][]string{{"f", "x"}, {"a", "x"}, {"a", ""}}},
		{"再帰する関数で止まる", `f() { shift; f "$@"; }; f x`, [][]string{{"shift"}, {"f", ""}, {"f"}, {"f", "x"}}},
		{"位置引数を使わない関数は定義の側だけ", "f() { a x; }; f y", [][]string{{"a", "x"}, {"f", "y"}}},
		{"引数の展開は決まらないまま", `f() { a "$@"; }; f "$X"`, [][]string{{"a", ""}, {"f", ""}}},
		{"ラッパーでない先頭はシェルを探さない", "echo sh -c 'a'", [][]string{{"echo", "sh", "-c", "a"}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			file, err := Parse(tc.cmd)
			if err != nil {
				t.Fatalf("Parse(%q): %v", tc.cmd, err)
			}
			if got := CommandArgs(file); !slices.EqualFunc(got, tc.want, slices.Equal) {
				t.Errorf("CommandArgs(%q) = %q, want %q", tc.cmd, got, tc.want)
			}
		})
	}
}
