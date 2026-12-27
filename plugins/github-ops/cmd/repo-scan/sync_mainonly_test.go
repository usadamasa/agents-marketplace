package main

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// runMainOnly は `repo-scan sync --main-only <repo>` を CLI の入口から実行し、出力の JSON を返す。
func runMainOnly(t *testing.T, repo string) RepoSync {
	t.Helper()
	res := runSyncCLI(t, "--main-only", repo)
	if len(res.Repos) != 1 {
		t.Fatalf("repos = %+v, want exactly one", res.Repos)
	}
	return res.Repos[0]
}

func runSyncCLI(t *testing.T, args ...string) SyncResult {
	t.Helper()
	var out bytes.Buffer
	cmd := newRootCmd()
	cmd.SetOut(&out)
	cmd.SetArgs(append([]string{"sync"}, args...))
	if err := cmd.Execute(); err != nil {
		t.Fatalf("sync %v: %v", args, err)
	}
	var res SyncResult
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, out.String())
	}
	return res
}

// snapshot は worktree の HEAD・index・全ファイルの中身と、リポジトリの stash の一覧を 1 つの文字列にする。
func snapshot(t *testing.T, wt string) string {
	t.Helper()
	var b strings.Builder
	b.WriteString("HEAD " + gitT(t, wt, "rev-parse", "--abbrev-ref", "HEAD") + gitT(t, wt, "rev-parse", "HEAD"))
	b.WriteString("index\n" + gitT(t, wt, "ls-files", "--stage"))
	b.WriteString("stash\n" + gitT(t, wt, "stash", "list", "--format=%H"))
	err := filepath.WalkDir(wt, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Name() == ".git" {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		content, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		b.WriteString("file " + p + "\n" + string(content))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func assertUnchanged(t *testing.T, wt, before string) {
	t.Helper()
	if got := snapshot(t, wt); got != before {
		t.Errorf("%s changed:\n--- before\n%s\n--- after\n%s", wt, before, got)
	}
}

// addBystander は、フラグの無い sync なら rebase される worktree (独自の commit、main からの遅れ、
// 重ならない未 commit の変更) を作り、テストの終わりに変わっていないことを確かめる。
func addBystander(t *testing.T, f fixture) {
	t.Helper()
	wt := addWorktree(t, f.work, "feat/bystander")
	writeCommit(t, wt, "own.txt", "own\n", "bystander commit")
	writeFile(t, filepath.Join(wt, "own.txt"), "unstaged\n")
	writeFile(t, filepath.Join(wt, "staged.txt"), "staged\n")
	gitT(t, wt, "add", "staged.txt")
	writeFile(t, filepath.Join(wt, "untracked.txt"), "untracked\n")
	f.advanceOrigin(t, "behind.txt", "behind\n")
	gitT(t, f.work, "pull", "--ff-only", "origin", "main")
	before := snapshot(t, wt)
	t.Cleanup(func() { assertUnchanged(t, wt, before) })
}

func resolved(t *testing.T, path string) string {
	t.Helper()
	p, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func assertMain(t *testing.T, m MainSync, status, reason, worktree string, updated bool) {
	t.Helper()
	if m.Status != status || m.Reason != reason {
		t.Errorf("main = %q/%q (%s), want %q/%q", m.Status, m.Reason, m.Detail, status, reason)
	}
	if m.Worktree == nil || *m.Worktree != worktree {
		t.Errorf("worktree = %v, want %q", m.Worktree, worktree)
	}
	if m.WorktreeUpdated == nil || *m.WorktreeUpdated != updated {
		t.Errorf("worktree_updated = %v, want %v", m.WorktreeUpdated, updated)
	}
}

func TestSyncMainOnly_FastForwardsCleanMain(t *testing.T) {
	f := newFixture(t)
	addBystander(t, f)
	old := rev(t, f.work, "main")
	newSHA := f.advanceOrigin(t, "g.txt", "b\n")

	r := runMainOnly(t, f.work)

	assertMain(t, r.Main, statusFastForwarded, "", resolved(t, f.work), true)
	if r.Main.Old != old || r.Main.New != newSHA {
		t.Errorf("old/new = %s/%s, want %s/%s", r.Main.Old, r.Main.New, old, newSHA)
	}
	if got := rev(t, f.work, "HEAD"); got != newSHA {
		t.Errorf("HEAD = %s, want %s", got, newSHA)
	}
	if got := readFile(t, filepath.Join(f.work, "g.txt")); got != "b\n" {
		t.Errorf("g.txt = %q", got)
	}
	if len(r.Branches) != 0 || len(r.StrayBranches) != 0 {
		t.Errorf("branches = %v, stray = %v, want none", r.Branches, r.StrayBranches)
	}
}

func TestSyncMainOnly_UpToDate(t *testing.T) {
	f := newFixture(t)
	addBystander(t, f)
	before := snapshot(t, f.work)

	r := runMainOnly(t, f.work)

	assertMain(t, r.Main, statusUpToDate, "", resolved(t, f.work), false)
	assertUnchanged(t, f.work, before)
}

func TestSyncMainOnly_LeavesOverlappingChangesAlone(t *testing.T) {
	tests := []struct {
		name  string
		path  string
		setup func(t *testing.T, f fixture)
	}{
		{name: "unstaged", path: "f.txt", setup: func(t *testing.T, f fixture) {
			writeFile(t, filepath.Join(f.work, "f.txt"), "mine\n")
		}},
		{name: "staged", path: "f.txt", setup: func(t *testing.T, f fixture) {
			writeFile(t, filepath.Join(f.work, "f.txt"), "mine\n")
			gitT(t, f.work, "add", "f.txt")
		}},
		{name: "未追跡", path: "g.txt", setup: func(t *testing.T, f fixture) {
			writeFile(t, filepath.Join(f.work, "g.txt"), "mine\n")
		}},
		{name: "ignore 済みの未追跡", path: "g.txt", setup: func(t *testing.T, f fixture) {
			writeFile(t, filepath.Join(f.work, ".git", "info", "exclude"), "g.txt\n")
			writeFile(t, filepath.Join(f.work, "g.txt"), "mine\n")
		}},
		{name: "merge.autoStash が有効", path: "f.txt", setup: func(t *testing.T, f fixture) {
			gitT(t, f.work, "config", "merge.autoStash", "true")
			writeFile(t, filepath.Join(f.work, "f.txt"), "mine\n")
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t)
			addBystander(t, f)
			tt.setup(t, f)
			f.advanceOrigin(t, tt.path, "theirs\n")
			before := snapshot(t, f.work)

			r := runMainOnly(t, f.work)

			assertMain(t, r.Main, statusSkipped, reasonFFFailed, resolved(t, f.work), false)
			assertUnchanged(t, f.work, before)
		})
	}
}

func TestSyncMainOnly_KeepsChangesInOtherFiles(t *testing.T) {
	f := newFixture(t)
	addBystander(t, f)
	writeFile(t, filepath.Join(f.work, "f.txt"), "unstaged\n")
	writeFile(t, filepath.Join(f.work, "staged.txt"), "staged\n")
	gitT(t, f.work, "add", "staged.txt")
	writeFile(t, filepath.Join(f.work, "untracked.txt"), "untracked\n")
	status := gitT(t, f.work, "status", "--porcelain")
	newSHA := f.advanceOrigin(t, "g.txt", "b\n")

	r := runMainOnly(t, f.work)

	assertMain(t, r.Main, statusFastForwarded, "", resolved(t, f.work), true)
	if got := rev(t, f.work, "HEAD"); got != newSHA {
		t.Errorf("HEAD = %s, want %s", got, newSHA)
	}
	if got := gitT(t, f.work, "status", "--porcelain"); got != status {
		t.Errorf("status = %q, want %q", got, status)
	}
	for name, want := range map[string]string{
		"f.txt": "unstaged\n", "staged.txt": "staged\n", "untracked.txt": "untracked\n", "g.txt": "b\n",
	} {
		if got := readFile(t, filepath.Join(f.work, name)); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	if got := stashList(t, f.work); len(got) != 0 {
		t.Errorf("stash list = %v, want empty", got)
	}
}

func TestSyncMainOnly_MovesOnlyTheRefWhenMainIsCheckedOutNowhere(t *testing.T) {
	f := newFixture(t)
	addBystander(t, f)
	gitT(t, f.work, "switch", "-c", "feat/here")
	writeCommit(t, f.work, "here.txt", "here\n", "feat here")
	writeFile(t, filepath.Join(f.work, "f.txt"), "dirty\n")
	newSHA := f.advanceOrigin(t, "f.txt", "theirs\n")
	before := snapshot(t, f.work)

	r := runMainOnly(t, f.work)

	assertMain(t, r.Main, statusFastForwarded, "", "", false)
	if got := rev(t, f.work, "refs/heads/main"); got != newSHA {
		t.Errorf("main = %s, want %s", got, newSHA)
	}
	assertUnchanged(t, f.work, before)
}

func TestSyncMainOnly_ReportsTheLinkedWorktreeThatHasMain(t *testing.T) {
	f := newFixture(t)
	addBystander(t, f)
	gitT(t, f.work, "switch", "-c", "feat/here")
	wt := filepath.Join(t.TempDir(), "main-wt")
	gitT(t, f.work, "worktree", "add", wt, "main")
	newSHA := f.advanceOrigin(t, "g.txt", "b\n")
	before := snapshot(t, f.work)

	r := runMainOnly(t, f.work)

	assertMain(t, r.Main, statusFastForwarded, "", resolved(t, wt), true)
	if got := rev(t, wt, "HEAD"); got != newSHA {
		t.Errorf("HEAD of the main worktree = %s, want %s", got, newSHA)
	}
	assertUnchanged(t, f.work, before)
}

func TestSyncMainOnly_SkipsDivergedMain(t *testing.T) {
	f := newFixture(t)
	addBystander(t, f)
	writeCommit(t, f.work, "local.txt", "x\n", "local only")
	f.advanceOrigin(t, "g.txt", "b\n")
	before := snapshot(t, f.work)

	r := runMainOnly(t, f.work)

	assertMain(t, r.Main, statusSkipped, reasonDiverged, resolved(t, f.work), false)
	assertUnchanged(t, f.work, before)
}

func TestSyncMainOnly_SkipsOperationInProgress(t *testing.T) {
	tests := []struct {
		name  string
		state string
		start func(t *testing.T, f fixture)
	}{
		{name: "merge", state: "MERGE_HEAD", start: func(t *testing.T, f fixture) {
			gitT(t, f.work, "switch", "-c", "side", "HEAD~1")
			writeCommit(t, f.work, "side.txt", "side\n", "side")
			gitT(t, f.work, "switch", "main")
			gitT(t, f.work, "merge", "--no-ff", "--no-commit", "side")
		}},
		{name: "rebase", state: "rebase-merge", start: func(t *testing.T, f fixture) {
			if err := gitCmd(f.work, "rebase", "--exec", "false", "HEAD~1").Run(); err == nil {
				t.Fatal("setup: expected the rebase to stop at the failing exec")
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t)
			addBystander(t, f)
			tt.start(t, f)
			f.advanceOrigin(t, "g.txt", "b\n")
			mainBefore := rev(t, f.work, "refs/heads/main")
			before := snapshot(t, f.work)

			r := runMainOnly(t, f.work)

			assertMain(t, r.Main, statusSkipped, reasonOperationInProgress, resolved(t, f.work), false)
			assertUnchanged(t, f.work, before)
			if got := rev(t, f.work, "refs/heads/main"); got != mainBefore {
				t.Errorf("main = %s, want %s", got, mainBefore)
			}
			gp := strings.TrimSpace(gitT(t, f.work, "rev-parse", "--path-format=absolute", "--git-path", tt.state))
			if _, err := os.Stat(gp); err != nil {
				t.Errorf("the %s in progress was aborted: %v", tt.name, err)
			}
		})
	}
}

func TestSyncMainOnly_RequiresRepository(t *testing.T) {
	// ghq を呼ぶ前に断ることを確かめるため、PATH を空のディレクトリにする
	t.Setenv("PATH", t.TempDir())
	for _, args := range [][]string{
		{"sync", "--main-only"},
		{"sync", "--main-only", ""},
		{"sync", "--main-only", "--owner", "alice"},
	} {
		var out bytes.Buffer
		cmd := newRootCmd()
		cmd.SetOut(&out)
		cmd.SetArgs(args)
		err := cmd.Execute()
		if err == nil || !strings.Contains(err.Error(), "--main-only requires a repository") {
			t.Errorf("%v: err = %v, want a missing repository error", args, err)
		}
		if out.Len() != 0 {
			t.Errorf("%v: output = %q, want empty", args, out.String())
		}
	}
}

func TestSync_WithoutMainOnlyOmitsWorktreeKeys(t *testing.T) {
	f := newFixture(t)
	f.advanceOrigin(t, "g.txt", "b\n")

	res := runSyncCLI(t, f.work)

	if m := res.Repos[0].Main; m.Worktree != nil || m.WorktreeUpdated != nil {
		t.Errorf("main = %+v, want no worktree keys without --main-only", m)
	}
}
