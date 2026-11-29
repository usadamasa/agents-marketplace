package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const selfSession = "self-session"

// 呼び出し元のセッションの pid。プロセスの親子は次の形を基本にする。
//
//	1 ─ selfPID (対話のセッション)
//	      └ hookPID (commit の後に動く hook のスクリプト)
//	           └ reviewPID (hook が Agent SDK で起こした裏のレビュー)
//	1 ─ otherPID (利用者が別のタブで開いた対話のセッション)
//	1 ─ printPID (別の端末から起こした claude -p)
const (
	selfPID   = 100
	hookPID   = 200
	reviewPID = 300
	otherPID  = 400
	printPID  = 500
)

func selfEntry(root string) registryEntry {
	return registryEntry{PID: selfPID, SessionID: selfSession, CWD: root, Kind: "interactive", Entrypoint: "cli", Name: "self"}
}

func reviewEntry(cwd string) registryEntry {
	return registryEntry{PID: reviewPID, SessionID: "review", CWD: cwd, Kind: "interactive", Entrypoint: "sdk-py", Name: "review"}
}

func otherEntry(cwd string) registryEntry {
	return registryEntry{PID: otherPID, SessionID: "other", CWD: cwd, Kind: "interactive", Entrypoint: "cli", Name: "other"}
}

func printEntry(cwd string) registryEntry {
	return registryEntry{PID: printPID, SessionID: "print", CWD: cwd, Kind: "interactive", Entrypoint: "sdk-cli", Name: "print"}
}

// baseProcs は上の図の親子 (pid → ppid) を返す。
func baseProcs() map[int]int {
	return map[int]int{1: 0, selfPID: 1, hookPID: selfPID, reviewPID: hookPID, otherPID: 1, printPID: 1}
}

func pids(fs []finding) []int {
	var out []int
	for _, f := range fs {
		out = append(out, f.entry.PID)
	}
	return out
}

func newRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return root
}

// =============================================================================
// classify: 登録とプロセスの親子から、worktree を使っているプロセスを分ける
// =============================================================================

func TestClassify_NoOtherSession(t *testing.T) {
	root := newRoot(t)
	snap := snapshot{entries: []registryEntry{selfEntry(root)}, procs: baseProcs()}
	if fs := classify(snap, selfSession, root); len(fs) != 0 {
		t.Fatalf("findings = %v, want none (the calling session itself is not a finding)", pids(fs))
	}
}

func TestClassify_DescendantOfCallerIsWaitable(t *testing.T) {
	root := newRoot(t)
	snap := snapshot{entries: []registryEntry{selfEntry(root), reviewEntry(root)}, procs: baseProcs()}
	fs := classify(snap, selfSession, root)
	if len(fs) != 1 {
		t.Fatalf("findings = %v, want [%d]", pids(fs), reviewPID)
	}
	f := fs[0]
	if f.class != classWaitable {
		t.Errorf("class = %v, want classWaitable", f.class)
	}
	if f.hookPID != hookPID {
		t.Errorf("hookPID = %d, want %d (the caller's direct child on the way to the process)", f.hookPID, hookPID)
	}
	if !strings.Contains(f.evidence, "100") {
		t.Errorf("evidence = %q, want it to name the caller's pid", f.evidence)
	}
}

func TestClassify_OtherInteractiveSessionIsPersistent(t *testing.T) {
	root := newRoot(t)
	snap := snapshot{entries: []registryEntry{selfEntry(root), otherEntry(root)}, procs: baseProcs()}
	fs := classify(snap, selfSession, root)
	if len(fs) != 1 || fs[0].class != classPersistent {
		t.Fatalf("findings = %+v, want one classPersistent", fs)
	}
	if !strings.Contains(fs[0].evidence, "cli") {
		t.Errorf("evidence = %q, want it to name the entrypoint", fs[0].evidence)
	}
}

