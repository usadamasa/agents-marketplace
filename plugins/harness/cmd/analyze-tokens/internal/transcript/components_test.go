package transcript

import (
	"fmt"
	"path/filepath"
	"testing"
)

// userTextLine は利用者の発話 1 行。content は文字列。
func userTextLine(uuid, ts, text string) string {
	return fmt.Sprintf(`{"type":"user","uuid":%q,"isSidechain":false,"timestamp":%q,"message":{"role":"user","content":%q}}`, uuid, ts, text)
}

func TestParseFileKeepsSkillAndSubagentTypeOfToolUse(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s1.jsonl")
	writeJSONL(t, path,
		assistantLine("m1", ts0, "claude-opus-5", fxUsage{input: 1, output: 1},
			toolUseBlock("tu1", "Skill", map[string]any{"skill": "harness:guard-bash"}),
			toolUseBlock("tu2", "Agent", map[string]any{"subagent_type": "plugin-dev:skill-reviewer", "prompt": "x"}),
			toolUseBlock("tu3", "Read", map[string]any{"file_path": "/x"}),
		),
	)
	s, err := parseFile(path, "s1", "proj", false, newDedup())
	if err != nil {
		t.Fatal(err)
	}
	uses := s.Turns[0].ToolUses
	if len(uses) != 3 {
		t.Fatalf("tool_use = %d, want 3", len(uses))
	}
	if uses[0].Skill != "harness:guard-bash" || uses[0].SubagentType != "" {
		t.Errorf("Skill の tool_use: %+v", uses[0])
	}
	if uses[1].SubagentType != "plugin-dev:skill-reviewer" || uses[1].Skill != "" {
		t.Errorf("Agent の tool_use: %+v", uses[1])
	}
	if uses[2].Skill != "" || uses[2].SubagentType != "" {
		t.Errorf("ほかの tool_use に skill / subagent_type は付かない: %+v", uses[2])
	}
}

func TestParseFileCollectsSlashCommands(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s1.jsonl")
	writeJSONL(t, path,
		// 2 つの並びのどちらも、発話の先頭が command のタグで始まる
		userTextLine("u1", ts0, "<command-message>crit:crit</command-message>\n<command-name>/crit:crit</command-name>\n<command-args>x</command-args>"),
		userTextLine("u2", ts1, "<command-name>/clear</command-name>\n            <command-message>clear</command-message>"),
		// content が text block の配列の行
		`{"type":"user","uuid":"u3","timestamp":"`+ts2+`","message":{"role":"user","content":[{"type":"text","text":"<command-name>/dev-workflow:open-pr</command-name>"}]}}`,
		// 本文の途中にタグの文字列があるだけの発話は command ではない
		userTextLine("u4", ts2, "この filter は <command-name>/foo</command-name> を拾う"),
		// tool_result の中の文字列も command ではない
		userResultLine(ts2, "tu1", `"<command-name>/bar</command-name>"`),
		assistantLine("m1", ts2, "claude-opus-5", fxUsage{input: 1, output: 1}, textBlock("ok")),
	)
	s, err := parseFile(path, "s1", "proj", false, newDedup())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range s.Commands {
		got = append(got, c.Name+"@"+c.TS.Format("15:04"))
	}
	want := []string{"crit:crit@10:00", "clear@10:01", "dev-workflow:open-pr@10:02"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("commands = %v, want %v", got, want)
	}
}

func TestLoadDedupesSlashCommandsAcrossFiles(t *testing.T) {
	// resume / fork は利用者の発話も新しいファイルへ写す。同じ uuid は 1 回だけ数える。
	root := t.TempDir()
	cmd := userTextLine("u1", ts0, "<command-name>/crit:crit</command-name>")
	writeJSONL(t, filepath.Join(root, "proj", "a.jsonl"),
		cmd,
		assistantLine("m1", ts1, "claude-opus-5", fxUsage{input: 1, output: 1}, textBlock("ok")),
	)
	writeJSONL(t, filepath.Join(root, "proj", "b.jsonl"),
		cmd,
		assistantLine("m1", ts1, "claude-opus-5", fxUsage{input: 1, output: 1}, textBlock("ok")),
		userTextLine("u2", ts2, "<command-name>/crit:crit</command-name>"),
		assistantLine("m2", ts2, "claude-opus-5", fxUsage{input: 1, output: 1}, textBlock("ok")),
	)
	loaded, err := Load(root, Options{All: true, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, s := range loaded.Sessions {
		total += len(s.Commands)
	}
	if total != 2 {
		t.Errorf("commands = %d, want 2 (u1 は 2 ファイルにあるが 1 回)", total)
	}
}
