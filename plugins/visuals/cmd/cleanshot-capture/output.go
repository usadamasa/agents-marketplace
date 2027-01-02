package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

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

// autoNameStem は defaultFileName が付ける名前の、連番を除いた部分に当たる。
var autoNameStem = regexp.MustCompile(`^(cleanshot-\d{8}-\d{6})(-\d+)?$`)

// write は data を dst へ書き出し、書いたパスを返す。途中のディレクトリは作る。dst は ensureWithin が返したパス。
//
// autoNamed は、名前を利用者が指定せず resolveOutPath が付けたときに true にする。このときは無いときだけ作り、
// 同じ名前が既にあれば次の連番で書く。名前を調べてから書くまでの間に別の撮影が同じ名前を選んでも、前の画像を上書きしない。
// 利用者が名前を指定したときは、その名前へ上書きする。
func (d *workDir) write(dst string, data []byte, autoNamed bool) (string, error) {
	name, err := filepath.Rel(d.path, dst)
	if err != nil {
		return "", fmt.Errorf("出力先を作業ディレクトリからの相対にできません (%s): %w", dst, err)
	}
	if err := d.root.MkdirAll(filepath.Dir(name), 0o750); err != nil {
		return "", fmt.Errorf("出力先ディレクトリを作れません: %w", err)
	}
	if !autoNamed {
		if err := d.root.WriteFile(name, data, 0o600); err != nil {
			return "", fmt.Errorf("出力先へ書き込めません (%s): %w", dst, err)
		}
		return dst, nil
	}

	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(filepath.Base(name), ext)
	if m := autoNameStem.FindStringSubmatch(stem); m != nil {
		stem = m[1]
	}
	candidate := name
	for i := 2; ; i++ {
		err := d.writeNew(candidate, data)
		if err == nil {
			return filepath.Join(d.path, candidate), nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return "", fmt.Errorf("出力先へ書き込めません (%s): %w", filepath.Join(d.path, candidate), err)
		}
		candidate = filepath.Join(filepath.Dir(name), fmt.Sprintf("%s-%d%s", stem, i, ext))
	}
}

// writeNew は name が無いときだけ作って data を書く。既にあれば fs.ErrExist を返す。
func (d *workDir) writeNew(name string, data []byte) error {
	f, err := d.root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}