func TestClassify_PersistentKinds(t *testing.T) {
	root := newRoot(t)
	tests := []struct {
		name string
		e    registryEntry
	}{
		{"VS Code の拡張", registryEntry{PID: otherPID, CWD: root, Kind: "interactive", Entrypoint: "claude-vscode"}},
		{"Claude Desktop", registryEntry{PID: otherPID, CWD: root, Kind: "interactive", Entrypoint: "claude-desktop"}},
		{"background session", registryEntry{PID: otherPID, CWD: root, Kind: "bg", Entrypoint: "sdk-cli"}},
		{"background worker", registryEntry{PID: otherPID, CWD: root, Kind: "daemon-worker", Entrypoint: "sdk-cli"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			snap := snapshot{entries: []registryEntry{selfEntry(root), tt.e}, procs: baseProcs()}
			fs := classify(snap, selfSession, root)
			if len(fs) != 1 || fs[0].class != classPersistent {
				t.Fatalf("findings = %+v, want one classPersistent", fs)
			}
		})
	}
}

func TestClassify_ForeignSDKProcessIsUnknown(t *testing.T) {
	root := newRoot(t)
	snap := snapshot{entries: []registryEntry{selfEntry(root), printEntry(root)}, procs: baseProcs()}
	fs := classify(snap, selfSession, root)
	if len(fs) != 1 || fs[0].class != classUnknown {
		t.Fatalf("findings = %+v, want one classUnknown", fs)
	}
}

func TestClassify_CwdScope(t *testing.T) {
	root := newRoot(t)
	sub := filepath.Join(root, "pkg")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	sibling := root + "-other"
	tests := []struct {
		name string
		cwd  string
		want int
	}{
		{"worktree の root", root, 1},
		{"worktree の下", sub, 1},
		{"名前の頭だけ同じ隣のディレクトリ", sibling, 0},
		{"無関係のディレクトリ", "/somewhere/else", 0},
		{"cwd が空", "", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			snap := snapshot{entries: []registryEntry{selfEntry(root), otherEntry(tt.cwd)}, procs: baseProcs()}
			if fs := classify(snap, selfSession, root); len(fs) != tt.want {
				t.Fatalf("findings = %v, want %d", pids(fs), tt.want)
			}
		})
	}
}

// worktree を symlink 越しに指す cwd も、ExitWorktree と同じく worktree の中として扱う。
func TestClassify_CwdThroughSymlink(t *testing.T) {
	root := newRoot(t)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(root, link); err != nil {
		t.Fatal(err)
	}
	snap := snapshot{entries: []registryEntry{selfEntry(root), otherEntry(link)}, procs: baseProcs()}
	if fs := classify(snap, selfSession, root); len(fs) != 1 {
		t.Fatalf("findings = %v, want [%d]", pids(fs), otherPID)
	}
}

// ExitWorktree が数えない登録は数えない。
func TestClassify_SkipsWhatExitWorktreeSkips(t *testing.T) {
	root := newRoot(t)
	tests := []struct {
		name  string
		e     registryEntry
		procs map[int]int
	}{
		{"kind が daemon", registryEntry{PID: otherPID, CWD: root, Kind: "daemon", Entrypoint: "cli"}, baseProcs()},
		{"spare", registryEntry{PID: otherPID, CWD: root, Kind: "interactive", Entrypoint: "cli", Spare: true}, baseProcs()},
		{"プロセスがもう居ない", registryEntry{PID: 777, CWD: root, Kind: "interactive", Entrypoint: "cli"}, baseProcs()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			snap := snapshot{entries: []registryEntry{selfEntry(root), tt.e}, procs: tt.procs}
			if fs := classify(snap, selfSession, root); len(fs) != 0 {
				t.Fatalf("findings = %v, want none", pids(fs))
			}
		})
	}
}

// 親子をたどれないときは、待てば居なくなるかを決められない。
func TestClassify_ProcessTableUnavailable(t *testing.T) {
	root := newRoot(t)
	snap := snapshot{
		entries:  []registryEntry{selfEntry(root), reviewEntry(root)},
		procsErr: errors.New("ps: operation not permitted"),
	}
	fs := classify(snap, selfSession, root)
	if len(fs) != 1 || fs[0].class != classUnknown {
		t.Fatalf("findings = %+v, want one classUnknown", fs)
	}
	if !strings.Contains(fs[0].evidence, "operation not permitted") {
		t.Errorf("evidence = %q, want the reason the process table was unavailable", fs[0].evidence)
	}
}

