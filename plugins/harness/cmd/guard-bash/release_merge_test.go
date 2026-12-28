package main

import (
	"testing"

	"github.com/usadamasa/agents-marketplace/plugins/harness/cmd/guard-bash/internal/ghauthor"
)

// tagpr のリリース PR のマージは、自分が所有するリポジトリなら opt-in が無くても確認なしで通す。
// リリース PR だと言い切るのは、ラベル tagpr と head の接頭辞 tagpr-from- の両方が揃い、
// 作成者が bot か自分のときだけ。どれかを確かめられない形と、ふつうの PR のマージは ask のまま残す。
func TestRunReleasePRMergeWithoutOptIn(t *testing.T) {
	const head = "tagpr-from-2026.1228.0"
	authors := map[string]string{}
	bots := map[string]bool{}
	labels := map[string][]string{}
	heads := map[string]string{}
	unknown := map[string]bool{}
	// gh pr と REST の両方の形で同じ PR を引けるよう、2 つのキーで登録する。
	add := func(number, author string, bot bool, label []string, headRef string) {
		for _, kind := range []string{"pr ", "rest-pr "} {
			authors[kind+number], bots[kind+number] = author, bot
			labels[kind+number], heads[kind+number] = label, headRef
		}
	}
	add("5", "octocat", false, nil, "feature-x")
	add("7", "octocat", false, []string{"tagpr"}, head)
	add("8", "app/tagpr-bot", true, []string{"area: dev", "tagpr"}, head)
	add("9", "app/tagpr-bot", true, []string{"tagpr"}, head)
	add("10", "app/tagpr-bot", true, []string{"tagpr"}, "feature-x")
	add("11", "app/tagpr-bot", true, nil, head)
	add("78", "someone-else", false, []string{"tagpr"}, head)
	add("501", "app/dependabot", true, nil, "dependabot/go_modules/x")
	unknown["pr 9"], unknown["rest-pr 9"] = true, true
	const url = "pr https://github.com/octocat/r/pull/8"
	authors[url], bots[url], labels[url], heads[url] = "app/tagpr-bot", true, []string{"tagpr"}, head
	t.Cleanup(ghauthor.SetForTest(ghauthor.Stub{
		Self: "octocat", Authors: authors, Bots: bots, Labels: labels, Heads: heads, LabelsUnknown: unknown,
	}))

	const rest = "gh api -X PUT repos/octocat/r/pulls/"
	tests := []struct{ name, command, want string }{
		{"bot が作ったリリース PR", "gh pr merge 8 --merge -R octocat/r", "pass"},
		{"bot が作ったリリース PR を REST で", rest + "8/merge -f merge_method=merge", "pass"},
		{"URL で指す", "gh pr merge https://github.com/octocat/r/pull/8 --merge", "pass"},
		{"自分の PAT で作ったリリース PR", "gh pr merge 7 --merge -R octocat/r", "pass"},
		{"squash", "gh pr merge 8 --squash -R octocat/r", "pass"},
		{"マージの方法を書かない REST", rest + "8/merge", "pass"},

		{"ラベルだけで head が違う", "gh pr merge 10 --merge -R octocat/r", "ask"},
		{"ラベルだけで head が違う REST", rest + "10/merge", "ask"},
		{"head だけでラベルが無い", "gh pr merge 11 --merge -R octocat/r", "ask"},
		{"ラベルを取れなかった", "gh pr merge 9 --merge -R octocat/r", "ask"},
		{"ラベルを取れなかった REST", rest + "9/merge", "ask"},
		{"照会できない", "gh pr merge 999 --merge -R octocat/r", "ask"},
		{"他人が作った PR", "gh pr merge 78 --merge -R octocat/r", "deny"},
		{"他人が作った PR を REST で", rest + "78/merge", "deny"},

		{"ふつうの自分の PR", "gh pr merge 5 --merge -R octocat/r", "ask"},
		{"ふつうの自分の PR を REST で", rest + "5/merge -f merge_method=merge", "ask"},
		{"dependabot の PR", "gh pr merge 501 --merge -R octocat/r", "ask"},

		{"他人が所有するリポジトリ", "gh pr merge 8 --merge -R o/r", "ask"},
		{"他人が所有するリポジトリ REST", "gh api -X PUT repos/o/r/pulls/8/merge", "ask"},
		{"別ホストの同名の所有者", "gh pr merge 8 --merge -R ghe.example.com/octocat/r", "ask"},
		{"対象のリポジトリを書かない", "gh pr merge 8 --merge", "ask"},

		{"--admin", "gh pr merge 8 --merge --admin -R octocat/r", "ask"},
		{"--auto", "gh pr merge 8 --merge --auto -R octocat/r", "ask"},
		{"--delete-branch", "gh pr merge 8 --merge -d -R octocat/r", "ask"},
		{"番号をフラグの後ろに置く", "gh pr merge --merge 8 -R octocat/r", "ask"},
		{"番号を書かない", "gh pr merge --merge -R octocat/r", "ask"},

		// 通すのはマージだけ。bot が作った PR へのほかの書き込みは、他人の PR として deny のまま。
		{"bot のリリース PR の ready", "gh pr ready 8 -R octocat/r", "deny"},
		{"bot のリリース PR の close", "gh pr close 8 -R octocat/r", "deny"},
		{"bot のリリース PR のラベルを外す edit", "gh pr edit 8 --remove-label tagpr -R octocat/r", "deny"},
		{"自分のリリース PR の ready", "gh pr ready 7 -R octocat/r", "ask"},
		{"自分のリリース PR の close", "gh pr close 7 -R octocat/r", "ask"},
		{"自分のリリース PR のラベルを外す edit", "gh pr edit 7 --remove-label tagpr -R octocat/r", "ask"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got, _ := decide(t, t.TempDir(), tc.command); got != tc.want {
				t.Errorf("%s = %s, want %s", tc.command, got, tc.want)
			}
		})
	}
}
