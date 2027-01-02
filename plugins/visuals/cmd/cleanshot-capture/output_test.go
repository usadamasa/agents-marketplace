package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func mustMkdir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o750); err != nil {
		t.Fatalf("準備に失敗: %v", err)
	}
}

func mustSymlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Fatalf("準備に失敗: %v", err)
	}
}

func mustRename(t *testing.T, from, to string) {
	t.Helper()
	if err := os.Rename(from, to); err != nil {
		t.Fatalf("準備に失敗: %v", err)
	}
}

// openTestWorkDir は dir を作業ディレクトリにして開く。
func openTestWorkDir(t *testing.T, dir string) *workDir {
	t.Helper()
	t.Chdir(dir)
	wd, err := openWorkDir()
	if err != nil {
		t.Fatalf("予期しないエラー: %v", err)
	}
	t.Cleanup(func() { _ = wd.Close() })
	return wd
}

func TestWorkDirWrite(t *testing.T) {
	cwd := t.TempDir()
	mustMkdir(t, filepath.Join(cwd, "tmp"))
	mustSymlink(t, "tmp", filepath.Join(cwd, "relative-link"))
	mustSymlink(t, filepath.Join(cwd, "tmp"), filepath.Join(cwd, "absolute-link"))
	wd := openTestWorkDir(t, cwd)

	tests := []struct {
		name string
		out  string
		want string
	}{
		{name: "作業ディレクトリ直下", out: "a.png", want: "a.png"},
		{name: "相対パス", out: "./tmp/b.png", want: "tmp/b.png"},
		{name: "作業ディレクトリの中の絶対パス", out: filepath.Join(cwd, "tmp", "c.png"), want: "tmp/c.png"},
		{name: "無い中間ディレクトリは作る", out: "new/deep/d.png", want: "new/deep/d.png"},
		{name: "中を指す相対の symlink", out: "relative-link/e.png", want: "tmp/e.png"},
		{name: "中を指す絶対の symlink", out: "absolute-link/f.png", want: "tmp/f.png"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dst, err := wd.ensureWithin(tt.out)
			if err != nil {
				t.Fatalf("予期しないエラー: %v", err)
			}
			if _, err := wd.write(dst, []byte("image-bytes"), false); err != nil {
				t.Fatalf("予期しないエラー: %v", err)
			}
			got, err := os.ReadFile(filepath.Join(cwd, tt.want))
			if err != nil {
				t.Fatalf("出力を読めない: %v", err)
			}
			if string(got) != "image-bytes" {
				t.Errorf("内容 = %q, want image-bytes", got)
			}
		})
	}
}

// 名前を調べてから書くまでの間に、別の撮影が同じ名前で書くことがある。
// 自動で付けた名前なら、前の画像を残して次の連番で書く。
func TestWorkDirWriteAutoNamedDoesNotOverwrite(t *testing.T) {
	cwd := t.TempDir()
	wd := openTestWorkDir(t, cwd)
	now := time.Date(2026, 12, 29, 10, 20, 30, 0, time.UTC)
	dst, err := wd.ensureWithin(resolveOutPath("", "tmp", "capture.png", now))
	if err != nil {
		t.Fatalf("予期しないエラー: %v", err)
	}
	first := filepath.Join(wd.path, "tmp", "cleanshot-20261229-102030.png")
	if dst != first {
		t.Fatalf("dst = %s, want %s", dst, first)
	}

	// 別の撮影が、同じ名前とその次の連番を先に書いた
	mustMkdir(t, filepath.Dir(first))
	taken := []string{first, filepath.Join(wd.path, "tmp", "cleanshot-20261229-102030-2.png")}
	for _, p := range taken {
		if err := os.WriteFile(p, []byte("other-capture"), 0o600); err != nil {
			t.Fatalf("準備に失敗: %v", err)
		}
	}

	got, err := wd.write(dst, []byte("image-bytes"), true)
	if err != nil {
		t.Fatalf("予期しないエラー: %v", err)
	}
	if want := filepath.Join(wd.path, "tmp", "cleanshot-20261229-102030-3.png"); got != want {
		t.Errorf("書いたパス = %s, want %s", got, want)
	}
	if b, err := os.ReadFile(got); err != nil || string(b) != "image-bytes" {
		t.Errorf("書いたファイルの内容 = %q (err: %v), want image-bytes", b, err)
	}
	for _, p := range taken {
		if b, err := os.ReadFile(p); err != nil || string(b) != "other-capture" {
			t.Errorf("%s の内容 = %q (err: %v), want other-capture のまま", p, b, err)
		}
	}
}

