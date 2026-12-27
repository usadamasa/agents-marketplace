package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/usadamasa/agents-marketplace/plugins/visuals/cmd/cleanshot-capture/internal/pathutil"
)

// workDir は --out の書き込みを閉じ込める作業ディレクトリ。
//
// ensureWithin が判定した後でも、パスの途中は symlink へ差し替えられる。パスを開き直さず、
// 開いておいたディレクトリからの相対 (openat) で書き、外を指す symlink は os.Root に拒ませる。
type workDir struct {
	root *os.Root
	// path は symlink を解決した絶対パス。ensureWithin が返すパスと基準を揃える。
	path string
}

// openWorkDir は現在の作業ディレクトリを開く。
func openWorkDir() (*workDir, error) {
	root, err := os.OpenRoot(".")
	if err != nil {
		return nil, fmt.Errorf("作業ディレクトリを開けません: %w", err)
	}
	path, err := pathutil.ResolveRealpath(".")
	if err != nil {
		_ = root.Close()
		return nil, fmt.Errorf("作業ディレクトリを解決できません: %w", err)
	}
	return &workDir{root: root, path: path}, nil
}

// Close は作業ディレクトリを閉じる。
func (d *workDir) Close() error {
	return d.root.Close()
}

// write は data を dst へ書き出す。途中のディレクトリは作る。dst は ensureWithin が返したパス。
func (d *workDir) write(dst string, data []byte) error {
	name, err := filepath.Rel(d.path, dst)
	if err != nil {
		return fmt.Errorf("出力先を作業ディレクトリからの相対にできません (%s): %w", dst, err)
	}
	if err := d.root.MkdirAll(filepath.Dir(name), 0o750); err != nil {
		return fmt.Errorf("出力先ディレクトリを作れません: %w", err)
	}
	if err := d.root.WriteFile(name, data, 0o600); err != nil {
		return fmt.Errorf("出力先へ書き込めません (%s): %w", dst, err)
	}
	return nil
}
