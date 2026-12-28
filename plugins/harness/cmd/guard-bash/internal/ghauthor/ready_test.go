package ghauthor

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// openable は、リリース PR でも auto-merge を設定済みでもないと出力から確かめられたときだけ true になる。
func TestParseViewOpenable(t *testing.T) {
	const author = `"author":{"is_bot":false,"login":"octocat"}`
	cases := []struct {
		name string
		out  string
		want bool
	}{
		{"普通の PR", `{` + author + `,"labels":[],"headRefName":"feature-x","autoMergeRequest":null}`, true},
		{"auto-merge を設定済み", `{` + author + `,"labels":[],"headRefName":"feature-x","autoMergeRequest":{"mergeMethod":"MERGE"}}`, false},
		{"リリース PR のラベル", `{` + author + `,"labels":[{"name":"tagpr"}],"headRefName":"feature-x","autoMergeRequest":null}`, false},
		{"ラベルが付く前のリリース PR", `{` + author + `,"labels":[],"headRefName":"tagpr-from-2026.1227.0","autoMergeRequest":null}`, false},
		{"labels が無い出力", `{` + author + `,"headRefName":"feature-x","autoMergeRequest":null}`, false},
		{"headRefName が無い出力", `{` + author + `,"labels":[],"autoMergeRequest":null}`, false},
		{"autoMergeRequest が無い出力", `{` + author + `,"labels":[],"headRefName":"feature-x"}`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseView(tc.out)
			if err != nil {
				t.Fatalf("parseView() = %v", err)
			}
			if got.openable != tc.want {
				t.Errorf("openable = %v, want %v", got.openable, tc.want)
			}
		})
	}
}

// releasePR は、ラベル tagpr と head の接頭辞 tagpr-from- の両方を出力から確かめられたときだけ true になる。
func TestParseViewReleasePR(t *testing.T) {
	const author = `"author":{"is_bot":true,"login":"app/tagpr-bot"}`
	cases := []struct {
		name string
		out  string
		want bool
	}{
		{"ラベルと head が揃う", `{` + author + `,"labels":[{"name":"tagpr"}],"headRefName":"tagpr-from-2026.1227.0"}`, true},
		{"ラベルだけ", `{` + author + `,"labels":[{"name":"tagpr"}],"headRefName":"feature-x"}`, false},
		{"head だけ", `{` + author + `,"labels":[],"headRefName":"tagpr-from-2026.1227.0"}`, false},
		{"head が接頭辞を途中に含むだけ", `{` + author + `,"labels":[{"name":"tagpr"}],"headRefName":"feat/tagpr-from-x"}`, false},
		{"headRefName が無い出力", `{` + author + `,"labels":[{"name":"tagpr"}]}`, false},
		{"labels が無い出力", `{` + author + `,"headRefName":"tagpr-from-2026.1227.0"}`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseView(tc.out)
			if err != nil {
				t.Fatalf("parseView() = %v", err)
			}
			if got.releasePR != tc.want {
				t.Errorf("releasePR = %v, want %v", got.releasePR, tc.want)
			}
		})
	}
}

// review は reviewsJQ が出す 1 件分の行を作る。
func review(t *testing.T, commit, body string) string {
	t.Helper()
	b, err := json.Marshal(map[string]string{"commit_id": commit, "body": body})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// 最後のレビューが、今の head を low と判定したと読めたときだけ true になる。
func TestLastReviewIsLow(t *testing.T) {
	head, old := strings.Repeat("a", 40), strings.Repeat("b", 40)
	body := func(version, sha, risk, source string) string {
		return "<!-- claude-review -->\n要約\n<!-- claude-review:agent 回し直しは要らない。 -->\n<!-- claude-review:data\n" +
			`{"version":` + version + `,"sha":"` + sha + `","risk":"` + risk + `","source":"` + source + `"}` + "\n-->\n"
	}
	low, high := body("1", head, "low", "claude"), body("1", head, "high", "claude")
	cases := []struct {
		name string
		out  string
		want bool
	}{
		{"最新の commit が low", review(t, head, low), true},
		{"古い commit の high の後に最新の commit が low", review(t, old, body("1", old, "high", "claude")) + "\n" + review(t, head, low), true},

		{"最新の commit が high", review(t, head, high), false},
		{"low の後に回し直して high", review(t, head, low) + "\n" + review(t, head, high), false},
		{"古い commit の low", review(t, old, body("1", old, "low", "claude")), false},
		{"レビューの commit だけが古い", review(t, old, low), false},
		{"判定の sha だけが古い", review(t, head, body("1", old, "low", "claude")), false},
		{"レビューを得られなかった", review(t, head, body("1", head, "low", "error")), false},
		{"知らない version", review(t, head, body("2", head, "low", "claude")), false},
		{"判定の行が 2 つある", review(t, head, low+low), false},
		{"判定の行が無い", review(t, head, "<!-- claude-review -->\n"), false},
		{"判定が壊れている", review(t, head, "<!-- claude-review:data\n{\n-->"), false},
		{"出力が JSON でない", "x", false},
		{"レビューが無い", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := lastReviewIsLow(tc.out, head); got != tc.want {
				t.Errorf("lastReviewIsLow() = %v, want %v", got, tc.want)
			}
		})
	}
}

// レビューの照会に失敗したときと、照会を止めた後は、low だと確定させない。
func TestConfirmedLowRisk(t *testing.T) {
	defer SetForTest(Stub{
		Self:    "octocat",
		Authors: map[string]string{"pr 5": "octocat"},
		LowRisk: map[string]bool{"pr 5": true},
	})()

	if !ConfirmedLowRisk(argv("gh pr ready 5")) {
		t.Fatal("前提: low と判定された PR は確定するはず")
	}
	DisableLookup()
	if ConfirmedLowRisk(argv("gh pr ready 5")) {
		t.Error("DisableLookup の後なのに確定した")
	}
	SetWorkdir("")
	lookupReviews = func(string) (string, error) { return lowRiskReviewForTest, errors.New("timeout") }
	if ConfirmedLowRisk(argv("gh pr ready 5")) {
		t.Error("照会に失敗したのに確定した")
	}
}
