package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func hookJSON(t *testing.T, tool string, toolInput map[string]any) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{"tool_name": tool, "tool_input": toolInput, "cwd": "/workspace"})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestRun は stdin の JSON から判定 JSON を出すまでの配線を見る。
// 個々の判定 (パスの許可、走査コマンドの抽出、YAML の読み方) は単体テストが持つ。
func TestRun(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(root, "home")
	configHome := filepath.Join(root, "config")
	configPath := filepath.Join(configHome, "claude-harness", "guard-home-dir.yaml")
	if err := os.MkdirAll(filepath.Dir(configPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath, []byte("allowed_home_directories:\n  - src\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	getenv := func(key string) string {
		if key == "XDG_CONFIG_HOME" {
			return configHome
		}
		return ""
	}

	tests := []struct {
		name string
		in   string
		// wantReason が空なら「出力なし = 通過」を期待する
		wantReason string
	}{
		{
			name: "Read: YAML で許した置き場は通過",
			in:   hookJSON(t, "Read", map[string]any{"file_path": home + "/src/project/main.go"}),
		},
		{
			name:       "Read: 許していないホーム配下は、YAML の置き場を添えて deny",
			in:         hookJSON(t, "Read", map[string]any{"file_path": home + "/Downloads/secret.pdf"}),
			wantReason: configPath,
		},
		{
			name:       "Bash: ホームの走査は deny",
			in:         hookJSON(t, "Bash", map[string]any{"command": "find " + home + " -name '*.md' | head"}),
			wantReason: home,
		},
		{
			name:       "Bash: 許していないホーム配下への cp は deny",
			in:         hookJSON(t, "Bash", map[string]any{"command": "cp ./a.txt " + home + "/.ssh/authorized_keys"}),
			wantReason: home + "/.ssh/authorized_keys",
		},
		{
			name:       "Bash: 許していないホーム配下へのリダイレクトは deny",
			in:         hookJSON(t, "Bash", map[string]any{"command": "echo a >> " + home + "/.zshrc"}),
			wantReason: home + "/.zshrc",
		},
		{
			name: "Bash: YAML で許した置き場への cp は通過",
			in:   hookJSON(t, "Bash", map[string]any{"command": "cp ./a.txt " + home + "/src/a.txt"}),
		},
		{
			name:       "Bash: YAML 自体への cp は deny",
			in:         hookJSON(t, "Bash", map[string]any{"command": "cp ./new.yaml " + configPath}),
			wantReason: "書き換えられません",
		},
		{
			name:       "Bash: YAML 自体へのリダイレクトは deny",
			in:         hookJSON(t, "Bash", map[string]any{"command": "echo '  - .ssh' >> " + configPath}),
			wantReason: "書き換えられません",
		},
		{
			name: "Bash: YAML を読むだけの cp は、YAML の書き換えとして止めない",
			in:   hookJSON(t, "Bash", map[string]any{"command": "cp " + configPath + " ./tmp/guard.yaml"}),
		},
		{
			name:       "Write: YAML 自体への書き込みは deny",
			in:         hookJSON(t, "Write", map[string]any{"file_path": configPath}),
			wantReason: configPath,
		},
		{
			name: "Glob: path が空なら通過",
			in:   hookJSON(t, "Glob", map[string]any{"pattern": "**/*.go"}),
		},
		{
			name: "対象外のツールは通過",
			in:   hookJSON(t, "WebFetch", map[string]any{}),
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var out strings.Builder
			if err := run(strings.NewReader(tc.in), &out, home, getenv); err != nil {
				t.Fatalf("run() = %v, want nil", err)
			}
			got := out.String()
			if tc.wantReason == "" {
				if got != "" {
					t.Errorf("出力なしを期待したが %q", got)
				}
				return
			}
			var resp denyResponse
			if err := json.Unmarshal([]byte(got), &resp); err != nil {
				t.Fatalf("deny の JSON を読めない: %v: %q", err, got)
			}
			o := resp.HookSpecificOutput
			if o.HookEventName != "PreToolUse" || o.PermissionDecision != "deny" {
				t.Errorf("PreToolUse の deny を期待したが %+v", o)
			}
			if !strings.Contains(o.PermissionDecisionReason, tc.wantReason) {
				t.Errorf("理由に %q が含まれない: %q", tc.wantReason, o.PermissionDecisionReason)
			}
		})
	}
}

func TestRunInvalidJSON(t *testing.T) {
	var out strings.Builder
	if err := run(strings.NewReader("{not json"), &out, t.TempDir(), func(string) string { return "" }); err == nil {
		t.Errorf("壊れた JSON でエラーを期待したが nil (出力 %q)", out.String())
	}
}
