package gh

// workflow run の再実行と workflow の起動 (gh api) の判定。

import (
	"slices"
	"strings"

	"github.com/usadamasa/agents-marketplace/plugins/harness/cmd/guard-bash/internal/argrule"
	"github.com/usadamasa/agents-marketplace/plugins/harness/cmd/guard-bash/internal/ghauthor"
)

// parseAPIRerun は POST repos/{owner}/{repo}/actions/runs/{id}/rerun | rerun-failed-jobs を、
// フィールドを伴わない形に限って読む。
func parseAPIRerun(cl *argrule.Cmdline) (repo, id string, ok bool) {
	c, ok := parseRepoCall(cl)
	if !ok || c.method != "POST" || len(c.fields) > 0 || len(c.rest) != 4 ||
		c.rest[0] != "actions" || c.rest[1] != "runs" || !isNumber(c.rest[2]) ||
		!slices.Contains([]string{"rerun", "rerun-failed-jobs"}, c.rest[3]) {
		return "", "", false
	}
	return c.repo, c.rest[2], true
}

func isAPIRerun(cl *argrule.Cmdline) bool {
	_, _, ok := parseAPIRerun(cl)
	return ok
}

func rerunConfirmedCI(cl *argrule.Cmdline) bool {
	repo, id, _ := parseAPIRerun(cl)
	return ghauthor.OwnedBySelf(repo) && ghauthor.ConfirmedOwnCheckRun(repo, id)
}

// isAPIWorkflowDispatch は POST repos/{owner}/{repo}/actions/workflows/{file | id}/dispatches を、
// フィールドが ref と inputs[<name>] だけの形に限って読む。gh workflow run と同じ操作。
func isAPIWorkflowDispatch(cl *argrule.Cmdline) bool {
	c, ok := parseRepoCall(cl)
	if !ok || c.method != "POST" || len(c.rest) != 4 ||
		c.rest[0] != "actions" || c.rest[1] != "workflows" || c.rest[2] == "" || c.rest[3] != "dispatches" ||
		!c.fields.has("ref") {
		return false
	}
	for k := range c.fields {
		if k != "ref" && (!strings.HasPrefix(k, "inputs[") || !strings.HasSuffix(k, "]")) {
			return false
		}
	}
	return true
}

// apiWorkflowDispatchRule は workflow の起動。何が動くかは workflow が決めるので、リポジトリを問わず確認に回す。
var apiWorkflowDispatchRule = argrule.Check{
	Desc: "gh api --method POST repos/{owner}/{repo}/actions/workflows/{file | id}/dispatches -f ref=<ref> [-f inputs[<name>]=<値>] (フィールドは ref と inputs だけ)",
	Fn:   isAPIWorkflowDispatch,
}

var apiRerunRule = argrule.Check{
	Desc: "gh api --method POST repos/{owner}/{repo}/actions/runs/{id}/rerun | rerun-failed-jobs",
	Fn:   isAPIRerun,
}
