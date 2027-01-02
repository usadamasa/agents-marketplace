// Package paths は dream が触る設定と state の絶対パスを解決する。
//
// どちらも XDG Base Directory に従い、Claude Code が管理する ~/.claude/ には置かない。利用者が書く設定 (dream.yaml) は
// config ($XDG_CONFIG_HOME、無ければ ~/.config) の claude-harness/ に置く。guard-home-dir.yaml と同じディレクトリになる。
// dream が書く state (収集の記録、候補、ログ) は state ($XDG_STATE_HOME、無ければ ~/.local/state) の claude-harness/ に置く。
package paths

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// appName は XDG config / state の下で harness plugin が占めるディレクトリ名。
const appName = "claude-harness"

// Paths は XDG config / state の起点から設定と state の絶対パスを解決する。
// 起点を明示的に受け取るので、テストは $HOME / $XDG_* に当たる値を一時ディレクトリへ差し替えられる。
type Paths struct {
	configDir string
	stateDir  string
}

// New は home と xdgStateHome ($XDG_STATE_HOME の値)、xdgConfigHome ($XDG_CONFIG_HOME の値) を起点にした Paths を作る。
// XDG の値が絶対パスでなければ、XDG Base Directory の決まりに合わせて未設定として扱い、home の下の既定の場所を使う。
// home は絶対パスを渡す (FromEnv が確かめる)。
func New(home, xdgStateHome, xdgConfigHome string) Paths {
	return Paths{
		configDir: filepath.Join(xdgBase(xdgConfigHome, home, ".config"), appName),
		stateDir:  filepath.Join(xdgBase(xdgStateHome, home, ".local", "state"), appName),
	}
}

// xdgBase は XDG 変数の値が絶対パスでなければ home 配下の既定値を返す。
func xdgBase(value, home string, fallback ...string) string {
	if filepath.IsAbs(value) {
		return value
	}
	return filepath.Join(append([]string{home}, fallback...)...)
}

// homeDir は $HOME を返す。空か相対パスなら置き場を決められないので失敗にする。
func homeDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("ホームディレクトリの取得に失敗: %w", err)
	}
	if !filepath.IsAbs(home) {
		return "", fmt.Errorf("ホームディレクトリの取得に失敗: $HOME が絶対パスでない (%q)", home)
	}
	return home, nil
}

// FromEnv は $HOME と $XDG_STATE_HOME / $XDG_CONFIG_HOME から Paths を作る。環境変数を読む入口はここだけにする。
// どちらかの XDG 変数が使えず、$HOME も使えないときは失敗にする (相対パスを返さない)。
func FromEnv() (Paths, error) {
	state, config := os.Getenv("XDG_STATE_HOME"), os.Getenv("XDG_CONFIG_HOME")
	home := ""
	if !filepath.IsAbs(state) || !filepath.IsAbs(config) {
		h, err := homeDir()
		if err != nil {
			return Paths{}, err
		}
		home = h
	}
	return New(home, state, config), nil
}

// ClaudeConfigDir は Claude Code の設定ディレクトリ。$CLAUDE_CONFIG_DIR があればそれ、無ければ ~/.claude。
func ClaudeConfigDir() (string, error) {
	if dir := strings.TrimSpace(os.Getenv("CLAUDE_CONFIG_DIR")); dir != "" {
		return dir, nil
	}
	home, err := homeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".claude"), nil
}

// ConfigFile は dream の設定ファイル (<XDG config>/claude-harness/dream.yaml) のパス。無くてもよく、その場合は規約なしで動く。
func (p Paths) ConfigFile() string {
	return filepath.Join(p.configDir, "dream.yaml")
}

// StateDir は harness plugin の state を置くディレクトリ。dream の置き場は dream.Dir がここから導出する。
func (p Paths) StateDir() string {
	return p.stateDir
}

// LogDir は dream のログを置くディレクトリ (<state>/dream/logs)。Stop hook が起こした harvest の stderr を受ける。
// dream.Prune の対象 (harvest/、candidates/) の外なので、掃除はされない。
func (p Paths) LogDir() string {
	return filepath.Join(p.stateDir, "dream", "logs")
}
