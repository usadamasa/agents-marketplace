package ghauthor

import (
	"fmt"
	"strings"
)

// Run は workflow run の、再実行してよいかを決める属性。
type Run struct {
	Event string
	Path  string
	Actor string
}

// codeQLPath は GitHub の default setup の CodeQL の run の path。event は PR でも "dynamic" になる。
const codeQLPath = "dynamic/github-code-scanning/codeql"

// lookupRun は run の照会。テストで差し替える。
var lookupRun = runFromCLI

func runFromCLI(repo, id string) (Run, error) {
	out, err := runGH("api", "repos/"+repo+"/actions/runs/"+id, "--jq", `[.event, .path, .actor.login] | join(" ")`)
	if err != nil {
		return Run{}, err
	}
	f := strings.Fields(out)
	if len(f) != 3 {
		return Run{}, fmt.Errorf("gh api: run を読めない: %q", out)
	}
	return Run{Event: f[0], Path: f[1], Actor: f[2]}, nil
}

// ConfirmedOwnCheckRun は run が、自分が起こした PR の検査だと確定したときだけ true を返す。
//
// 検査とみなすのは event が pull_request の run と CodeQL だけ。ほかの event には、再実行すると
// 検査のほかの結果を残すものがある。push は設定の反映やリリース、pull_request_target は
// 自動レビュー (再実行は回数の上限に数えられない)、workflow_dispatch は Claude を呼ぶ評価を動かす。
// bot の PR の run も外す。検査が通ると、予約済みの auto-merge がマージやリリースを進めうるため。
func ConfirmedOwnCheckRun(repo, id string) bool {
	if disabled || !repoRe.MatchString(repo) || !numberRe.MatchString(id) {
		return false
	}
	run, err := lookupRun(repo, id)
	if err != nil || (run.Event != "pull_request" && run.Path != codeQLPath) {
		return false
	}
	self, err := lookups.selfLogin()
	return err == nil && strings.EqualFold(run.Actor, self)
}
