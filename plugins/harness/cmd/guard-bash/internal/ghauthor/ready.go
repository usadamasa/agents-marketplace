package ghauthor

// 自動レビューが risk: low と判定した自分の PR の Draft を、確認なしで外してよいかの照会。

import (
	"encoding/json"
	"fmt"
	"strings"
)

// releaseHeadPrefix は tagpr が作るリリース PR の head ブランチの接頭辞。
// tagpr は PR を作ってからラベルを付けるので、ラベルだけでは付く前のリリース PR を見落とす。
const releaseHeadPrefix = "tagpr-from-"

// ConfirmedOpenable は、argv の対象の Draft を外しても別の操作の引き金にならないと確定したときだけ
// true を返す。リリース PR (ラベルか head のブランチ名で見分ける) と、auto-merge を設定済みで
// Draft の解除がマージにつながる PR は false になる。どれかを確かめられないときも false。
func ConfirmedOpenable(args []string) bool {
	info, ok := authorOnly(args)
	return ok && info.openable
}

// ConfirmedLowRisk は、自動レビュー (gh-manage の claude-review) が argv の PR の最新の commit を
// risk: low と判定したと確定したときだけ true を返す。
//
// ラベル risk: low は push しても外れず、書き込み権限があれば誰でも付けられるので見ない。
// github-actions[bot] が書いたレビューのうち最後の 1 件を読み、レビューした commit が
// 今の head と同じことまで確かめる。
func ConfirmedLowRisk(args []string) bool {
	info, ok := authorOnly(args)
	if !ok || info.url == "" || info.headOID == "" {
		return false
	}
	out, err := lookupReviews(info.url)
	return err == nil && lastReviewIsLow(out, info.headOID)
}

// reviewsJQ は自動レビューだけを、1 行 1 件の JSON で古い順に出す。login の [bot] は利用者の名前に使えない。
const reviewsJQ = `.[] | select(.user.login == "github-actions[bot]" and .user.type == "Bot" and ` +
	`((.body // "") | startswith("<!-- claude-review -->"))) | {commit_id, body}`

// reviewsFromCLI は prURL の PR に付いた自動レビューを GitHub へ照会する。
func reviewsFromCLI(prURL string) (string, error) {
	repo, ok := parseTargetURL(prURL)
	if !ok {
		return "", fmt.Errorf("PR の URL として読めない: %q", prURL)
	}
	number := prURL[strings.LastIndex(prURL, "/")+1:]
	return runGH("api", "--hostname", repo.Host, "--paginate",
		"repos/"+repo.Owner+"/"+repo.Name+"/pulls/"+number+"/reviews?per_page=100", "--jq", reviewsJQ)
}

// verdictMarker は、レビューの本文で判定の JSON の直前に来る行。
const verdictMarker = "<!-- claude-review:data\n"

// lastReviewIsLow は reviewsJQ の出力の最後のレビューが、head を low と判定したものか。
func lastReviewIsLow(out, head string) bool {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	var review struct {
		CommitID string `json:"commit_id"`
		Body     string `json:"body"`
	}
	if json.Unmarshal([]byte(lines[len(lines)-1]), &review) != nil || review.CommitID != head {
		return false
	}
	// 本文には PR に由来する文も載る。判定の行が 1 つに決まらない本文は読まない。
	if strings.Count(review.Body, verdictMarker) != 1 {
		return false
	}
	_, rest, _ := strings.Cut(review.Body, verdictMarker)
	data, _, _ := strings.Cut(rest, "\n")
	var verdict struct {
		Version int    `json:"version"`
		SHA     string `json:"sha"`
		Risk    string `json:"risk"`
		Source  string `json:"source"`
	}
	return json.Unmarshal([]byte(data), &verdict) == nil &&
		verdict.Version == 1 && verdict.SHA == head && verdict.Risk == "low" && verdict.Source == "claude"
}
