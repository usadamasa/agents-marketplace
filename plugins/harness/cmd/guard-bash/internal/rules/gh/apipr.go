package gh

// gh pr / gh issue comment と同じ操作をする REST の形 (gh api) の判定。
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
	// opReady は Draft の解除。
	opReady
	// opMerge は merge。
	opMerge
	// opOther は close・reopen、base の変更、ほかのラベル、Draft へ戻す操作。
	opOther
)

// apiPRWrite は gh api で送る PR の書き込み。
type apiPRWrite struct {
	op prOp
	// target は ghauthor の照会へ渡す argv。opOpen では nil。
	target []string
}

// repoSegmentRe は owner / repo として受け付ける形。{owner} のプレースホルダと .. は外れる。
var repoSegmentRe = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)

// parseAPIPRWrite は argv を PR の書き込みとして読む。読めない形は ok=false。
// リクエストの中身を変える、ここに宣言の無いフラグ (--input、--header、--hostname など) が付く形も読まない。
func parseAPIPRWrite(cl *argrule.Cmdline) (w apiPRWrite, ok bool) {
	if cl.Args[0] != "gh" {
		return w, false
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
		return w, false
	}
	typed, _ := fs.GetStringArray("field")
	raw, _ := fs.GetStringArray("raw-field")
	fields, ok := parseFields(typed, raw)
	if !ok {
		return w, false
	}
	method, _ := fs.GetString("method")
	if method == "" && len(fields) > 0 {
		method = "POST"
	}

	path := strings.Split(strings.TrimPrefix(pos[1], "/"), "/")
	if len(path) < 4 || path[0] != "repos" || !repoSegmentRe.MatchString(path[1]) || !repoSegmentRe.MatchString(path[2]) {
		return w, false
	}
	rest := path[3:]
	if method == "POST" && slices.Equal(rest, []string{"pulls"}) {
		return apiPRWrite{op: opOpen}, fields.only("title", "body", "head", "base", "draft", "maintainer_can_modify") &&
			fields.has("title") && fields.has("head") && fields.has("base")
	}
	if len(rest) < 2 || !isNumber(rest[1]) {
		return w, false
	}
	w.op, ok = classifyPRWrite(method, rest[0]+"/"+strings.Join(rest[2:], "/"), fields)
	if ok && w.op != opOpen {
		w.target = ghauthor.RESTPRArgs(path[1]+"/"+path[2], rest[1])
	}
	return w, ok
}

// classifyPRWrite は番号を除いたパス (pulls/ や issues/labels) とメソッドから操作を決める。
func classifyPRWrite(method, path string, fields apiFieldSet) (prOp, bool) {
	if name, found := strings.CutPrefix(path, "issues/labels/"); found && method == "DELETE" {
		if slices.Contains(allowLabels, name) {
			return opReviewLabel, len(fields) == 0
		}
		return opOther, len(fields) == 0 && name != "" && !strings.Contains(name, "/")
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
		}
		return opOther, fields.only("labels[]") && len(fields) > 0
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
	case opText, opReviewLabel:
		return ghauthor.AuthoredBySelf(w.target)
	case opReady:
		return readyArgsConfirmed(w.target)
	}
	return false
}

// apiPRWriteByOther は他人の PR への書き込みと確定したか。bot の PR の merge は gh pr merge と同じく ask へ委ねる。
func apiPRWriteByOther(cl *argrule.Cmdline) bool {
	w, _ := parseAPIPRWrite(cl)
	return w.target != nil && ghauthor.AuthoredByOther(w.target) &&
		(w.op != opMerge || !ghauthor.AuthoredByBot(w.target))
}

const apiPRWriteDesc = "gh api で gh pr / gh issue comment と同じ操作をする REST の形 " +
	"(POST .../pulls、POST .../issues/{n}/comments、PATCH .../pulls/{n}、.../issues/{n}/assignees、.../issues/{n}/labels、" +
	"PUT .../pulls/{n}/merge、POST .../pulls/{n}/ccr/ready_for_review | convert_to_draft)"

var apiPRWriteRule = argrule.Check{Desc: apiPRWriteDesc, Fn: isAPIPRWrite}
