package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// コマンド全体が `git -C <絶対パス> push ...` だけのときは、-C の先のリポジトリを照会して決める。
// -C の先が字面で決まらない形、ほかのコマンドと並べた形、照会できない先は、ask のまま残す。
func TestRunLooksUpRepoOfSoleGitDashC(t *testing.T) {
	repo, plain := initPushRepo(t), t.TempDir()
	// リリース PR の head と同じ commit を指すブランチは、どれを送っても head を運ぶので、別のリポジトリに作る。
	release := initPushRepo(t)
	gitRun(t, release, "branch", "tagpr-from-1.0.0")
	push := func(rest string) string { return "git -C " + repo + " push " + rest }

	tests := []struct{ name, cwd, command, want string }{
		{"作業ブランチ", plain, push("-u origin feat/x"), "pass"},
		{"引用符で囲んだパス", plain, "git -C '" + repo + "' push -u origin feat/x", "pass"},
		{"cwd が別のリポジトリ", initPushRepo(t), push("-u origin feat/x"), "pass"},

		{"タグ", plain, push("origin v1.2.3"), "ask"},
		{"--tags", plain, push("--tags"), "ask"},
		{"ref の削除", plain, push("origin :feat/x"), "ask"},
		{"--delete", plain, push("--delete origin feat/x"), "ask"},
		{"リリース PR の head", plain, "git -C " + release + " push origin tagpr-from-1.0.0", "ask"},
		{"リリース PR の head を運ぶブランチ", plain, "git -C " + release + " push -u origin feat/x", "ask"},
		{"リポジトリでない先", repo, "git -C " + plain + " push -u origin feat/x", "ask"},
		{"存在しない先", repo, "git -C " + filepath.Join(plain, "missing") + " push -u origin feat/x", "ask"},
		{"相対パス", filepath.Dir(repo), "git -C " + filepath.Base(repo) + " push -u origin feat/x", "ask"},
		{".. を含むパス", plain, "git -C " + repo + "/sub/.. push -u origin feat/x", "ask"},
		{"変数のパス", repo, `git -C "$DIR" push -u origin feat/x`, "ask"},
		{"-C=<パス> の形", plain, "git -C=" + repo + " push -u origin feat/x", "ask"},
		{"2 つ目の -C", plain, "git -C " + repo + " -C sub push -u origin feat/x", "ask"},
		{"--git-dir を足す", plain, "git -C " + repo + " --git-dir=/elsewhere/.git push -u origin feat/x", "ask"},
		{"-C より前の --git-dir", plain, "git --git-dir=/elsewhere/.git -C " + repo + " push -u origin feat/x", "ask"},
		{"タグを足す -c", plain, "git -C " + repo + " -c push.followTags=true push -u origin feat/x", "ask"},
		{"GIT_DIR の代入", plain, "GIT_DIR=/elsewhere git -C " + repo + " push -u origin feat/x", "ask"},
		{"ラッパーの後ろ", plain, "timeout 60 git -C " + repo + " push -u origin feat/x", "ask"},
		{"&& でつなぐ", plain, "git -C " + repo + " status --short && " + push("-u origin feat/x"), "ask"},
		{"; でつなぐ", plain, push("-u origin feat/x") + "; git -C " + repo + " status", "ask"},
		{"パイプ", plain, push("-u origin feat/x") + " 2>&1 | tail -4", "ask"},
		{"リダイレクト", plain, push("-u origin feat/x") + " 2>&1", "ask"},
		{"バックグラウンド", plain, push("-u origin feat/x") + " &", "ask"},
		{"subshell", plain, "(" + push("-u origin feat/x") + ")", "ask"},
		{"cd の後ろ", plain, "cd " + plain + " && " + push("-u origin feat/x"), "ask"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got, _ := decide(t, tc.cwd, tc.command); got != tc.want {
				t.Errorf("%s = %s, want %s", tc.command, got, tc.want)
			}
		})
	}
}

// -C の先を照会しても、force の指定がある push と、main / master / remote の既定ブランチ宛ての push は ask のまま残す。
func TestRunSoleGitDashCKeepsAskForForceAndBase(t *testing.T) {
	plain := t.TempDir()
	// base は既定ブランチを checkout したまま。work は feat/x を checkout している。
	base, work := initPushRepo(t), initPushRepo(t)
	gitRun(t, work, "checkout", "-q", "feat/x")
	// upstream は、feat/x の push 先が設定で origin/main になっている。
	upstream := initPushRepo(t)
	gitRun(t, upstream, "checkout", "-q", "feat/x")
	gitRun(t, upstream, "update-ref", "refs/remotes/origin/main", "HEAD")
	gitRun(t, upstream, "config", "branch.feat/x.remote", "origin")
	gitRun(t, upstream, "config", "branch.feat/x.merge", "refs/heads/main")
	gitRun(t, upstream, "config", "push.default", "upstream")
	// develop は、remote の既定ブランチが develop。
	develop := initPushRepo(t)
	gitRun(t, develop, "branch", "develop")
	gitRun(t, develop, "update-ref", "refs/remotes/origin/develop", "HEAD")
	gitRun(t, develop, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/develop")

	tests := []struct{ name, repo, rest, want string }{
		{"--force", work, "--force origin feat/x", "ask"},
		{"-f", work, "-f origin feat/x", "ask"},
		{"束ねた -f", work, "-uf origin feat/x", "ask"},
		{"--force-with-lease", work, "--force-with-lease origin feat/x", "ask"},
		{"--force の省略形", work, "--for origin feat/x", "ask"},
		{"+ 付きの refspec", work, "origin +feat/x", "ask"},
		{"main", work, "origin main", "ask"},
		{"master", work, "origin master", "ask"},
		{"dst が main", work, "origin feat/x:main", "ask"},
		{"dst が refs/heads/main", work, "origin HEAD:refs/heads/main", "ask"},
		{"既定ブランチの HEAD", base, "origin HEAD", "ask"},
		{"既定ブランチで refspec なし", base, "origin", "ask"},
		{"--all", work, "--all origin", "ask"},
		{"push 先が設定で main", upstream, "", "ask"},
		{"remote の既定ブランチ", develop, "origin develop", "ask"},

		{"作業ブランチの HEAD", work, "-u origin HEAD", "pass"},
		{"作業ブランチで refspec なし", work, "origin", "pass"},
		{"dst が作業ブランチ", work, "origin HEAD:refs/heads/feat/x", "pass"},
		{"既定でないブランチ", develop, "origin feat/x", "pass"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			command := strings.TrimSpace("git -C " + tc.repo + " push " + tc.rest)
			if got, _ := decide(t, plain, command); got != tc.want {
				t.Errorf("%s = %s, want %s", command, got, tc.want)
			}
		})
	}
}

// strict sandbox の環境では、-C を前置した push は照合から外れて sandbox 内で動くので、照会できる先でも deny のまま残す。
func TestRunSoleGitDashCUnderSandbox(t *testing.T) {
	repo, plain := initPushRepo(t), t.TempDir()
	useExcluded(t)

	tests := []struct{ name, command, want, reason string }{
		{"作業ブランチ", "git -C " + repo + " push -u origin feat/x", "deny", "`-C`"},
		{"タグ", "git -C " + repo + " push origin v1.2.3", "deny", "`-C`"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, reason := decide(t, plain, tc.command)
			if got != tc.want || !strings.Contains(reason, tc.reason) {
				t.Errorf("%s = %s (%s), want %s (%s)", tc.command, got, reason, tc.want, tc.reason)
			}
		})
	}
}
