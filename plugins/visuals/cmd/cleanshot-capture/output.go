package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/usadamasa/agents-marketplace/plugins/visuals/cmd/cleanshot-capture/internal/pathutil"
)

// workDir は --out の書き込みを閉じ込める作業ディレクトリ。
type workDir struct {
	// path は symlink を解決した絶対パス。ensureWithin が返すパスと基準を揃える。
	path string
}

// openWorkDir は現在の作業ディレクトリを開く。
func openWorkDir() (*workDir, error) {
	path, err := pathutil.ResolveRealpath(".")
	if err != nil {
		return nil, fmt.Errorf("作業ディレクトリを解決できません: %w", err)
	}
	return &workDir{path: path}, nil
}

// Close は作業ディレクトリを閉じる。
func (d *workDir) Close() error {
	return nil
}

// write は data を dst へ書き出す。途中のディレクトリは作る。dst は ensureWithin が返したパス。
func (d *workDir) write(dst string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
		return fmt.Errorf("出力先ディレクトリを作れません: %w", err)
	}
	if err := os.WriteFile(dst, data, 0o600); err != nil {
		return fmt.Errorf("出力先へ書き込めません (%s): %w", dst, err)
	}
	return nil
}
