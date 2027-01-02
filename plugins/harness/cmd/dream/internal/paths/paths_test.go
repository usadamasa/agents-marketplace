package paths

import (
	"path/filepath"
	"testing"
)

func TestNew(t *testing.T) {
	tests := []struct {
		name                  string
		state, config         string
		wantConfig, wantState string
	}{
		{
			name:       "XDG が未設定なら home の下の既定の場所",
			wantConfig: "/home/u/.config/claude-harness/dream.yaml",
			wantState:  "/home/u/.local/state/claude-harness",
		},
		{
			name:       "XDG が絶対パスならそれを起点にする",
			state:      "/xdg/state",
			config:     "/xdg/config",
			wantConfig: "/xdg/config/claude-harness/dream.yaml",
			wantState:  "/xdg/state/claude-harness",
		},
		{
			name:       "相対パスと空白だけの XDG は未設定として扱う",
			state:      "relative/state",
			config:     "  ",
			wantConfig: "/home/u/.config/claude-harness/dream.yaml",
			wantState:  "/home/u/.local/state/claude-harness",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := New("/home/u", tc.state, tc.config)
			if got := p.ConfigFile(); got != tc.wantConfig {
				t.Errorf("ConfigFile() = %q; want %q", got, tc.wantConfig)
			}
			if got := p.StateDir(); got != tc.wantState {
				t.Errorf("StateDir() = %q; want %q", got, tc.wantState)
			}
			if got, want := p.LogDir(), filepath.Join(tc.wantState, "dream", "logs"); got != want {
				t.Errorf("LogDir() = %q; want %q", got, want)
			}
		})
	}
}

// XDG が両方とも使えるなら $HOME が無くても解決できる。片方でも使えなければ $HOME が要る。
func TestFromEnv(t *testing.T) {
	t.Run("XDG が両方あれば HOME を見ない", func(t *testing.T) {
		t.Setenv("HOME", "")
		t.Setenv("XDG_STATE_HOME", "/xdg/state")
		t.Setenv("XDG_CONFIG_HOME", "/xdg/config")
		p, err := FromEnv()
		if err != nil {
			t.Fatal(err)
		}
		if p.StateDir() != "/xdg/state/claude-harness" || p.ConfigFile() != "/xdg/config/claude-harness/dream.yaml" {
			t.Errorf("Paths = %+v", p)
		}
	})
	t.Run("XDG が欠けていて HOME が相対パスなら失敗する", func(t *testing.T) {
		t.Setenv("HOME", "relative")
		t.Setenv("XDG_STATE_HOME", "/xdg/state")
		t.Setenv("XDG_CONFIG_HOME", "")
		if p, err := FromEnv(); err == nil {
			t.Errorf("FromEnv() = %+v; want error (相対パスを返さない)", p)
		}
	})
}

func TestClaudeConfigDir(t *testing.T) {
	t.Run("CLAUDE_CONFIG_DIR があればそれ", func(t *testing.T) {
		t.Setenv("CLAUDE_CONFIG_DIR", "/elsewhere/claude")
		if got, err := ClaudeConfigDir(); err != nil || got != "/elsewhere/claude" {
			t.Errorf("ClaudeConfigDir() = %q, %v", got, err)
		}
	})
	t.Run("無ければ ~/.claude", func(t *testing.T) {
		t.Setenv("CLAUDE_CONFIG_DIR", "")
		t.Setenv("HOME", "/home/u")
		if got, err := ClaudeConfigDir(); err != nil || got != "/home/u/.claude" {
			t.Errorf("ClaudeConfigDir() = %q, %v", got, err)
		}
	})
}
