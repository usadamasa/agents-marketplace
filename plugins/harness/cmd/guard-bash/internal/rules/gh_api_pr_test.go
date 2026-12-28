package rules

import (
	"testing"

	"github.com/usadamasa/agents-marketplace/plugins/harness/cmd/guard-bash/internal/ghauthor"
)

// gh pr が使えない環境では PR の書き込みを REST で行う。同じ操作の gh pr と同じ判定になることを確かめる。
func TestEvaluateGhAPIPRWrite(t *testing.T) {
	t.Cleanup(ghauthor.SetForTest(ghauthor.Stub{
		Self: "octocat",
		Authors: map[string]string{
			"rest-pr 5":   "octocat",
			"rest-pr 77":  "someone-else",
			"rest-pr 501": "dependabot[bot]",
			// PR は issues/{n} のパスでも指せる
			"rest-issue 5":   "octocat",
			"rest-issue 77":  "someone-else",
			"rest-issue 501": "dependabot[bot]",
		},
		Bots: map[string]bool{"rest-pr 501": true, "rest-issue 501": true},
		PRs:  map[string]bool{"rest-issue 5": true, "rest-issue 77": true, "rest-issue 501": true},
	}))
	runEvalCases(t, []evalCase{
		// gh pr create
		{"PR の作成", "gh api -X POST repos/o/r/pulls -f title=t -f head=b -f base=main -F draft=true -F body=@./tmp/b.md", Pass, true},
		{"PR の作成 メソッド省略", "gh api repos/o/r/pulls -f title=t -f head=b -f base=main --jq .number", Pass, true},
		{"PR の作成 body 以外をファイルから読む", "gh api repos/o/r/pulls -F title=@secret -f head=b -f base=main", Deny, false},
		{"PR の作成 知らないフィールド", "gh api repos/o/r/pulls -f title=t -f head=b -f base=main -F issue=3", Deny, false},
		{"PR の作成 head が無い", "gh api repos/o/r/pulls -f title=t -f base=main", Deny, false},
		{"PR の作成 --input", "gh api -X POST repos/o/r/pulls --input ./tmp/b.json", Deny, false},
		{"PR の作成 別ホスト", "gh api --hostname ghe.example.com repos/o/r/pulls -f title=t -f head=b -f base=main", Deny, false},
		{"PR の作成 ヘッダー付き", "gh api -H 'X-HTTP-Method-Override: DELETE' repos/o/r/pulls -f title=t -f head=b -f base=main", Deny, false},
		{"PR の作成 プレースホルダの repo", "gh api 'repos/{owner}/{repo}/pulls' -f title=t -f head=b -f base=main", Deny, false},
		{"PR の作成 パスを遡る repo", "gh api repos/../user/pulls -f title=t -f head=b -f base=main", Deny, false},

		// gh pr comment / gh issue comment (他人のものにも通る)
		{"コメント", "gh api -X POST repos/o/r/issues/77/comments -F body=@./tmp/c.md", Pass, true},
		{"コメント body 以外のフィールド", "gh api repos/o/r/issues/5/comments -f body=x -f other=y", Deny, false},
		{"コメントの編集は対象外", "gh api -X PATCH repos/o/r/issues/comments/9 -f body=x", Deny, false},

		// gh pr edit --title | --body
		{"自分の PR の本文", "gh api -X PATCH repos/o/r/pulls/5 -F body=@./tmp/b.md", Pass, true},
		{"自分の PR の題と本文", "gh api --method PATCH /repos/o/r/pulls/5 -f title=t -f body=b", Pass, true},
		{"他人の PR の本文", "gh api -X PATCH repos/o/r/pulls/77 -f body=b", Deny, false},
		{"照会できない PR の本文", "gh api -X PATCH repos/o/r/pulls/999 -f body=b", Ask, false},
		{"base の変更", "gh api -X PATCH repos/o/r/pulls/5 -f base=main", Ask, false},
		// gh pr close / reopen
		{"自分の PR の close", "gh api -X PATCH repos/o/r/pulls/5 -f state=closed", Ask, false},
		{"本文に close を混ぜる", "gh api -X PATCH repos/o/r/pulls/5 -f body=b -f state=closed", Ask, false},
		{"他人の PR の close", "gh api -X PATCH repos/o/r/pulls/77 -f state=closed", Deny, false},
		{"PATCH のフィールド無し", "gh api -X PATCH repos/o/r/pulls/5", Deny, false},
		{"issue のパスで自分の PR を close", "gh api -X PATCH repos/o/r/issues/5 -f state=closed", Ask, false},

		// gh pr edit --add-assignee | --remove-assignee
		{"assignee を足す", "gh api -X POST repos/o/r/issues/5/assignees -f 'assignees[]=octocat'", Pass, true},
		{"assignee を外す", "gh api -X DELETE repos/o/r/issues/5/assignees -f 'assignees[]=octocat'", Pass, true},
		{"他人の PR に assignee", "gh api repos/o/r/issues/77/assignees -f 'assignees[]=octocat'", Deny, false},
		// 自分が所有するリポジトリでは、作成者を問わず自分を assignee に足せる
		{"自分のリポジトリの bot の PR に自分を足す", "gh api repos/octocat/r/issues/501/assignees -f 'assignees[]=octocat'", Pass, true},
		{"自分のリポジトリの他人の PR に自分を足す", "gh api -X POST repos/octocat/r/issues/77/assignees -f 'assignees[]=octocat'", Pass, true},
		{"自分のリポジトリの照会できない PR に自分を足す", "gh api repos/octocat/r/issues/999/assignees -f 'assignees[]=Octocat' --jq .number", Pass, true},
		{"自分のリポジトリの他人の PR に他人を足す", "gh api repos/octocat/r/issues/77/assignees -f 'assignees[]=someone-else'", Deny, false},
		{"自分のリポジトリの他人の PR に自分と他人を足す", "gh api repos/octocat/r/issues/77/assignees -f 'assignees[]=octocat' -f 'assignees[]=someone-else'", Deny, false},
		{"自分のリポジトリの他人の PR から自分を外す", "gh api -X DELETE repos/octocat/r/issues/77/assignees -f 'assignees[]=octocat'", Deny, false},
		{"自分のリポジトリの照会できない PR に他人を足す", "gh api repos/octocat/r/issues/999/assignees -f 'assignees[]=someone-else'", Ask, false},

		// gh pr edit --add-label | --remove-label
		{"claude-review を付ける", "gh api -X POST repos/o/r/issues/5/labels -f 'labels[]=claude-review'", Pass, true},
		{"claude-review を外す", "gh api -X DELETE repos/o/r/issues/5/labels/claude-review", Pass, true},
		{"ほかのラベルを付ける", "gh api repos/o/r/issues/5/labels -f 'labels[]=bug'", Ask, false},
		{"claude-review とほかのラベル", "gh api repos/o/r/issues/5/labels -f 'labels[]=claude-review' -f 'labels[]=bug'", Ask, false},
		{"ほかのラベルを外す", "gh api -X DELETE repos/o/r/issues/5/labels/bug", Ask, false},
		{"他人の PR に claude-review", "gh api repos/o/r/issues/77/labels -f 'labels[]=claude-review'", Deny, false},
		{"照会できない PR に claude-review", "gh api repos/o/r/issues/999/labels -f 'labels[]=claude-review'", Ask, false},
		{"ラベルの総入れ替えは対象外", "gh api -X PUT repos/o/r/issues/5/labels -f 'labels[]=claude-review'", Deny, false},
		{"ラベルの全消去は対象外", "gh api -X DELETE repos/o/r/issues/5/labels", Deny, false},

		// gh pr merge
		{"自分の PR の merge", "gh api -X PUT repos/o/r/pulls/5/merge -f merge_method=merge", Ask, false},
		{"他人の PR の merge", "gh api -X PUT repos/o/r/pulls/77/merge", Deny, false},
		{"bot の PR の merge", "gh api -X PUT repos/o/r/pulls/501/merge", Ask, false},

		// 後ろに別の書き込みをつなぐ
		{"コメントの後に改行で DELETE", "gh api repos/o/r/issues/5/comments -f body=x\ngh api -X DELETE repos/o/r", Deny, false},
	})
}
