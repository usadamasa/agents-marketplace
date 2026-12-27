package ghauthor

import (
	"os/exec"
	"testing"
)

// 対象を書かない形は、gh と同じく GH_REPO、cwd の remote の順に所有者を決める。
func TestOwnedBySelf(t *testing.T) {
	t.Setenv("GH_HOST", "")
	t.Setenv("GH_REPO", "")
	t.Cleanup(SetForTest(Stub{Self: "octocat"}))
	repo := func(url string) string {
		dir := t.TempDir()
		for _, args := range [][]string{{"init", "-q"}, {"remote", "add", "origin", url}} {
			if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v: %s", args, err, out)
			}
		}
		return dir
	}
	mine, others := repo("git@github.com:octocat/r.git"), repo("https://github.com/o/r.git")
	cases := []struct {
		name, dir, arg, ghRepo string
		want                   bool
	}{
		{"cwd が自分のリポジトリ", mine, "", "", true},
		{"cwd が他人のリポジトリ", others, "", "", false},
		{"cwd が git の外", t.TempDir(), "", "", false},
		{"-R は cwd より優先", mine, "o/r", "", false},
		{"GH_REPO は cwd より優先", mine, "", "o/r", false},
		{"issue の URL", others, "https://github.com/octocat/r/issues/3", "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("GH_REPO", tc.ghRepo)
			SetWorkdir(tc.dir)
			if got := OwnedBySelf(tc.arg); got != tc.want {
				t.Errorf("OwnedBySelf(%q) = %v, want %v", tc.arg, got, tc.want)
			}
		})
	}

	SetWorkdir(mine)
	t.Setenv("GH_HOST", "ghe.example.com")
	if OwnedBySelf("octocat/r") {
		t.Error("GH_HOST があるのに所有者を確定した")
	}
	t.Setenv("GH_HOST", "")
	DisableLookup()
	if OwnedBySelf("octocat/r") {
		t.Error("DisableLookup の後に所有者を確定した")
	}
}