func TestClassify_CallerNotRegistered(t *testing.T) {
	root := newRoot(t)
	snap := snapshot{entries: []registryEntry{reviewEntry(root)}, procs: baseProcs()}
	fs := classify(snap, selfSession, root)
	if len(fs) != 1 || fs[0].class != classUnknown {
		t.Fatalf("findings = %+v, want one classUnknown", fs)
	}
}

// 親子の表が循環していても止まる。
func TestClassify_ParentCycle(t *testing.T) {
	root := newRoot(t)
	procs := baseProcs()
	procs[printPID] = 600
	procs[600] = printPID
	snap := snapshot{entries: []registryEntry{selfEntry(root), printEntry(root)}, procs: procs}
	fs := classify(snap, selfSession, root)
	if len(fs) != 1 || fs[0].class != classUnknown {
		t.Fatalf("findings = %+v, want one classUnknown", fs)
	}
}

// =============================================================================
// decide: 待つ・通す・止める
// =============================================================================

type fakeEnv struct {
	t       *testing.T
	root    string
	scans   []snapshot
	scanned int
	slept   int
	clock   time.Time
}

func (f *fakeEnv) deps() deps {
	return deps{
		toplevel: func(cwd string) (string, error) { return f.root, nil },
		scan: func() snapshot {
			i := f.scanned
			f.scanned++
			if i >= len(f.scans) {
				return f.scans[len(f.scans)-1]
			}
			return f.scans[i]
		},
		sleep:    func(d time.Duration) { f.slept++; f.clock = f.clock.Add(d) },
		now:      func() time.Time { return f.clock },
		limit:    90 * time.Second,
		interval: 500 * time.Millisecond,
	}
}

func removeInput(cwd string) hookInput {
	return hookInput{SessionID: selfSession, CWD: cwd, ToolName: "ExitWorktree", ToolInput: toolInput{Action: "remove"}}
}

func TestDecide_KeepIsNotChecked(t *testing.T) {
	root := newRoot(t)
	f := &fakeEnv{t: t, root: root, scans: []snapshot{{entries: []registryEntry{selfEntry(root), otherEntry(root)}, procs: baseProcs()}}}
	in := removeInput(root)
	in.ToolInput.Action = "keep"
	if got := decide(f.deps(), in); got.deny {
		t.Fatalf("decision = %+v, want pass", got)
	}
	if f.scanned != 0 {
		t.Errorf("scanned = %d, want 0", f.scanned)
	}
}

func TestDecide_OtherToolIsNotChecked(t *testing.T) {
	root := newRoot(t)
	f := &fakeEnv{t: t, root: root, scans: []snapshot{{entries: []registryEntry{selfEntry(root), otherEntry(root)}, procs: baseProcs()}}}
	in := removeInput(root)
	in.ToolName = "Bash"
	if got := decide(f.deps(), in); got.deny {
		t.Fatalf("decision = %+v, want pass", got)
	}
	if f.scanned != 0 {
		t.Errorf("scanned = %d, want 0", f.scanned)
	}
}

func TestDecide_NobodyPassesWithoutWaiting(t *testing.T) {
	root := newRoot(t)
	f := &fakeEnv{t: t, root: root, scans: []snapshot{{entries: []registryEntry{selfEntry(root)}, procs: baseProcs()}}}
	if got := decide(f.deps(), removeInput(root)); got.deny {
		t.Fatalf("decision = %+v, want pass", got)
	}
	if f.slept != 0 {
		t.Errorf("slept = %d, want 0", f.slept)
	}
}

// security-guidance の commit review は、1 回の commit で裏のレビューを 3 本順に起こし、
// あいだに 1 秒ほど誰も居ない時間がある。hook のスクリプトはその間ずっと居るので、それも待つ。
func TestDecide_WaitsThroughSequentialSpawnsUntilHookExits(t *testing.T) {
	root := newRoot(t)
	withReview := baseProcs()
	gap := baseProcs()
	delete(gap, reviewPID)
	hookGone := baseProcs()
	delete(hookGone, reviewPID)
	delete(hookGone, hookPID)

	f := &fakeEnv{t: t, root: root, scans: []snapshot{
		{entries: []registryEntry{selfEntry(root), reviewEntry(root)}, procs: withReview},
		{entries: []registryEntry{selfEntry(root)}, procs: gap},
		{entries: []registryEntry{selfEntry(root), reviewEntry(root)}, procs: withReview},
		{entries: []registryEntry{selfEntry(root)}, procs: hookGone},
	}}
	if got := decide(f.deps(), removeInput(root)); got.deny {
		t.Fatalf("decision = %+v, want pass", got)
	}
	if f.scanned != 4 {
		t.Errorf("scanned = %d, want 4 (pass only after the hook script exits)", f.scanned)
	}
}

