package main

import (
	"slices"
	"strings"
	"testing"
)

func TestExtractFileOpTargets(t *testing.T) {
	home := "/Users/testuser"
	tests := []struct {
		name       string
		command    string
		wantPaths  []string // 置き場の判定に渡すパス
		wantWrites []string // そのうち、書き込み先とみなすパス
		wantNot    []string // どちらにも含んではいけないパス
	}{
		{"cp の宛先", "cp ./a.txt ~/.ssh/authorized_keys", []string{home + "/.ssh/authorized_keys"}, []string{home + "/.ssh/authorized_keys"}, nil},
		{"cp の持ち出し元は読み取り", "cp ~/.zsh_history ./tmp/h", []string{home + "/.zsh_history", "./tmp/h"}, []string{"./tmp/h"}, nil},
		{"cp -r", `cp -r "$HOME/.config" ./tmp/`, []string{home + "/.config"}, nil, nil},
		{"mv は元も書き込み", "mv ~/Downloads/a.pdf ./tmp/", []string{home + "/Downloads/a.pdf"}, []string{home + "/Downloads/a.pdf", "./tmp/"}, nil},
		{"ln -s のリンク先", "ln -s ~/.ssh ./ssh", []string{home + "/.ssh"}, []string{"./ssh"}, nil},
		{"install", "install -m 755 ./bin/x ~/.local/bin/x", []string{home + "/.local/bin/x"}, []string{home + "/.local/bin/x"}, nil},
		{"rsync", "rsync -a ./dist/ ~/Library/x/", []string{home + "/Library/x/"}, []string{home + "/Library/x/"}, nil},
		{"touch", "touch ~/.zshenv", []string{home + "/.zshenv"}, []string{home + "/.zshenv"}, nil},
		{"mkdir -p", "mkdir -p ~/.config/foo", []string{home + "/.config/foo"}, []string{home + "/.config/foo"}, nil},
		{"rm", "rm -f ~/.zsh_history", []string{home + "/.zsh_history"}, []string{home + "/.zsh_history"}, nil},
		{"chmod", "chmod 600 ~/.netrc", []string{home + "/.netrc"}, []string{home + "/.netrc"}, nil},
		{"truncate", "truncate -s 0 ${HOME}/.bash_history", []string{home + "/.bash_history"}, []string{home + "/.bash_history"}, nil},
		{"tee", "echo a | tee -a ~/.zshrc", []string{home + "/.zshrc"}, []string{home + "/.zshrc"}, nil},
		{"dd の of と if", "dd if=$HOME/.netrc of=/tmp/x", []string{home + "/.netrc", "/tmp/x"}, []string{"/tmp/x"}, []string{"if=$HOME/.netrc"}},
		{"dd の of がホーム", "dd if=/dev/zero of=$HOME/.zshrc", []string{home + "/.zshrc"}, []string{home + "/.zshrc"}, nil},
		{"--target-directory=", "cp --target-directory=$HOME/.ssh ./key", []string{home + "/.ssh"}, []string{home + "/.ssh"}, nil},
		{"出力のリダイレクト", "echo a > ~/.zshrc", []string{home + "/.zshrc"}, []string{home + "/.zshrc"}, nil},
		{"追記のリダイレクト", `echo a >> "$HOME/.zprofile"`, []string{home + "/.zprofile"}, []string{home + "/.zprofile"}, nil},
		{"&> のリダイレクト", "task test &> ~/out.log", []string{home + "/out.log"}, []string{home + "/out.log"}, nil},
		{"絶対パス", "cp a " + home + "/.zshrc", []string{home + "/.zshrc"}, []string{home + "/.zshrc"}, nil},
		{"パス付きのコマンド名", "/bin/cp a ~/.zshrc", []string{home + "/.zshrc"}, []string{home + "/.zshrc"}, nil},
		{"bash -c", "bash -c 'cp a ~/.zshrc'", []string{home + "/.zshrc"}, []string{home + "/.zshrc"}, nil},
		{"sudo", "sudo cp a ~/.zshrc", []string{home + "/.zshrc"}, []string{home + "/.zshrc"}, nil},
		{"&& の後ろ", "git status && cp a ~/.zshrc", []string{home + "/.zshrc"}, []string{home + "/.zshrc"}, nil},
		{"許すかは後段が決める", "cp a ~/tmp/a", []string{home + "/tmp/a"}, []string{home + "/tmp/a"}, nil},

		// シェルが展開しない書き出しは、ホームに置き換えない。
		{"単一引用符の $HOME", "cp a '$HOME/.zshrc'", nil, nil, []string{home + "/.zshrc"}},
		{"二重引用符の ~", `touch "~/.zshrc"`, nil, nil, []string{home + "/.zshrc"}},
		{"単一引用符の of=", "dd if=/dev/zero 'of=$HOME/.zshrc'", nil, nil, []string{home + "/.zshrc"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			paths, writes := extractFileOpTargets(tt.command, home)
			for _, want := range tt.wantPaths {
				if !slices.Contains(paths, want) {
					t.Errorf("extractFileOpTargets(%q) の paths = %q, want %q を含む", tt.command, paths, want)
				}
			}
			for _, want := range tt.wantWrites {
				if !slices.Contains(writes, want) {
					t.Errorf("extractFileOpTargets(%q) の writes = %q, want %q を含む", tt.command, writes, want)
				}
			}
			for _, w := range writes {
				if !slices.Contains(paths, w) {
					t.Errorf("extractFileOpTargets(%q) の writes の %q が paths %q に無い", tt.command, w, paths)
				}
			}
			for _, not := range tt.wantNot {
				if slices.Contains(paths, not) || slices.Contains(writes, not) {
					t.Errorf("extractFileOpTargets(%q) = %q, %q, want %q を含まない", tt.command, paths, writes, not)
				}
			}
		})
	}
}

// 持ち出し元は書き込み先に数えない。YAML の置き場から読むだけの cp を、YAML の書き換えとして止めないため。
func TestExtractFileOpTargetsSourceIsNotWrite(t *testing.T) {
	home := "/Users/testuser"
	for _, command := range []string{
		"cp ~/.zsh_history ./tmp/h",
		"ln -s ~/.ssh ./ssh",
		"dd if=$HOME/.netrc of=/tmp/x",
	} {
		_, writes := extractFileOpTargets(command, home)
		for _, w := range writes {
			if strings.HasPrefix(w, home) {
				t.Errorf("extractFileOpTargets(%q) の writes = %q, want ホーム配下を含まない", command, writes)
			}
		}
	}
}

func TestExtractFileOpTargetsNone(t *testing.T) {
	home := "/Users/testuser"
	tests := []struct {
		name    string
		command string
	}{
		{"引数に現れるだけ", `echo "cp a ~/.zshrc"`},
		{"commit のメッセージ", "git commit -m 'rm ~/.zshrc'"},
		{"読むだけのコマンド", "cat ~/.zshrc"},
		{"入力のリダイレクト", "sort < ~/.zsh_history"},
		{"一覧", "ls -l ~/.config"},
		{"fd の複製", "go build ./... 2>&1"},
		{"プロセス置換への出力", "task test > >(head)"},
		{"構文として読めない", `cp a ~/.zshrc "`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			paths, writes := extractFileOpTargets(tt.command, home)
			if len(paths) > 0 || len(writes) > 0 {
				t.Errorf("extractFileOpTargets(%q) = %q, %q, want なし", tt.command, paths, writes)
			}
		})
	}
}
