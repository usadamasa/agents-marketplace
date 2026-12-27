package gh

// 自分が所有するリポジトリの issue の作成・編集を、確認なしで通す gh issue の形。

import (
	"strings"

	"github.com/spf13/pflag"

	"github.com/usadamasa/agents-marketplace/plugins/harness/cmd/guard-bash/internal/argrule"
	"github.com/usadamasa/agents-marketplace/plugins/harness/cmd/guard-bash/internal/ghauthor"
)

// ownIssue は target が、自分が所有するリポジトリの、自分が作成した issue だと確定したか。
func ownIssue(target []string, repo string) bool {
	return ghauthor.OwnedBySelf(repo) && ghauthor.AuthoredBySelf(target) && ghauthor.ConfirmedIssue(target)
}

// issueWriteFlags は gh issue create と edit に共通の、確認なしで通すフラグ。
func issueWriteFlags(fs *pflag.FlagSet) {
	fs.StringP("repo", "R", "", "")
	fs.StringP("title", "t", "", "")
	fs.StringP("body", "b", "", "")
	fs.StringP("body-file", "F", "", "")
	fs.StringP("milestone", "m", "", "")
	fs.String("type", "", "")
}

// parseIssueWrite は gh issue <verb> を、flags のほかのフラグ (--attach など) を許さずに読む。
// -R の値が空 (変数展開など) の形は、対象が決まらないので読まない。
func parseIssueWrite(cl *argrule.Cmdline, verb string, flags argrule.FlagSpec) (pos []string, repo string, ok bool) {
	if cl.Args[0] != "gh" {
		return nil, "", false
	}
	fs, pos, ok := argrule.ParseStrict(cl.Args[1:], func(fs *pflag.FlagSet) {
		issueWriteFlags(fs)
		flags(fs)
	})
	if !ok || len(pos) < 2 || pos[0] != "issue" || pos[1] != verb {
		return nil, "", false
	}
	repo, _ = fs.GetString("repo")
	return pos[2:], repo, repo != "" || !fs.Changed("repo")
}

func parseIssueCreate(cl *argrule.Cmdline) (repo string, ok bool) {
	pos, repo, ok := parseIssueWrite(cl, "create", func(fs *pflag.FlagSet) {
		fs.StringArrayP("assignee", "a", nil, "")
		fs.StringArrayP("label", "l", nil, "")
		fs.StringArrayP("project", "p", nil, "")
		fs.StringP("template", "T", "", "")
	})
	return repo, ok && len(pos) == 0
}

func parseIssueEdit(cl *argrule.Cmdline) (repo string, ok bool) {
	pos, repo, ok := parseIssueWrite(cl, "edit", func(fs *pflag.FlagSet) {
		for _, f := range []string{"add-assignee", "remove-assignee", "add-label", "remove-label", "add-project", "remove-project"} {
			fs.StringArray(f, nil, "")
		}
		fs.Bool("remove-milestone", false, "")
	})
	if !ok || len(pos) != 1 {
		return "", false
	}
	if strings.Contains(pos[0], "://") {
		return pos[0], repo == ""
	}
	return repo, true
}

func isIssueCreate(cl *argrule.Cmdline) bool {
	_, ok := parseIssueCreate(cl)
	return ok
}

func isIssueEdit(cl *argrule.Cmdline) bool {
	_, ok := parseIssueEdit(cl)
	return ok
}

func issueCreateInOwnRepo(cl *argrule.Cmdline) bool {
	repo, _ := parseIssueCreate(cl)
	return ghauthor.OwnedBySelf(repo)
}

func issueEditInOwnRepo(cl *argrule.Cmdline) bool {
	repo, _ := parseIssueEdit(cl)
	return ownIssue(cl.Args, repo)
}