func TestDecide_PersistentDeniesWithoutWaiting(t *testing.T) {
	root := newRoot(t)
	f := &fakeEnv{t: t, root: root, scans: []snapshot{{entries: []registryEntry{selfEntry(root), otherEntry(root)}, procs: baseProcs()}}}
	got := decide(f.deps(), removeInput(root))
	if !got.deny {
		t.Fatalf("decision = %+v, want deny", got)
	}
	if f.slept != 0 {
		t.Errorf("slept = %d, want 0", f.slept)
	}
	for _, want := range []string{"400", "cli", "other", root, "keep"} {
		if !strings.Contains(got.reason, want) {
			t.Errorf("reason = %q, want it to contain %q", got.reason, want)
		}
	}
}

func TestDecide_UnknownDeniesWithoutWaiting(t *testing.T) {
	root := newRoot(t)
	f := &fakeEnv{t: t, root: root, scans: []snapshot{{entries: []registryEntry{selfEntry(root), printEntry(root)}, procs: baseProcs()}}}
	got := decide(f.deps(), removeInput(root))
	if !got.deny {
		t.Fatalf("decision = %+v, want deny", got)
	}
	if !strings.Contains(got.reason, "500") || !strings.Contains(got.reason, "sdk-cli") {
		t.Errorf("reason = %q, want the pid and entrypoint", got.reason)
	}
	if f.slept != 0 {
		t.Errorf("slept = %d, want 0", f.slept)
	}
}

// 待つ間に、待っても居なくならないプロセスが現れたら、そこで止める。
func TestDecide_PersistentAppearsWhileWaiting(t *testing.T) {
	root := newRoot(t)
	f := &fakeEnv{t: t, root: root, scans: []snapshot{
		{entries: []registryEntry{selfEntry(root), reviewEntry(root)}, procs: baseProcs()},
		{entries: []registryEntry{selfEntry(root), reviewEntry(root), otherEntry(root)}, procs: baseProcs()},
	}}
	got := decide(f.deps(), removeInput(root))
	if !got.deny {
		t.Fatalf("decision = %+v, want deny", got)
	}
	if f.scanned != 2 {
		t.Errorf("scanned = %d, want 2", f.scanned)
	}
}

// 上限を超えたら通して、ExitWorktree に判断させる。
func TestDecide_PassesAfterLimit(t *testing.T) {
	root := newRoot(t)
	f := &fakeEnv{t: t, root: root, scans: []snapshot{{entries: []registryEntry{selfEntry(root), reviewEntry(root)}, procs: baseProcs()}}}
	d := f.deps()
	got := decide(d, removeInput(root))
	if got.deny {
		t.Fatalf("decision = %+v, want pass", got)
	}
	wantMax := int(d.limit/d.interval) + 1
	if f.slept == 0 || f.slept > wantMax {
		t.Errorf("slept = %d, want between 1 and %d", f.slept, wantMax)
	}
}

func TestDecide_ToplevelErrorPasses(t *testing.T) {
	root := newRoot(t)
	f := &fakeEnv{t: t, root: root, scans: []snapshot{{entries: []registryEntry{selfEntry(root), otherEntry(root)}, procs: baseProcs()}}}
	d := f.deps()
	d.toplevel = func(string) (string, error) { return "", errors.New("not a git repository") }
	if got := decide(d, removeInput(root)); got.deny {
		t.Fatalf("decision = %+v, want pass", got)
	}
	if f.scanned != 0 {
		t.Errorf("scanned = %d, want 0", f.scanned)
	}
}

// =============================================================================
// 入出力
// =============================================================================

