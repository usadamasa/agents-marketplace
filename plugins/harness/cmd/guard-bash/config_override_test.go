package main

import (
	"os"
	"strings"
	"testing"
)

// git の hook の置き場と curl の設定を差し替える形は、差し替えた中身が guard から見えない。
func TestRunConfigOverrides(t *testing.T) {
	repo := t.TempDir()
	initRepo(t, repo, map[string]string{"origin": projectRemote})
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)

	tests := []struct {
		name    string
		command string
		want    string // 空なら通過
	}{
		{"-c core.hooksPath", "git -c core.hooksPath=/dev/null status", "deny"},
		{"大文字小文字の違い", "git -c CORE.HOOKSPATH=/dev/null status", "deny"},
		{"ほかのグローバルオプションの後ろ", "git -C . --no-pager -c user.name=x -c core.hooksPath=/dev/null status", "deny"},
		{"値が展開", "git -c core.hooksPath=$PWD/x status", "deny"},
		{"引用符の中の展開", "git -c 'core.hooksPath='$PWD status", "deny"},
		{"--config-env", "git --config-env=core.hooksPath=X status", "deny"},
		{"--config-env の値が次の語", "git --config-env core.hooksPath=X status", "deny"},
		{"ラッパーの後ろ", "timeout 5 git -c core.hooksPath=/dev/null status", "deny"},
		{"bash -c の中", "bash -c 'git -c core.hooksPath=/dev/null status'", "deny"},
		{"ラッパーの後ろの bash -c の中", "timeout 5 bash -c 'git -c core.hooksPath=/dev/null status'", "deny"},
		// この表のコマンドは hook の入力の JSON へそのまま埋めるので、二重引用符を書かない。
		{"関数の引数で渡す -c", `g() { git $@; }; g -c core.hooksPath=/dev/null status`, "deny"},
		{"関数の引数で渡す config の書き込み", `g() { git $@; }; g config core.hooksPath /dev/null`, "deny"},
		{"関数の位置引数で渡す key", `g() { git -c $1 status; }; g core.hooksPath=/dev/null`, "deny"},
		{"関数の引数で渡す config の読み取り", `g() { git $@; }; g config --get core.hooksPath`, ""},
		{"関数の引数で渡す別のキー", `g() { git $@; }; g -c core.editor=true status`, ""},
		{"GIT_CONFIG_KEY_<n>", "GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=core.hooksPath GIT_CONFIG_VALUE_0=/dev/null git status", "deny"},
		{"env の GIT_CONFIG_KEY_<n>", "env GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=core.hookspath GIT_CONFIG_VALUE_0=x git status", "deny"},
		{"GIT_CONFIG_PARAMETERS", "GIT_CONFIG_PARAMETERS=core.hooksPath=x git status", "deny"},
		{"-C の後ろの config の書き込み", "git -C . config core.hooksPath /dev/null", "deny"},
		{"-C の後ろの config set", "git -C . config set core.hooksPath /dev/null", "deny"},
		{"-C の後ろの config --unset", "git -C . config --unset core.hooksPath", "deny"},
		{"config の読み取り", "git config core.hooksPath", ""},
		{"-C の後ろの config --get", "git -C . config --get core.hooksPath", ""},
		{"-C の後ろの config get", "git -C . config get core.hooksPath", ""},
		{"別のキーの -c", "git -c core.editor=true status", ""},
		{"別のキーの GIT_CONFIG_KEY_<n>", "GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=core.pager GIT_CONFIG_VALUE_0=cat git status", ""},
		{"文字列としての言及", "git log --grep core.hooksPath=x", ""},
		{"別のコマンドの引数", "rg core.hooksPath= .", ""},

		{"CURL_HOME の前置き", "CURL_HOME=./tmp curl https://example.com/", "deny"},
		{"env の CURL_HOME", "env CURL_HOME=./tmp curl https://example.com/", "deny"},
		{"export した CURL_HOME", "export CURL_HOME=./tmp; curl https://example.com/", "deny"},
		{"HOME の前置き", "HOME=./tmp curl https://example.com/", "ask"},
		{"XDG_CONFIG_HOME の前置き", "XDG_CONFIG_HOME=./tmp curl https://example.com/", "ask"},
		{"HOME を変えたシェルの中の curl", "HOME=./tmp bash -c 'curl https://example.com/'", "ask"},
		{"HOME の確認より後ろの deny", "HOME=./tmp curl https://example.com/; gcloud auth login", "deny"},
		{"curl の無い HOME", "HOME=./tmp go version", ""},
		{"curl の無い XDG_CONFIG_HOME", "XDG_CONFIG_HOME=./tmp git status", ""},
		{"素の curl", "curl -fsSL https://example.com/", ""},
		{"関係の無い代入の curl", "LC_ALL=C curl https://example.com/", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := runOptIn(t, repo, repo, tc.command)
			if tc.want == "" {
				if got != "" {
					t.Errorf("出力なしを期待したが %q", got)
				}
				return
			}
			if !strings.Contains(got, `"permissionDecision":"`+tc.want+`"`) {
				t.Errorf("%s を期待したが %q", tc.want, got)
			}
		})
	}
}
