package main

import (
	"strings"
	"testing"
)

// コマンドの動くディレクトリが変わりうる形では、cwd のリポジトリへの照会を止めて ask に落とす。
func TestRunStopsLookupWhenDirectoryMayChange(t *testing.T) {
	repo := t.TempDir()
	initRepo(t, repo, map[string]string{"origin": projectRemote})
	gitRun(t, repo, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "init")

	tests := []struct {
		name    string
		command string
		// wantPass が true なら「出力なし = 通過」、false なら ask を期待する
		wantPass bool
	}{
		{name: "command cd", command: "command cd /elsewhere && git push"},
		{name: "builtin cd", command: "builtin cd /elsewhere && git push"},
		{name: "builtin pushd", command: "builtin pushd /elsewhere && git push"},
		{name: "env -C", command: "env -C /elsewhere git push"},
		{name: "env --chdir", command: "env --chdir=/elsewhere git push"},
		{name: "ラッパーの後ろの env -C", command: "timeout 5 env -C /elsewhere git push"},
		{name: "find -execdir", command: "find /elsewhere -name .git -execdir git push ;"},
		{name: "cd より前に書いた関数を後で呼ぶ", command: "f() { git push; }; cd /elsewhere; f"},
		{name: "ループの 2 周目", command: "for i in 1 2; do git push; cd /elsewhere; done"},
		{name: "while の 2 周目", command: "while true; do git push; cd /elsewhere; done"},
		{name: "bash -c の中のループ", command: "bash -c 'for i in 1 2; do git push; cd /elsewhere; done'"},

		{name: "素の push", command: "git push", wantPass: true},
		{name: "後ろの cd", command: "git push; cd /elsewhere", wantPass: true},
		{name: "cd の無いループ", command: "for i in 1 2; do git push; done", wantPass: true},
		{name: "command -v cd", command: "command -v cd; git push", wantPass: true},
		{name: "env の代入だけ", command: "env A=1 git push", wantPass: true},
		{name: "env の後ろのコマンドの -C", command: "env A=1 make -C sub; git push", wantPass: true},
		{name: "引数の cd", command: "echo cd; git push", wantPass: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := runOptIn(t, repo, repo, tc.command)
			if tc.wantPass {
				if got != "" {
					t.Errorf("出力なしを期待したが %q", got)
				}
				return
			}
			if !strings.Contains(got, `"permissionDecision":"ask"`) {
				t.Errorf("ask を期待したが %q", got)
			}
		})
	}
}
