package rules

import (
	"testing"

	"github.com/usadamasa/agents-marketplace/plugins/harness/cmd/guard-bash/internal/ghauthor"
)

// 自分 (octocat) が所有するリポジトリの issue の作成・編集、自分の PR への種類と area のラベルの追加、
// PR の検査の再実行だけが確認なしで通ることを確かめる。
func TestEvaluateGhOwnRepo(t *testing.T) {
	ci := ".github/workflows/ci.yaml"
	t.Cleanup(ghauthor.SetForTest(ghauthor.Stub{
		Self: "octocat",
		Authors: map[string]string{
			"issue 42": "octocat", "issue 5": "octocat", "issue 77": "someone-else",
			"issue https://github.com/octocat/r/issues/42": "octocat",
			"issue https://github.com/o/r/issues/42":       "octocat",
			"pr 5":                                         "octocat", "pr 77": "someone-else",
			"pr https://github.com/octocat/r/pull/5": "octocat",
			"pr https://github.com/o/r/pull/5":       "octocat",
			"rest-issue 42":                          "octocat", "rest-issue 5": "octocat", "rest-issue 77": "someone-else",
		},
		PRs: map[string]bool{"issue 5": true, "rest-issue 5": true},
		Runs: map[string]ghauthor.Run{
			"1": {Event: "pull_request", Path: ci, Actor: "octocat"},
			"2": {Event: "dynamic", Path: "dynamic/github-code-scanning/codeql", Actor: "octocat"},
			"3": {Event: "push", Path: ".github/workflows/settings.yaml", Actor: "octocat"},
			"4": {Event: "pull_request_target", Path: ".github/workflows/claude-review.yaml", Actor: "octocat"},
			"5": {Event: "pull_request", Path: ci, Actor: "tagpr[bot]"},
			"6": {Event: "workflow_dispatch", Path: ".github/workflows/eval.yaml", Actor: "octocat"},
			"7": {Event: "dynamic", Path: "dynamic/dependabot/dependabot-updates", Actor: "octocat"},
		},
	}))
	runEvalCases(t, []evalCase{
		// gh issue create
		{"作成", "gh issue create -R octocat/r --title t --body 'see https://example.com/x' -l bug -a @me -m v1", Pass, true},
		{"作成 大文字違いの所有者", "gh issue create -R Octocat/r -t t -F ./tmp/b.md", Pass, true},
		{"他人のリポジトリに作成", "gh issue create -R o/r -t t -b b", Ask, false},
		{"別ホストの同名の所有者に作成", "gh issue create -R ghe.example.com/octocat/r -t t -b b", Ask, false},
		{"-R が変数", `gh issue create -R "$REPO" -t t -b b`, Ask, false},
		{"作成 --attach", "gh issue create -R octocat/r -t t --attach ./a.png", Ask, false},
		{"作成 GH_REPO の代入", "GH_REPO=o/r gh issue create -t t -b b", Ask, false},
		// gh issue edit
		{"ラベル", "gh issue edit 42 -R octocat/r --add-label bug --remove-label x -m v1", Pass, true},
		{"URL の issue のラベル", "gh issue edit https://github.com/octocat/r/issues/42 --add-label bug", Pass, true},
		{"他人のリポジトリの URL", "gh issue edit https://github.com/o/r/issues/42 --add-label bug", Ask, false},
		{"他人のリポジトリの自分の issue", "gh issue edit 42 -R o/r --add-label bug", Ask, false},
		{"PR の番号にラベル", "gh issue edit 5 -R octocat/r --add-label bug", Ask, false},
		{"他人の issue", "gh issue edit 77 -R octocat/r --add-label bug", Deny, false},
		{"照会できない issue", "gh issue edit 999 -R octocat/r --add-label bug", Ask, false},
		// 編集のほかの操作
		{"close", "gh issue close 42 -R octocat/r", Ask, false},
		{"delete", "gh issue delete 42 -R octocat/r --yes", Ask, false},
		{"transfer", "gh issue transfer 42 o/r -R octocat/r", Ask, false},

		// REST
		{"REST 作成", "gh api -X POST repos/octocat/r/issues -f title=t -F body=@./tmp/b.md -f 'labels[]=bug'", Pass, true},
		{"REST 他人のリポジトリに作成", "gh api repos/o/r/issues -f title=t", Ask, false},
		{"REST 作成 題が無い", "gh api repos/octocat/r/issues -f body=b", Deny, false},
		{"REST 作成 --input", "gh api repos/octocat/r/issues --input ./tmp/b.json", Deny, false},
		{"REST 題と本文", "gh api -X PATCH repos/octocat/r/issues/42 -f title=t -f body=b", Pass, true},
		{"REST ラベルの置き換え", "gh api -X PATCH repos/octocat/r/issues/42 -f 'labels[]=bug' -F milestone=1", Pass, true},
		{"REST ラベルを付ける", "gh api repos/octocat/r/issues/42/labels -f 'labels[]=bug' -f 'labels[]=epic'", Pass, true},
		{"REST ラベルを外す", "gh api -X DELETE repos/octocat/r/issues/42/labels/bug", Pass, true},
		{"REST 他人のリポジトリの自分の issue のラベル", "gh api repos/o/r/issues/42/labels -f 'labels[]=bug'", Ask, false},
		{"REST PATCH で PR のラベル", "gh api -X PATCH repos/octocat/r/issues/5 -f 'labels[]=bug'", Ask, false},
		{"REST 他人の issue", "gh api -X PATCH repos/octocat/r/issues/77 -f body=b", Deny, false},
		{"REST close", "gh api -X PATCH repos/octocat/r/issues/42 -f state=closed", Ask, false},
		{"REST 本文に close を混ぜる", "gh api -X PATCH repos/octocat/r/issues/42 -f body=b -f state=closed", Ask, false},
		{"REST lock は対象外", "gh api -X PUT repos/octocat/r/issues/42/lock", Deny, false},

		// PR に種類と area のラベルを足す
		{"REST PR に種類と area", "gh api repos/octocat/r/issues/5/labels -f 'labels[]=enhancement' -f 'labels[]=area: dev'", Pass, true},
		{"REST PR に chore", "gh api -X POST repos/octocat/r/issues/5/labels -f 'labels[]=chore' --jq '.[].name'", Pass, true},
		{"PR に chore", "gh pr edit 5 -R octocat/r --add-label chore", Pass, true},
		{"REST 他人の PR に chore", "gh api repos/octocat/r/issues/77/labels -f 'labels[]=chore'", Deny, false},
		{"REST PR に tagpr", "gh api repos/octocat/r/issues/5/labels -f 'labels[]=tagpr'", Ask, false},
		{"REST PR に tagpr:minor を混ぜる", "gh api repos/octocat/r/issues/5/labels -f 'labels[]=bug' -f 'labels[]=tagpr:minor'", Ask, false},
		{"REST PR に risk: low", "gh api repos/octocat/r/issues/5/labels -f 'labels[]=risk: low'", Ask, false},
		{"REST PR に claude-review を混ぜる", "gh api repos/octocat/r/issues/5/labels -f 'labels[]=bug' -f 'labels[]=claude-review'", Ask, false},
		{"REST PR から種類を外す", "gh api -X DELETE repos/octocat/r/issues/5/labels/bug", Ask, false},
		{"REST 他人のリポジトリの自分の PR に種類", "gh api repos/o/r/issues/5/labels -f 'labels[]=bug'", Ask, false},
		{"REST 他人の PR に種類", "gh api repos/octocat/r/issues/77/labels -f 'labels[]=bug'", Deny, false},
		{"PR に種類と area", "gh pr edit 5 -R octocat/r --add-label bug --add-label 'area: dev'", Pass, true},
		{"PR にカンマ区切りの種類と area", "gh pr edit 5 -R octocat/r --add-label 'bug,area: dev'", Pass, true},
		{"URL の PR に種類", "gh pr edit https://github.com/octocat/r/pull/5 --add-label bug", Pass, true},
		{"他人のリポジトリの URL の PR に種類", "gh pr edit https://github.com/o/r/pull/5 --add-label bug", Ask, false},
		{"PR にカンマ区切りで tagpr を混ぜる", "gh pr edit 5 -R octocat/r --add-label 'bug,tagpr'", Ask, false},
		{"PR にカンマ区切りの area の後ろで tagpr を混ぜる", "gh pr edit 5 -R octocat/r --add-label 'area: dev,tagpr'", Ask, false},
		{"PR から種類を外す", "gh pr edit 5 -R octocat/r --remove-label bug", Ask, false},
		{"PR に種類を足して外す", "gh pr edit 5 -R octocat/r --add-label bug --remove-label tagpr", Ask, false},
		{"PR の種類と base", "gh pr edit 5 -R octocat/r --add-label bug --base x", Ask, false},
		{"番号を書かない PR に種類", "gh pr edit -R octocat/r --add-label bug", Ask, false},
		{"他人のリポジトリの自分の PR に種類", "gh pr edit 5 -R o/r --add-label bug", Ask, false},
		{"他人の PR に種類", "gh pr edit 77 -R octocat/r --add-label bug", Deny, false},

		// 再実行
		{"PR の CI の失敗した job", "gh api -X POST repos/octocat/r/actions/runs/1/rerun-failed-jobs", Pass, true},
		{"PR の CI の全体", "gh api -X POST repos/octocat/r/actions/runs/1/rerun", Pass, true},
		{"CodeQL", "gh api -X POST repos/octocat/r/actions/runs/2/rerun-failed-jobs", Pass, true},
		{"push の run (設定の反映・リリース)", "gh api -X POST repos/octocat/r/actions/runs/3/rerun-failed-jobs", Ask, false},
		{"自動レビュー", "gh api -X POST repos/octocat/r/actions/runs/4/rerun", Ask, false},
		{"bot の PR の CI", "gh api -X POST repos/octocat/r/actions/runs/5/rerun-failed-jobs", Ask, false},
		{"手動起動の run", "gh api -X POST repos/octocat/r/actions/runs/6/rerun", Ask, false},
		{"CodeQL でない dynamic の run", "gh api -X POST repos/octocat/r/actions/runs/7/rerun", Ask, false},
		{"照会できない run", "gh api -X POST repos/octocat/r/actions/runs/99/rerun", Ask, false},
		{"他人のリポジトリの run", "gh api -X POST repos/o/r/actions/runs/1/rerun", Ask, false},
		{"フィールド付きの再実行", "gh api -X POST repos/octocat/r/actions/runs/1/rerun -F enable_debug_logging=true", Deny, false},
		{"run の取り消しは対象外", "gh api -X POST repos/octocat/r/actions/runs/1/cancel", Deny, false},
		{"run の削除は対象外", "gh api -X DELETE repos/octocat/r/actions/runs/1", Deny, false},

		// workflow の起動 (workflow_dispatch)
		{"起動", "gh api -X POST repos/octocat/r/actions/workflows/ci.yaml/dispatches -f ref=main", Ask, false},
		{"起動 メソッドの省略", "gh api repos/octocat/r/actions/workflows/ci.yaml/dispatches -f ref=main", Ask, false},
		{"起動 inputs 付き", "gh api -X POST repos/octocat/r/actions/workflows/eval.yaml/dispatches -f ref=main -f 'inputs[pr]=5' -F 'inputs[dry_run]=true'", Ask, false},
		{"起動 workflow を id で指す", "gh api -X POST repos/octocat/r/actions/workflows/123/dispatches -f ref=main", Ask, false},
		{"他人のリポジトリの起動", "gh api -X POST repos/o/r/actions/workflows/ci.yaml/dispatches -f ref=main", Ask, false},
		{"起動 ref が無い", "gh api -X POST repos/octocat/r/actions/workflows/ci.yaml/dispatches", Deny, false},
		{"起動 ref と inputs のほかのフィールド", "gh api -X POST repos/octocat/r/actions/workflows/ci.yaml/dispatches -f ref=main -f x=y", Deny, false},
		{"起動 inputs にファイルの中身", "gh api -X POST repos/octocat/r/actions/workflows/ci.yaml/dispatches -f ref=main -F 'inputs[x]=@./tmp/x'", Deny, false},
		{"起動 --input", "gh api -X POST repos/octocat/r/actions/workflows/ci.yaml/dispatches --input ./tmp/b.json", Deny, false},
		{"workflow の無効化は対象外", "gh api -X PUT repos/octocat/r/actions/workflows/ci.yaml/disable", Deny, false},
		{"repository_dispatch は対象外", "gh api -X POST repos/octocat/r/dispatches -f event_type=x", Deny, false},
	})
}
