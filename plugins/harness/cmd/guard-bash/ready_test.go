package main

import (
	"os"
	"strings"
	"testing"

	"github.com/usadamasa/agents-marketplace/plugins/harness/cmd/guard-bash/internal/ghauthor"
)

// runWithoutOptIn は opt-in の無いプロジェクトで command を評価し、出力を返す。
func runWithoutOptIn(t *testing.T, projectDir, command string) string {
	t.Helper()
	t.Setenv(ghPRWritesKey, "")
	t.Setenv(ghIssueWritesKey, "")
	t.Setenv("CLAUDE_PROJECT_DIR", projectDir)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")

	in := `{"tool_name":"Bash","cwd":"` + projectDir + `","tool_input":{"command":"` + command + `"}}`
	var out strings.Builder
	if err := run(strings.NewReader(in), &out); err != nil {
		t.Fatalf("run() = %v, want nil", err)
	}
	return out.String()
}

// 自動レビュー (ラベル claude-review) のあるリポジトリでは、opt-in が無くても自分の PR の Draft の解除を通す。
// 対象を確かめられない形、リリース PR、Draft の解除以外の書き込みは ask のまま残す。
func TestRunGHReadyWithoutOptIn(t *testing.T) {
	const pass, ask, deny = "", `"permissionDecision":"ask"`, `"permissionDecision":"deny"`
	const plainRemote = "https://github.com/owner/plain.git"
	t.Cleanup(ghauthor.SetForTest(ghauthor.Stub{
		Self: "octocat",
		Authors: map[string]string{
			"pr 5":  "octocat",
			"pr 7":  "octocat",
			"pr 9":  "octocat",
			"pr 10": "octocat",
			"pr 77": "someone-else",
			"pr https://github.com/owner/repo/pull/5":       "octocat",
			"pr https://github.com/owner/other-repo/pull/5": "octocat",
		},
		Labels:        map[string][]string{"pr 7": {"tagpr"}},
		LabelsUnknown: map[string]bool{"pr 9": true},
		NotOpenable:   map[string]bool{"pr 10": true},
		// 別リポジトリにもラベルがある状態にして、プロジェクトのリポジトリかの判定で落ちることを確かめる
		ReviewRepos: []string{"owner/repo", "owner/other-repo"},
	}))

	tests := []struct {
		name    string
		command string
		remote  string // 空なら projectRemote
		env     map[string]string
		want    string
	}{
		{name: "自分の PR", command: "gh pr ready 5", want: pass},
		{name: "同じリポジトリを -R で明示", command: "gh pr ready 5 -R owner/repo", want: pass},
		{name: "同じリポジトリの URL", command: "gh pr ready https://github.com/owner/repo/pull/5", want: pass},
		{name: "通る形だけの chain", command: "gh pr checks 5 && gh pr ready 5", want: pass},

		{name: "ラベル claude-review の無いリポジトリ", command: "gh pr ready 5", remote: plainRemote, want: ask},
		{name: "リリース PR", command: "gh pr ready 7", want: ask},
		{name: "ラベルを取れなかった PR", command: "gh pr ready 9", want: ask},
		{name: "auto-merge を設定済みの PR", command: "gh pr ready 10", want: ask},
		{name: "作成者を照会できない PR", command: "gh pr ready 999", want: ask},
		{name: "他人の PR", command: "gh pr ready 77", want: deny},

		{name: "別リポジトリの -R", command: "gh pr ready 5 -R owner/other-repo", want: ask},
		{name: "別リポジトリの URL", command: "gh pr ready https://github.com/owner/other-repo/pull/5", want: ask},
		{name: "別リポジトリの GH_REPO", command: "gh pr ready 5", env: map[string]string{"GH_REPO": "owner/other-repo"}, want: ask},
		{name: "GH_REPO の前置き", command: "GH_REPO=owner/other-repo gh pr ready 5", want: ask},
		{name: "GH_HOST の設定", command: "gh pr ready 5", env: map[string]string{"GH_HOST": "ghe.example.com"}, want: ask},
		{name: "cd を挟む", command: "cd ../other && gh pr ready 5", want: ask},

		{name: "番号を書かない", command: "gh pr ready", want: ask},
		{name: "ブランチ名で指す", command: "gh pr ready feature-x", want: ask},
		{name: "番号をフラグの後ろに置く", command: "gh pr ready -R owner/repo 5", want: ask},
		{name: "Draft へ戻す --undo", command: "gh pr ready 5 --undo", want: ask},

		{name: "merge", command: "gh pr merge 5 --merge", want: ask},
		{name: "merge --auto", command: "gh pr merge 5 --auto --merge", want: ask},
		{name: "ready に続けた merge", command: "gh pr ready 5 && gh pr merge 5 --merge", want: ask},
		{name: "close", command: "gh pr close 5", want: ask},
		{name: "reopen", command: "gh pr reopen 5", want: ask},
		{name: "ほかのラベルを付ける edit", command: "gh pr edit 5 --add-label bug", want: ask},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("GH_REPO", "")
			t.Setenv("GH_HOST", "")
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			remote := tc.remote
			if remote == "" {
				remote = projectRemote
			}
			projectDir := t.TempDir()
			initRepo(t, projectDir, map[string]string{"origin": remote})

			got := runWithoutOptIn(t, projectDir, tc.command)
			if tc.want == pass {
				if got != "" {
					t.Errorf("出力なしを期待したが %q", got)
				}
				return
			}
			if !strings.Contains(got, tc.want) {
				t.Errorf("%s を期待したが %q", tc.want, got)
			}
		})
	}
}
