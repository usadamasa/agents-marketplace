// Package statefs は dream が state と memory のファイルを読み書きする差し込み口と、その上の共通の作法を持つ。
// ファイルの読み書きは afero.Fs に任せ、afero が持たないプロセス間の lock と同一ファイルの判定を足す。本番は OS、テストは statefsmem を渡す。
// 作法は、書きかけを読ませない原子的な書き込み、「無ければ正常系、壊れていればエラー」の JSON の読み込み、
// 置き場の古いファイルを mtime で消す掃除の 3 つ。
package statefs

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"syscall"
	"time"

	"github.com/spf13/afero"
)

// FS は dream のファイル操作。
type FS interface {
	afero.Fs
	// Lock は path の排他の lock を取れるまで待つ。path がディレクトリならそれ自体、無ければ空のファイルを作って対象にする。
	Lock(path string) (Held, error)
	// SameFile は a と b が同じファイルを指すかを返す。
	SameFile(a, b os.FileInfo) bool
}

// Held は持っている lock。
type Held interface {
	Unlock() error
}

// OS は実際のファイルシステムの FS を返す。lock は flock で、同じファイルを開いたプロセスの間で排他になる。
func OS() FS {
	return osFS{Fs: afero.NewOsFs()}
}

type osFS struct {
	afero.Fs
}

func (osFS) Lock(path string) (Held, error) {
	f, err := openLockTarget(path)
	if err != nil {
		return nil, err
	}
	for {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX) // #nosec G115 -- fd は小さい非負の整数
		if !errors.Is(err, syscall.EINTR) {
			break
		}
	}
	if err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("%s の lock を取れません: %w", path, err)
	}
	return &osHeld{file: f}, nil
}

func (osFS) SameFile(a, b os.FileInfo) bool {
	return os.SameFile(a, b)
}

// osHeld は OS の FS の lock。
type osHeld struct {
	file *os.File
}

// Unlock は file を閉じて lock を離す。
func (h *osHeld) Unlock() error {
	return h.file.Close()
}

func openLockTarget(path string) (*os.File, error) {
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		return os.Open(path) // #nosec G304 -- 呼び出し元が state 配下のパスを渡す
	}
	return os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600) // #nosec G304 -- 呼び出し元が state 配下のパスを渡す
}

// ReadJSON は path の JSON を v へ読む。ファイルが無ければ (false, nil) で v に触らない。
// 読めない・JSON として壊れている・型が合わない場合はエラーで、無いのとは区別する。エラーのときも v に触らない
// (json.Unmarshal は型の合わない欄の前までを書いてから失敗するので、先に v と同じ型の空の値へ読んで確かめる)。
func ReadJSON(fsys FS, path string, v any) (bool, error) {
	data, err := afero.ReadFile(fsys, path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, fmt.Errorf("%s の読み込みに失敗: %w", path, err)
	}
	if t := reflect.TypeOf(v); t != nil && t.Kind() == reflect.Pointer {
		if err := json.Unmarshal(data, reflect.New(t.Elem()).Interface()); err != nil {
			return false, fmt.Errorf("%s のパースに失敗: %w", path, err)
		}
	}
	if err := json.Unmarshal(data, v); err != nil {
		return false, fmt.Errorf("%s のパースに失敗: %w", path, err)
	}
	return true, nil
}

// WriteFileAtomic は data を path へ原子的に書く。
// 一時ファイルは path と同じディレクトリに tmpPattern の名前で作る。別のファイルシステムだと rename が
// 原子的でなくなり、読み手が書きかけを読むため。rename 前に失敗したら一時ファイルを消す。
// 消し損ねたものを拾うのは置き場の掃除 (dream.Prune) で、掃除の対象外の場所に書くなら残骸は残る。
func WriteFileAtomic(fsys FS, path, tmpPattern string, data []byte) error {
	dir := filepath.Dir(path)
	if err := fsys.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("%s の作成に失敗: %w", dir, err)
	}
	tmp, err := afero.TempFile(fsys, dir, tmpPattern)
	if err != nil {
		return fmt.Errorf("一時ファイルの作成に失敗: %w", err)
	}
	if err := writeAndClose(tmp, data); err != nil {
		return errors.Join(err, fsys.Remove(tmp.Name()))
	}
	if err := fsys.Rename(tmp.Name(), path); err != nil {
		return errors.Join(fmt.Errorf("%s への置き換えに失敗: %w", path, err), fsys.Remove(tmp.Name()))
	}
	return nil
}

// writeAndClose は f へ data を書き切って閉じる。Close の失敗も書き込みの失敗として返す。
func writeAndClose(f afero.File, data []byte) error {
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return fmt.Errorf("一時ファイルへの書き込みに失敗: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("一時ファイルのクローズに失敗: %w", err)
	}
	return nil
}

// PruneDir は dir 直下の通常ファイルのうち mtime が cutoff 以前のものを消し、消した数を返す。
// dir が空文字列か、存在しない場合は何もしない。サブディレクトリは触らない。
//
// 拡張子で絞らないのは、置き場の中身が全て書き手の書き出し (と消し損ねた一時ファイル) で、
// 名前で選り分ける意味が無いため。判定に mtime を使うのは中身をパースせずに済ませるためで、
// 壊れたファイルも同じ規則で消える。
//
// 走査のあとに別プロセスが消したファイル (ErrNotExist) は数えずに飛ばす。それ以外の失敗では
// そこで止め、それまでに消した数を返す。
func PruneDir(fsys FS, dir string, cutoff time.Time) (int, error) {
	if dir == "" {
		return 0, nil
	}
	entries, err := afero.ReadDir(fsys, dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, nil
		}
		return 0, fmt.Errorf("%s の走査に失敗: %w", dir, err)
	}
	removed := 0
	for _, info := range entries {
		if info.IsDir() || info.ModTime().After(cutoff) {
			continue
		}
		if err := fsys.Remove(filepath.Join(dir, info.Name())); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return removed, fmt.Errorf("%s の削除に失敗: %w", info.Name(), err)
		}
		removed++
	}
	return removed, nil
}
