package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// セッションが別のリポジトリへ移ると、hook プロセスの cwd と入力の cwd が食い違う。
// git の判定は、コマンドが動く入力の cwd に従う。
func TestRunJudgesGitByInputCwd(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	root := t.TempDir()
	mainDir := filepath.Join(root, "main")
	linked := filepath.Join(root, "linked")
	gitRun(t, root, "init", "-q", "-b", "main", mainDir)
	gitRun(t, mainDir, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "init")
	gitRun(t, mainDir, "worktree", "add", "-q", "-b", "work", linked)

	const commit = "git commit -q -F tmp/commit-1.txt"
	const newBranch = "git switch -c feature-x"
	tests := []struct {
		name       string
		processCwd string
		inputCwd   string
		projectDir string
		command    string
		// want が空なら「出力なし = 通過」を期待する
		want string
	}{
		{name: "commit: プロセスは main、入力は作業ブランチ", processCwd: mainDir, inputCwd: linked, command: commit},
		{name: "commit: プロセスは作業ブランチ、入力は main", processCwd: linked, inputCwd: mainDir, command: commit, want: "main ブランチへの直接コミット"},
		{name: "commit: 入力が空ならプロジェクトディレクトリ", processCwd: linked, projectDir: mainDir, command: commit, want: "main ブランチへの直接コミット"},
		{name: "commit: 入力もプロジェクトも無ければプロセスの cwd", processCwd: mainDir, command: commit, want: "main ブランチへの直接コミット"},
		{name: "ブランチ作成: プロセスは worktree、入力は通常リポジトリ", processCwd: linked, inputCwd: mainDir, command: newBranch},
		{name: "ブランチ作成: プロセスは通常リポジトリ、入力は worktree", processCwd: mainDir, inputCwd: linked, command: newBranch, want: "worktree 内でのブランチ操作"},
		{name: "ブランチ作成: 入力もプロジェクトも無ければプロセスの cwd", processCwd: linked, command: newBranch, want: "worktree 内でのブランチ操作"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(tc.processCwd)
			t.Setenv("CLAUDE_PROJECT_DIR", tc.projectDir)
			in, err := json.Marshal(map[string]any{
				"tool_name": "Bash", "cwd": tc.inputCwd,
				"tool_input": map[string]string{"command": tc.command},
			})
			if err != nil {
				t.Fatal(err)
			}
			var out strings.Builder
			if err := run(strings.NewReader(string(in)), &out); err != nil {
				t.Fatalf("run() = %v, want nil", err)
			}
			got := out.String()
			if tc.want == "" {
				if got != "" {
					t.Errorf("出力なしを期待したが %q", got)
				}
				return
			}
			if !strings.Contains(got, `"permissionDecision":"deny"`) || !strings.Contains(got, tc.want) {
				t.Errorf("%q を理由にした deny を期待したが %q", tc.want, got)
			}
		})
	}
}
