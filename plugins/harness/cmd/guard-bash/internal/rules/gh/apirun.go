package gh

// workflow run の再実行 (gh api) の判定。

import (
	"slices"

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

var apiRerunRule = argrule.Check{
	Desc: "gh api --method POST repos/{owner}/{repo}/actions/runs/{id}/rerun | rerun-failed-jobs",
	Fn:   isAPIRerun,
}
