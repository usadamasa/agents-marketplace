package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/usadamasa/agents-marketplace/plugins/harness/cmd/guard-bash/internal/ghauthor"
	"github.com/usadamasa/agents-marketplace/plugins/harness/cmd/guard-bash/internal/rules/sandboxexcluded"
)

// decide は opt-in の無いプロジェクトで command を評価し、判定 (通過なら "pass") と理由を返す。
func decide(t *testing.T, cwd, command string) (decision, reason string) {
	t.Helper()
	t.Setenv(ghPRWritesKey, "")
	t.Setenv(ghIssueWritesKey, "")
	t.Setenv("GH_REPO", "")
	t.Setenv("GH_HOST", "")
	t.Setenv("CLAUDE_PROJECT_DIR", cwd)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")

	in, err := json.Marshal(map[string]any{
		"tool_name": "Bash", "cwd": cwd, "tool_input": map[string]string{"command": command},
	})
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := run(strings.NewReader(string(in)), &out); err != nil {
		t.Fatalf("run() = %v, want nil", err)
	}
	if out.String() == "" {
		return "pass", ""
	}
	var res decisionResponse
	if err := json.Unmarshal([]byte(out.String()), &res); err != nil {
		t.Fatal(err)
	}
	return res.HookSpecificOutput.PermissionDecision, res.HookSpecificOutput.PermissionDecisionReason
}

// initPushRepo は、ブランチ feat/x とタグ v1.2.3 のあるリポジトリを作る。
func initPushRepo(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	initRepo(t, repo, map[string]string{"origin": projectRemote})
	gitRun(t, repo, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "init")
	gitRun(t, repo, "tag", "v1.2.3")
	gitRun(t, repo, "branch", "feat/x")
	return repo
}

const pushBranch = "git push -u origin feat/x"

// 先頭の `cd <絶対パス> &&` の後ろは、移った先のリポジトリを照会して決める。
// cd が失敗しても後ろが動きうる形と、移る先が字面で決まらない形は、ask のまま残す。
func TestRunLooksUpRepoAfterLeadingCd(t *testing.T) {
	repo, plain := initPushRepo(t), t.TempDir()

	tests := []struct{ name, cwd, command, want string }{
		{"push", plain, "cd " + repo + " && " + pushBranch, "pass"},
		{"引用符で囲んだパス", plain, "cd '" + repo + "' && " + pushBranch, "pass"},
		{"間に別のコマンド", plain, "cd " + repo + " && git status --short && " + pushBranch, "pass"},
		{"出力をパイプへ渡す", plain, "cd " + repo + " && " + pushBranch + " 2>&1 | tail -4", "pass"},

		{"移った先のタグ", plain, "cd " + repo + " && git push origin v1.2.3", "ask"},
		{"リポジトリでない所へ移る", repo, "cd " + plain + " && " + pushBranch, "ask"},
		{"もう一度 cd する", plain, "cd " + repo + " && cd sub && " + pushBranch, "ask"},
		{"bash -c の中でもう一度 cd する", plain, "cd " + repo + " && bash -c 'cd sub; " + pushBranch + "'", "ask"},
		{"; でつなぐ", repo, "cd " + repo + "; " + pushBranch, "ask"},
		{"後ろに別の文がある", repo, "cd " + repo + " && true; " + pushBranch, "ask"},
		{"|| の後ろ", repo, "cd " + repo + " && true || " + pushBranch, "ask"},
		{"否定した cd", repo, "! cd " + repo + " && " + pushBranch, "ask"},
		{"subshell の中の cd", repo, "(cd " + repo + ") && " + pushBranch, "ask"},
		{"ループ", plain, "cd " + repo + " && for b in 1 2; do " + pushBranch + "; done", "ask"},
		{"相対パス", repo, "cd sub && " + pushBranch, "ask"},
		{".. を含むパス", repo, "cd " + repo + "/sub/.. && " + pushBranch, "ask"},
		{"変数のパス", repo, `cd "$DIR" && ` + pushBranch, "ask"},
		{"glob のパス", repo, "cd " + repo + "* && " + pushBranch, "ask"},
		{"フラグ付きの cd", repo, "cd -P " + repo + " && " + pushBranch, "ask"},
		{"GIT_DIR の代入", plain, "cd " + repo + " && GIT_DIR=/elsewhere " + pushBranch, "ask"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got, _ := decide(t, tc.cwd, tc.command); got != tc.want {
				t.Errorf("%s = %s, want %s", tc.command, got, tc.want)
			}
		})
	}
}

