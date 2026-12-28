package gh

// gh pr / gh issue と同じ操作をする REST の形 (gh api) の判定。
//
// gh pr は GraphQL を使うので、REST しか通らない環境 (Claude Code のクラウドのセッション) では使えない。
// 同じ操作を gh pr と同じ基準で振り分ける。ここに無い形は、非 GET の gh api として deny に残る。

import (
	"regexp"
	"slices"
	"strings"

	"github.com/spf13/pflag"

	"github.com/usadamasa/agents-marketplace/plugins/harness/cmd/guard-bash/internal/argrule"
	"github.com/usadamasa/agents-marketplace/plugins/harness/cmd/guard-bash/internal/ghauthor"
)

// prOp は REST の書き込みが当たる操作。
type prOp int

const (
	// opOpen は PR の作成とコメントの投稿。作成者を問わない。
	opOpen prOp = iota
	// opText は題・本文と assignee の変更。
	opText
	// opReviewLabel は allowLabels のラベル 1 つの付け外し。
	opReviewLabel
	// opKindLabel は種類と area のラベルの追加 (kindlabel.go)。
	opKindLabel
	// opReady は Draft の解除。
	opReady
	// opMerge は merge。
	opMerge
	// opIssueCreate は issue の作成。
	opIssueCreate
	// opIssueEdit は issue のラベル・milestone・type の変更と、assignee の置き換え。
	opIssueEdit
	// opOther は close・reopen、base の変更、Draft へ戻す操作。
	opOther
)

// apiPRWrite は gh api で送る PR の書き込み。
type apiPRWrite struct {
	op prOp
	// repo は対象の owner/repo。
	repo string
	// target は ghauthor の照会へ渡す argv。opOpen と opIssueCreate では nil。
	target []string
	// added は assignee の追加だけの書き込みで足す login。ほかの書き込みでは nil。
	added []string
}

// selfAssign は、自分が所有するリポジトリで自分だけを assignee に足す形か。
// 足しても PR / issue の中身は変わらず、自分で外せるので、作成者を問わない。
func selfAssign(logins []string, ownRepo func() bool) bool {
	return len(logins) > 0 && !slices.ContainsFunc(logins, func(l string) bool { return !ghauthor.IsSelf(l) }) && ownRepo()
}

// repoSegmentRe は owner / repo として受け付ける形。{owner} のプレースホルダと .. は外れる。
var repoSegmentRe = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)

// repoCall は repos/{owner}/{repo}/ の下への gh api の呼び出し。
type repoCall struct {
	method string
	repo   string
	// rest は repos/{owner}/{repo}/ より後ろのパス。1 つ以上ある。
	rest   []string
	fields apiFieldSet
}

// parseRepoCall は argv を repoCall として読む。読めない形は ok=false。
// リクエストの中身を変える、ここに宣言の無いフラグ (--input、--header、--hostname など) が付く形も読まない。
func parseRepoCall(cl *argrule.Cmdline) (c repoCall, ok bool) {
	if cl.Args[0] != "gh" {
		return c, false
	}
	fs, pos, ok := argrule.ParseStrict(cl.Args[1:], func(fs *pflag.FlagSet) {
		fs.StringP("method", "X", "", "")
		fs.StringArrayP("field", "F", nil, "")
		fs.StringArrayP("raw-field", "f", nil, "")
		fs.StringP("jq", "q", "", "")
		fs.StringP("template", "t", "", "")
		fs.Bool("silent", false, "")
		fs.BoolP("include", "i", false, "")
	})
	if !ok || len(pos) != 2 || pos[0] != "api" {
		return c, false
	}
	typed, _ := fs.GetStringArray("field")
	raw, _ := fs.GetStringArray("raw-field")
	if c.fields, ok = parseFields(typed, raw); !ok {
		return c, false
	}
	c.method, _ = fs.GetString("method")
	if c.method == "" && len(c.fields) > 0 {
		c.method = "POST"
	}

	path := strings.Split(strings.TrimPrefix(pos[1], "/"), "/")
	if len(path) < 4 || path[0] != "repos" || !repoSegmentRe.MatchString(path[1]) || !repoSegmentRe.MatchString(path[2]) {
		return c, false
	}
	c.repo, c.rest = path[1]+"/"+path[2], path[3:]
	return c, true
}

// parseAPIPRWrite は argv を PR / issue の書き込みとして読む。読めない形は ok=false。
func parseAPIPRWrite(cl *argrule.Cmdline) (w apiPRWrite, ok bool) {
	c, ok := parseRepoCall(cl)
	if !ok {
		return w, false
	}
	w.repo = c.repo
	method, rest, fields := c.method, c.rest, c.fields
	if method == "POST" && slices.Equal(rest, []string{"pulls"}) {
		w.op = opOpen
		return w, fields.only("title", "body", "head", "base", "draft", "maintainer_can_modify") &&
			fields.has("title") && fields.has("head") && fields.has("base")
	}
	if method == "POST" && slices.Equal(rest, []string{"issues"}) {
		w.op = opIssueCreate
		return w, fields.only("title", "body", "labels[]", "assignees[]", "milestone", "type") && fields.has("title")
	}
	if len(rest) < 2 || !isNumber(rest[1]) {
		return w, false
	}
	w.op, ok = classifyPRWrite(method, rest[0]+"/"+strings.Join(rest[2:], "/"), fields)
	if ok && method == "POST" && slices.Equal(rest[2:], []string{"assignees"}) {
		w.added = fields["assignees[]"]
	}
	if ok && w.op != opOpen {
		if rest[0] == "issues" {
			w.target = ghauthor.RESTIssueArgs(c.repo, rest[1])
		} else {
			w.target = ghauthor.RESTPRArgs(c.repo, rest[1])
		}
	}
	return w, ok
}