// 利用者が名前を指定したときは、既にあるファイルへ上書きする。
func TestWorkDirWriteNamedOverwrites(t *testing.T) {
	cwd := t.TempDir()
	wd := openTestWorkDir(t, cwd)
	if err := os.WriteFile(filepath.Join(cwd, "a.png"), []byte("old"), 0o600); err != nil {
		t.Fatalf("準備に失敗: %v", err)
	}
	dst, err := wd.ensureWithin("a.png")
	if err != nil {
		t.Fatalf("予期しないエラー: %v", err)
	}

	got, err := wd.write(dst, []byte("image-bytes"), false)
	if err != nil {
		t.Fatalf("予期しないエラー: %v", err)
	}
	if got != dst {
		t.Errorf("書いたパス = %s, want %s", got, dst)
	}
	if b, err := os.ReadFile(dst); err != nil || string(b) != "image-bytes" {
		t.Errorf("内容 = %q (err: %v), want image-bytes", b, err)
	}
}

// 出力先を判定してから書くまでの間に、同じ利用者のほかのプロセスはパスを差し替えられる。
func TestWorkDirWriteStaysInsideAfterSwap(t *testing.T) {
	tests := []struct {
		name string
		out  string
		swap func(t *testing.T, cwd, outside string)
	}{
		{
			name: "出力先のディレクトリを symlink へ差し替える",
			out:  "tmp/a.png",
			swap: func(t *testing.T, cwd, outside string) {
				mustRename(t, filepath.Join(cwd, "tmp"), filepath.Join(cwd, "moved"))
				mustSymlink(t, outside, filepath.Join(cwd, "tmp"))
			},
		},
		{
			name: "まだ無い中間ディレクトリを symlink で作る",
			out:  "new/a.png",
			swap: func(t *testing.T, cwd, outside string) {
				mustSymlink(t, outside, filepath.Join(cwd, "new"))
			},
		},
		{
			name: "出力先のファイルを symlink で作る",
			out:  "tmp/a.png",
			swap: func(t *testing.T, cwd, outside string) {
				mustSymlink(t, filepath.Join(outside, "a.png"), filepath.Join(cwd, "tmp", "a.png"))
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cwd, outside := t.TempDir(), t.TempDir()
			mustMkdir(t, filepath.Join(cwd, "tmp"))
			wd := openTestWorkDir(t, cwd)
			dst, err := wd.ensureWithin(tt.out)
			if err != nil {
				t.Fatalf("予期しないエラー: %v", err)
			}

			tt.swap(t, cwd, outside)

			if _, err := wd.write(dst, []byte("image-bytes"), false); err == nil {
				t.Error("エラーを期待したが nil")
			}
			entries, err := os.ReadDir(outside)
			if err != nil {
				t.Fatalf("読めません: %v", err)
			}
			if len(entries) != 0 {
				t.Errorf("作業ディレクトリの外に書かれました: %v", entries)
			}
		})
	}
}

// 作業ディレクトリ自体を差し替えられても、開いた時点のディレクトリへ書く。
func TestWorkDirWriteFollowsOpenedDirectory(t *testing.T) {
	parent, outside := t.TempDir(), t.TempDir()
	cwd, moved := filepath.Join(parent, "work"), filepath.Join(parent, "moved")
	mustMkdir(t, cwd)
	wd := openTestWorkDir(t, cwd)
	dst, err := wd.ensureWithin("a.png")
	if err != nil {
		t.Fatalf("予期しないエラー: %v", err)
	}

	mustRename(t, cwd, moved)
	mustSymlink(t, outside, cwd)

	if _, err := wd.write(dst, []byte("image-bytes"), false); err != nil {
		t.Fatalf("予期しないエラー: %v", err)
	}
	if _, err := os.Stat(filepath.Join(moved, "a.png")); err != nil {
		t.Errorf("開いたディレクトリに書かれていません: %v", err)
	}
	if _, err := os.Stat(filepath.Join(outside, "a.png")); err == nil {
		t.Error("差し替えた先に書かれました")
	}
}