// gh の対象を書かない形も、cwd ではなく移った先のリポジトリの所有者で決める。
func TestRunLooksUpGHRepoAfterLeadingCd(t *testing.T) {
	t.Cleanup(ghauthor.SetForTest(ghauthor.Stub{Self: "octocat"}))
	mine, others := t.TempDir(), t.TempDir()
	initRepo(t, mine, map[string]string{"origin": "https://github.com/octocat/r.git"})
	initRepo(t, others, map[string]string{"origin": projectRemote})

	tests := []struct{ name, cwd, dir, want string }{
		{"自分のリポジトリへ移る", others, mine, "pass"},
		{"他人のリポジトリへ移る", mine, others, "ask"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			command := "cd " + tc.dir + " && gh issue create -t t -b b"
			if got, _ := decide(t, tc.cwd, command); got != tc.want {
				t.Errorf("%s = %s, want %s", command, got, tc.want)
			}
		})
	}
}

// useExcluded は sandbox.excludedCommands に git と gh がある settings を読ませる。
func useExcluded(t *testing.T) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"sandbox":{"excludedCommands":["gh *","git *"]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_SETTINGS_JSON", path)
	t.Cleanup(sandboxexcluded.ReloadForTest())
}

// strict sandbox の環境では、cwd の外への cd が照合から外れて全体が sandbox 内で動く。
// 移った先を照会できても、その形は deny のまま残し、cwd 自身への cd だけを通す。
func TestRunLeadingCdUnderSandbox(t *testing.T) {
	repo, plain := initPushRepo(t), t.TempDir()
	useExcluded(t)

	tests := []struct{ name, cwd, command, want, reason string }{
		{"cwd 自身への cd", repo, "cd " + repo + " && " + pushBranch, "pass", ""},
		{"cwd 自身への cd の後ろのタグ", repo, "cd " + repo + " && git push origin v1.2.3", "ask", ""},
		{"cwd の外への cd", plain, "cd " + repo + " && " + pushBranch, "deny", "cwd の字面と違う cd"},
		{"パイプ", repo, "cd " + repo + " && " + pushBranch + " | tail -4", "deny", "パイプ"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, reason := decide(t, tc.cwd, tc.command)
			if got != tc.want || !strings.Contains(reason, tc.reason) {
				t.Errorf("%s = %s (%s), want %s (%s)", tc.command, got, reason, tc.want, tc.reason)
			}
		})
	}
}

// 照合外れで deny するコマンドでは、移る先のリポジトリで git を動かさない。
// hook は sandbox の外で動くので、sandbox 内から書ける場所の git の設定を読ませないため。
func TestRunSkipsDestinationWhenShapeIsDenied(t *testing.T) {
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	repo, plain, bin := initPushRepo(t), t.TempDir(), t.TempDir()
	log := filepath.Join(bin, "log")
	shim := "#!/bin/sh\necho \"$PWD $*\" >> '" + log + "'\nexec '" + realGit + "' \"$@\"\n"
	// #nosec G306 -- テスト用の実行ファイル。
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(shim), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	visited := func() bool {
		data, err := os.ReadFile(log) // #nosec G304 -- テストが作ったパス。
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		return strings.Contains(string(data), repo)
	}
	command := "cd " + repo + " && " + pushBranch

	t.Run("sandbox あり", func(t *testing.T) {
		useExcluded(t)
		if got, _ := decide(t, plain, command); got != "deny" {
			t.Fatalf("%s = %s, want deny", command, got)
		}
		if visited() {
			t.Errorf("移る先の %s で git を動かした", repo)
		}
	})
	t.Run("sandbox なし", func(t *testing.T) {
		if got, _ := decide(t, plain, command); got != "pass" {
			t.Fatalf("%s = %s, want pass", command, got)
		}
		if !visited() {
			t.Errorf("移る先の %s で git を動かしていない", repo)
		}
	})
}