// classifyPRWrite は番号を除いたパス (pulls/ や issues/labels) とメソッドから操作を決める。
func classifyPRWrite(method, path string, fields apiFieldSet) (prOp, bool) {
	if name, found := strings.CutPrefix(path, "issues/labels/"); found && method == "DELETE" {
		if slices.Contains(allowLabels, name) {
			return opReviewLabel, len(fields) == 0
		}
		return opIssueEdit, len(fields) == 0 && name != "" && !strings.Contains(name, "/")
	}
	switch method + " " + path {
	case "POST issues/comments":
		return opOpen, fields.only("body") && fields.has("body")
	case "PATCH pulls/":
		if fields.only("title", "body") {
			return opText, len(fields) > 0
		}
		return opOther, fields.only("title", "body", "state", "base")
	case "POST issues/assignees", "DELETE issues/assignees":
		return opText, fields.only("assignees[]") && len(fields) > 0
	case "POST issues/labels":
		if labels := fields["labels[]"]; len(labels) == 1 && slices.Contains(allowLabels, labels[0]) {
			return opReviewLabel, fields.only("labels[]")
		} else if onlyKindLabels(labels) {
			return opKindLabel, fields.only("labels[]")
		}
		return opIssueEdit, fields.only("labels[]") && len(fields) > 0
	case "PATCH issues/":
		if fields.only("title", "body") {
			return opText, len(fields) > 0
		}
		if fields.only("title", "body", "labels[]", "assignees[]", "milestone", "type") {
			return opIssueEdit, true
		}
		return opOther, fields.only("title", "body", "labels[]", "assignees[]", "milestone", "type", "state", "state_reason")
	case "PUT pulls/merge":
		return opMerge, fields.only("merge_method", "commit_title", "commit_message", "sha")
	// ccr/ は、クラウドのセッションの GitHub の proxy が GraphQL の代わりに出すエンドポイント。
	case "POST pulls/ccr/ready_for_review":
		return opReady, len(fields) == 0
	case "POST pulls/ccr/convert_to_draft":
		return opOther, len(fields) == 0
	}
	return opOther, false
}

// apiFieldSet は -F / -f で渡したフィールドの、キーから値の並びへの対応。
type apiFieldSet map[string][]string

// parseFields は -F (typed) と -f (raw) の値を読む。
// -F の @<file> はファイルの中身を送る。gh pr の --body-file に当たる body のほかでは読まない。
func parseFields(typed, raw []string) (apiFieldSet, bool) {
	set := apiFieldSet{}
	for i, f := range append(slices.Clone(typed), raw...) {
		k, v, ok := strings.Cut(f, "=")
		if !ok || (i < len(typed) && strings.HasPrefix(v, "@") && k != "body") {
			return nil, false
		}
		set[k] = append(set[k], v)
	}
	return set, true
}

func (s apiFieldSet) has(key string) bool { return len(s[key]) > 0 }

// only は keys に無いキーを含まないか。
func (s apiFieldSet) only(keys ...string) bool {
	for k := range s {
		if !slices.Contains(keys, k) {
			return false
		}
	}
	return true
}

func isAPIPRWrite(cl *argrule.Cmdline) bool {
	_, ok := parseAPIPRWrite(cl)
	return ok
}

// apiPRWriteAllowed は確認なしに通してよいか。条件は対応する gh pr の allow と揃える。
func apiPRWriteAllowed(cl *argrule.Cmdline) bool {
	w, _ := parseAPIPRWrite(cl)
	switch w.op {
	case opOpen:
		return true
	case opText:
		return ghauthor.AuthoredBySelf(w.target) || selfAssign(w.added, func() bool { return ghauthor.OwnedBySelf(w.repo) })
	case opReviewLabel:
		return ghauthor.AuthoredBySelf(w.target)
	case opKindLabel:
		return ownPR(w.target, w.repo)
	case opReady:
		return readyArgsConfirmed(w.target)
	case opMerge:
		return releaseMergeArgsConfirmed(w.target)
	case opIssueCreate:
		return ghauthor.OwnedBySelf(w.repo)
	case opIssueEdit:
		// PR のラベルは issues/{n} でも変えられる。種類と area のほかのラベルは自動化の引き金になりうるので、issue に限る。
		return ownIssue(w.target, w.repo)
	}
	return false
}

// apiPRWriteByOther は他人の PR への書き込みと確定したか。bot の PR の merge は gh pr merge と同じく ask へ委ねる。
func apiPRWriteByOther(cl *argrule.Cmdline) bool {
	w, _ := parseAPIPRWrite(cl)
	return w.target != nil && ghauthor.AuthoredByOther(w.target) &&
		(w.op != opMerge || !ghauthor.AuthoredByBot(w.target))
}

const apiPRWriteDesc = "gh api で gh pr / gh issue と同じ操作をする REST の形 " +
	"(POST .../pulls、POST .../issues、PATCH .../issues/{n}、POST .../issues/{n}/comments、PATCH .../pulls/{n}、.../issues/{n}/assignees、.../issues/{n}/labels、" +
	"PUT .../pulls/{n}/merge、POST .../pulls/{n}/ccr/ready_for_review | convert_to_draft)"

var apiPRWriteRule = argrule.Check{Desc: apiPRWriteDesc, Fn: isAPIPRWrite}
