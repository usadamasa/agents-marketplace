package main

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestExtractReadTargets(t *testing.T) {
	home := "/Users/testuser"
	tests := []struct {
		name    string
		command string
		want    []string // 含むべきパス
		wantNot []string // 含んではいけないパス
	}{
		{"cat", "cat ~/.zsh_history", []string{home + "/.zsh_history"}, nil},
		{"パス付きのコマンド名", "/bin/cat ~/.zshrc", []string{home + "/.zshrc"}, nil},
		{"オプションの値の後ろ", "head -n 5 ~/.config/x.toml", []string{home + "/.config/x.toml"}, nil},
		{"二重引用符の $HOME", `tail -3 "$HOME/.bash_history"`, []string{home + "/.bash_history"}, nil},
		{"二重引用符の ${HOME}", `cat "${HOME}/.zshrc"`, []string{home + "/.zshrc"}, nil},
		{"絶対パス", "cat " + home + "/.zshrc", []string{home + "/.zshrc"}, nil},
		{"検索先のディレクトリ", "rg -n token ~/.config", []string{home + "/.config"}, nil},
		{"ホームそのものの検索", "grep -r token ~", []string{home}, nil},
		{"jq", "jq . ~/.cache/orm/cookies.json", []string{home + "/.cache/orm/cookies.json"}, nil},
		{"複数のファイル", "diff ~/.zshrc ~/.zprofile", []string{home + "/.zshrc", home + "/.zprofile"}, nil},
		{"&& とパイプ", "git status && tail -3 ~/.bash_history | wc -l", []string{home + "/.bash_history"}, nil},
		{"bash -c", "bash -c 'cat ~/.netrc'", []string{home + "/.netrc"}, nil},
		{"timeout", "timeout 5 sed -n 1,3p ~/.gitconfig", []string{home + "/.gitconfig"}, nil},
		{"コマンド置換", `echo "$(cat ~/.zshrc)"`, []string{home + "/.zshrc"}, nil},
		{"入力のリダイレクト", "sort < ~/.zsh_history", []string{home + "/.zsh_history"}, nil},
		{"ループへの入力のリダイレクト", "while read -r l; do :; done < ~/.zsh_history", []string{home + "/.zsh_history"}, nil},
		{"許すかは後段が決める", "cat ~/src/a.go", []string{home + "/src/a.go"}, nil},

		// 引用符の中の ~ と、単一引用符の中の $HOME は、シェルが展開しない。検索のパターンに書いた字面を止めない。
		{"検索パターンの ~", "rg -n '~/.cache' docs", []string{"docs"}, []string{home + "/.cache"}},
		{"二重引用符の ~", `grep "~/.config" README.md`, nil, []string{home + "/.config"}},
		{"単一引用符の $HOME", "cat '$HOME/.zshrc'", nil, []string{home + "/.zshrc"}},
		{"ほかのユーザーの ~", "cat ~other/.zshrc", nil, []string{home + "/.zshrc", home}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := extractReadTargets(tt.command, home)
			for _, want := range tt.want {
				if !slices.Contains(got, want) {
					t.Errorf("extractReadTargets(%q) = %q, want %q を含む", tt.command, got, want)
				}
			}
			for _, not := range tt.wantNot {
				if slices.Contains(got, not) {
					t.Errorf("extractReadTargets(%q) = %q, want %q を含まない", tt.command, got, not)
				}
			}
		})
	}
}

func TestExtractReadTargetsNone(t *testing.T) {
	home := "/Users/testuser"
	tests := []struct {
		name    string
		command string
	}{
		{"引数に現れるだけ", `echo "cat ~/.zshrc"`},
		{"commit のメッセージ", "git commit -m 'cat ~/.zshrc'"},
		{"再帰しない ls", "ls -l ~/.config"},
		{"実行するだけ", "~/.cache/agents-daemon/bin/agents-daemon update"},
		{"出力のリダイレクト", "echo a > ~/tmp/out.txt"},
		{"command -v", "command -v cat"},
		{"構文として読めない", `cat ~/.zshrc "`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := extractReadTargets(tt.command, home); len(got) > 0 {
				t.Errorf("extractReadTargets(%q) = %q, want なし", tt.command, got)
			}
		})
	}
}

// hook の入口まで通して、Bash の読み取りが Read ツールと同じ置き場の判定を受けることを見る。
func TestRunBashRead(t *testing.T) {
	home := t.TempDir()
	tests := []struct {
		name     string
		command  string
		wantDeny bool
	}{
		{"許していない置き場の cat", "cat ~/.zsh_history", true},
		{"許していない置き場の rg", "rg -n token ~/.config", true},
		{"~/.claude の cat", "cat ~/.claude/settings.json", false},
		{"cwd の相対パス", "cat README.md", false},
		{"ホームの外", "cat /etc/hosts", false},
		{"検索パターンの ~", "rg -n '~/.cache' .", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in, err := json.Marshal(map[string]any{
				"tool_name":  "Bash",
				"cwd":        "/usr",
				"tool_input": map[string]any{"command": tt.command},
			})
			if err != nil {
				t.Fatal(err)
			}
			var out strings.Builder
			if err := run(strings.NewReader(string(in)), &out, home, func(string) string { return "" }); err != nil {
				t.Fatal(err)
			}
			denied := strings.Contains(out.String(), `"permissionDecision":"deny"`)
			if denied != tt.wantDeny {
				t.Errorf("command %q: deny = %v, want %v (出力 %q)", tt.command, denied, tt.wantDeny, out.String())
			}
		})
	}
}