func TestRun_DenyJSON(t *testing.T) {
	root := newRoot(t)
	f := &fakeEnv{t: t, root: root, scans: []snapshot{{entries: []registryEntry{selfEntry(root), otherEntry(root)}, procs: baseProcs()}}}
	in, err := json.Marshal(map[string]any{
		"session_id": selfSession, "cwd": root, "hook_event_name": "PreToolUse",
		"tool_name": "ExitWorktree", "tool_input": map[string]any{"action": "remove"},
	})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if code := run(bytes.NewReader(in), &out, f.deps()); code != 0 {
		t.Fatalf("exit = %d, want 0", code)
	}
	var got struct {
		HookSpecificOutput struct {
			HookEventName            string `json:"hookEventName"`
			PermissionDecision       string `json:"permissionDecision"`
			PermissionDecisionReason string `json:"permissionDecisionReason"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("output %q is not JSON: %v", out.String(), err)
	}
	h := got.HookSpecificOutput
	if h.HookEventName != "PreToolUse" || h.PermissionDecision != "deny" || h.PermissionDecisionReason == "" {
		t.Errorf("hookSpecificOutput = %+v", h)
	}
}

func TestRun_PassPrintsNothing(t *testing.T) {
	root := newRoot(t)
	f := &fakeEnv{t: t, root: root, scans: []snapshot{{entries: []registryEntry{selfEntry(root)}, procs: baseProcs()}}}
	in := `{"session_id":"self-session","cwd":"` + root + `","tool_name":"ExitWorktree","tool_input":{"action":"remove"}}`
	var out bytes.Buffer
	if code := run(strings.NewReader(in), &out, f.deps()); code != 0 {
		t.Fatalf("exit = %d, want 0", code)
	}
	if out.Len() != 0 {
		t.Errorf("output = %q, want empty", out.String())
	}
}

// 入力が読めないときは止めずに通し、ExitWorktree に判断させる。
func TestRun_BrokenInputPasses(t *testing.T) {
	f := &fakeEnv{t: t, root: "/", scans: []snapshot{{}}}
	var out bytes.Buffer
	if code := run(strings.NewReader("{"), &out, f.deps()); code != 0 {
		t.Fatalf("exit = %d, want 0", code)
	}
	if out.Len() != 0 {
		t.Errorf("output = %q, want empty", out.String())
	}
}

// =============================================================================
// 登録と ps の読み取り
// =============================================================================

func TestReadRegistry(t *testing.T) {
	entries := readRegistry("testdata/sessions")
	byPID := map[int]registryEntry{}
	for _, e := range entries {
		byPID[e.PID] = e
	}
	if len(byPID) != 2 {
		t.Fatalf("entries = %+v, want 5543 and 3507 (broken and non-json files are skipped)", entries)
	}
	review := byPID[5543]
	if review.Kind != "interactive" || review.Entrypoint != "sdk-py" || review.CWD != "/home/tester/repo/.claude/worktrees/feature" {
		t.Errorf("5543 = %+v", review)
	}
	if byPID[3507].Entrypoint != "cli" {
		t.Errorf("3507 = %+v", byPID[3507])
	}
}

func TestReadRegistry_MissingDir(t *testing.T) {
	if entries := readRegistry(filepath.Join(t.TempDir(), "none")); len(entries) != 0 {
		t.Fatalf("entries = %+v, want none", entries)
	}
}

func TestParseProcs(t *testing.T) {
	got := parseProcs("    1     0\n  100     1\n  200   100\nbroken line\n\n")
	want := map[int]int{1: 0, 100: 1, 200: 100}
	if len(got) != len(want) {
		t.Fatalf("procs = %v, want %v", got, want)
	}
	for pid, ppid := range want {
		if got[pid] != ppid {
			t.Errorf("procs[%d] = %d, want %d", pid, got[pid], ppid)
		}
	}
}

func TestRegistryDir(t *testing.T) {
	if got := registryDir("/home/tester", func(string) string { return "" }); got != "/home/tester/.claude/sessions" {
		t.Errorf("registryDir = %q", got)
	}
	env := func(k string) string {
		if k == "CLAUDE_CONFIG_DIR" {
			return "/cfg"
		}
		return ""
	}
	if got := registryDir("/home/tester", env); got != "/cfg/sessions" {
		t.Errorf("registryDir with CLAUDE_CONFIG_DIR = %q", got)
	}
}
