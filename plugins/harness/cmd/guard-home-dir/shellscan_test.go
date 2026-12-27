package main

import (
	"slices"
	"strings"
	"testing"
)

// 空白と `&&` `|` `;` だけで区切る読み方では、コマンドの先頭にスキャンコマンドが来ない形。
func TestExtractScanTargetsShellSyntax(t *testing.T) {
	home := "/Users/testuser"
	tests := []struct {
		name    string
		command string
		want    []string
	}{
		{"改行の後ろ", "echo a\nfind ~", []string{home}},
		{"& の後ろ", "sleep 1 & find ~", []string{home}},
		{"subshell", "(find ~)", []string{home}},
		{"ブロック", "{ find ~; }", []string{home}},
		{"コマンド置換", `echo "$(find ~)"`, []string{home}},
		{"if の中", "if true; then find ~; fi", []string{home}},
		{"関数の中", "f() { find ~; }; f", []string{home}},
		{"代入の前置き", "LC_ALL=C find ~", []string{home}},
		{"time", "time find ~", []string{home}},
		{"command", "command find ~", []string{home}},
		{"env と timeout", "env A=1 timeout 5s find ~", []string{home}},
		{"nice の値", "nice -n 10 du -sh ~", []string{home}},
		{"bash -c", "bash -c 'find ~'", []string{home}},
		{"bash -lc", `bash -lc "du -sh $HOME"`, []string{home}},
		{"eval", "eval 'find ~'", []string{home}},
		{"タブ区切り", "find\t~", []string{home}},
		{"継続行", "find \\\n  ~", []string{home}},
		{"バックスラッシュ付きのコマンド名", `\find ~`, []string{home}},
		{"${HOME}", "find ${HOME}", []string{home}},
		{"引用符の中の ${HOME}", `find "${HOME}/Documents"`, []string{home + "/Documents"}},
		{"コメントの引用符の後ろ", "# don't\nfind ~", []string{home}},
		{"エスケープした引用符の後ろ", `echo it\'s; find ~`, []string{home}},
		{"空白の無いリダイレクト", "ls -R ~/Documents>/tmp/x", []string{home + "/Documents"}},
		{"find -L", "find -L ~ -name x", []string{home}},
		{"find -H -O3", "find -H -O3 ~", []string{home}},
		{"find -D の値", "find -D tree ~", []string{home}},

		// 構文として読めない形でも、字面の走査は残る。
		{"構文エラー", "find ~ && (", []string{home}},

		{"引数に現れるだけ", "echo 'find ~'", nil},
		{"commit のメッセージ", "git commit -m 'a\nfind ~'", nil},
		{"別のコマンドの引数", "timeout 5 rg find ~/notes", nil},
		{"command -v", "command -v find", nil},
		{"再帰しない ls", "(ls ~)", nil},
		{"cwd の find", "(find . -name x)", []string{"."}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := extractScanTargets(tt.command, home)
			if len(tt.want) == 0 && len(got) > 0 {
				t.Errorf("extractScanTargets(%q) = %q, want なし", tt.command, got)
			}
			// 字面の走査が `${HOME}` のような読み残しを足すことがあるので、含むかだけを見る。
			for _, want := range tt.want {
				if !slices.Contains(got, want) {
					t.Errorf("extractScanTargets(%q) = %q, want %q を含む", tt.command, got, want)
				}
			}
		})
	}
}

// hook の入口まで通して、改行の後ろのスキャンが deny になることを見る。
func TestRunDeniesScanAfterNewline(t *testing.T) {
	home := t.TempDir()
	in := `{"tool_name":"Bash","cwd":"/usr","tool_input":{"command":"echo a\nfind ~"}}`
	var out strings.Builder
	if err := run(strings.NewReader(in), &out, home, func(string) string { return "" }); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"permissionDecision":"deny"`) {
		t.Errorf("deny を期待したが %q", out.String())
	}
}
