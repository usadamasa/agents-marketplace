package ghauthor

import (
	"os"
	"os/exec"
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

// ラベルの照会先はプロジェクトの remote から決め、決められないときは照会せずに false にする。
func TestProjectHasReviewLabel(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	defer SetForTest(Stub{ReviewRepos: []string{"owner/reviewed"}})()

	cases := []struct {
		name   string
		remote string
		want   bool
	}{
		{"ラベルのあるリポジトリ", "https://github.com/owner/reviewed.git", true},
		{"ラベルの無いリポジトリ", "https://github.com/owner/plain.git", false},
		{"remote が無い", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			gitCmds := [][]string{{"init", "-q"}}
			if tc.remote != "" {
				gitCmds = append(gitCmds, []string{"remote", "add", "origin", tc.remote})
			}
			for _, args := range gitCmds {
				if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
					t.Fatalf("git %v: %v: %s", args, err, out)
				}
			}
			SetProjectDir(dir)
			SetWorkdir(dir)
			t.Cleanup(func() { SetProjectDir(""); SetWorkdir("") })

			if got := ProjectHasReviewLabel(); got != tc.want {
				t.Errorf("ProjectHasReviewLabel() = %v, want %v", got, tc.want)
			}
			DisableLookup()
			if ProjectHasReviewLabel() {
				t.Error("DisableLookup の後なのに確定した")
			}
		})
	}
}
