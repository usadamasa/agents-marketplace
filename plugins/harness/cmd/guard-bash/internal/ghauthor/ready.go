package ghauthor

// 自動レビューのあるリポジトリで、自分の PR の Draft を確認なしで外してよいかの照会。

// reviewLabel は自動レビュー (claude-review) を起こすラベル。リポジトリに在れば、自動レビューのあるリポジトリとみなす。
const reviewLabel = "claude-review"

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

// ProjectHasReviewLabel は、プロジェクトのリポジトリに自動レビューのラベルがあると確定したときだけ
// true を返す。argv の対象がプロジェクトのリポジトリかは見ないので、InProject と合わせて使う。
func ProjectHasReviewLabel() bool {
	if disabled || projectDir == "" {
		return false
	}
	repo, ok := projectRepo(projectDir)
	return ok && lookupReviewLabel(repo)
}

// reviewLabelFromCLI は repo のラベルを GitHub へ照会する。ラベルが無いと gh は 404 で失敗する。
func reviewLabelFromCLI(r repository) bool {
	out, err := runGH("api", "--hostname", r.Host, "repos/"+r.Owner+"/"+r.Name+"/labels/"+reviewLabel, "--jq", ".name")
	return err == nil && out == reviewLabel
}
