package main

import "testing"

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