// gh api のパスはリポジトリと番号を字面で持つので、&& か ; (改行) でつないだ cd の後ろなら、
// 移る先を読めなくても作成者を照会して決める。cwd から対象を決める gh pr の形は ask のまま残す。
func TestRunLooksUpRESTTargetAfterCd(t *testing.T) {
	t.Cleanup(ghauthor.SetForTest(ghauthor.Stub{
		Self:    "octocat",
		Authors: map[string]string{"rest-pr 5": "octocat", "rest-pr 77": "someone-else", "pr 5": "octocat", "rest-issue 5": "octocat"},
	}))
	const edit = "gh api -X PATCH repos/octocat/r/pulls/5 -F body=@tmp/pr.md"
	tests := []struct{ name, command, want string }{
		{"絶対パスの cd", "cd /elsewhere && " + edit, "pass"},
		{"相対パスの cd", "cd ../elsewhere && " + edit, "pass"},
		{"issue の作成", "cd ../elsewhere && gh api repos/octocat/r/issues -f title=t", "pass"},
		{"; でつなぐ", "cd ../elsewhere; " + edit, "pass"},
		{"改行でつなぐ", "cd /elsewhere\n" + edit, "pass"},
		{"; と && を混ぜる", "cd /elsewhere; git status --short && " + edit, "pass"},
		{"; の後ろの assignee", `cd /elsewhere; gh api repos/octocat/r/issues/5/assignees -f "assignees[]=octocat" --jq .number`, "pass"},
		{"; の後ろの番号だけの gh pr", "cd ../elsewhere; gh pr edit 5 --body b", "ask"},
		{"; の後ろの他人の PR", "cd ../elsewhere; gh api -X PATCH repos/octocat/r/pulls/77 -f body=b", "deny"},
		{"|| でつなぐ", "cd ../elsewhere || " + edit, "ask"},
		{"; の後ろに || がある", "cd ../elsewhere; true || " + edit, "ask"},
		{"& でつなぐ", "cd ../elsewhere & " + edit, "ask"},
		{"; の後ろの GH_HOST の代入", "cd ../elsewhere; GH_HOST=ghe.example.com " + edit, "ask"},
		{"他人の PR", "cd ../elsewhere && gh api -X PATCH repos/octocat/r/pulls/77 -f body=b", "deny"},
		{"merge", "cd /elsewhere && gh api -X PUT repos/octocat/r/pulls/5/merge", "ask"},
		{"GH_HOST の代入", "cd ../elsewhere && GH_HOST=ghe.example.com " + edit, "ask"},
		{"番号だけの gh pr", "cd ../elsewhere && gh pr edit 5 --body b", "ask"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got, _ := decide(t, t.TempDir(), tc.command); got != tc.want {
				t.Errorf("%s = %s, want %s", tc.command, got, tc.want)
			}
		})
	}
}

// 複数のリポジトリを開いたセッションは、プロジェクトのディレクトリが git リポジトリでない。
// 自分が所有するリポジトリなら、プロジェクトの外でも low の PR の Draft の解除を通す。
func TestRunReadyInOwnRepoOutsideProject(t *testing.T) {
	t.Cleanup(ghauthor.SetForTest(ghauthor.Stub{
		Self: "octocat",
		Authors: map[string]string{
			"rest-pr 5": "octocat", "rest-pr 6": "octocat", "rest-pr 7": "octocat", "rest-pr 77": "someone-else", "pr 5": "octocat",
		},
		Labels:  map[string][]string{"rest-pr 7": {"tagpr"}},
		LowRisk: map[string]bool{"rest-pr 5": true, "rest-pr 7": true, "pr 5": true},
	}))
	const ready = "/ccr/ready_for_review"
	tests := []struct{ name, command, want string }{
		{"low", "gh api -X POST repos/octocat/r/pulls/5" + ready, "pass"},
		{"gh pr ready の -R", "gh pr ready 5 -R octocat/r", "pass"},
		{"low を確かめられない", "gh api -X POST repos/octocat/r/pulls/6" + ready, "ask"},
		{"リリース PR", "gh api -X POST repos/octocat/r/pulls/7" + ready, "ask"},
		{"他人が所有するリポジトリ", "gh api -X POST repos/o/r/pulls/5" + ready, "ask"},
		{"別ホストの同名の所有者", "gh pr ready 5 -R ghe.example.com/octocat/r", "ask"},
		{"対象のリポジトリを書かない", "gh pr ready 5", "ask"},
		{"他人の PR", "gh api -X POST repos/octocat/r/pulls/77" + ready, "deny"},
		{"解除に続けた merge", "gh api -X POST repos/octocat/r/pulls/5" + ready +
			" && gh api -X PUT repos/octocat/r/pulls/5/merge -f merge_method=merge", "ask"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got, _ := decide(t, t.TempDir(), tc.command); got != tc.want {
				t.Errorf("%s = %s, want %s", tc.command, got, tc.want)
			}
		})
	}
}
