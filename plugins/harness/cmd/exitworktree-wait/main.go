// exitworktree-wait は ExitWorktree の remove の前に、その worktree を使っている別の Claude Code のプロセスを調べる
// PreToolUse hook。
//
// ExitWorktree は `~/.claude/sessions/<pid>.json` の登録のうち、生きていて cwd が worktree の中にあるものを
// 「別のセッション」と見て remove を断る。commit の後に hook が Agent SDK で起こす裏のレビューもここに載るので、
// それが終わるまで待ってから通す。呼び出し元の子孫かどうかは ps の親子で見分ける (登録の kind は対話のセッションと
// 同じ interactive になるため使えない)。hook は Bash の sandbox の外で動くので、ほかのプロセスの親子が見える。
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// registryEntry は `~/.claude/sessions/<pid>.json` のうち、見分けに使う項目。
type registryEntry struct {
	PID        int    `json:"pid"`
	SessionID  string `json:"sessionId"`
	CWD        string `json:"cwd"`
	Kind       string `json:"kind"`
	Entrypoint string `json:"entrypoint"`
	Name       string `json:"name"`
	Spare      bool   `json:"spare"`
}

// snapshot はある時点の登録とプロセスの親子 (pid → ppid)。procs が nil なら procsErr に理由がある。
type snapshot struct {
	entries  []registryEntry
	procs    map[int]int
	procsErr error
}

type class int

const (
	classWaitable   class = iota // 待てば居なくなる
	classPersistent              // 待っても居なくならない
	classUnknown                 // 分からない
)

func (c class) String() string {
	switch c {
	case classWaitable:
		return "待てば居なくなる"
	case classPersistent:
		return "待っても居なくならない"
	default:
		return "分からない"
	}
}

// finding は worktree を使っているプロセス 1 つと、その分類。
// hookPID は classWaitable のとき、呼び出し元の直接の子のうちそのプロセスの祖先にあたるもの (hook のスクリプト)。
type finding struct {
	entry    registryEntry
	class    class
	evidence string
	hookPID  int
}

type toolInput struct {
	Action string `json:"action"`
}

type hookInput struct {
	SessionID string    `json:"session_id"`
	CWD       string    `json:"cwd"`
	ToolName  string    `json:"tool_name"`
	ToolInput toolInput `json:"tool_input"`
}

type deps struct {
	toplevel func(cwd string) (string, error)
	scan     func() snapshot
	sleep    func(time.Duration)
	now      func() time.Time
	limit    time.Duration
	interval time.Duration
}

type decision struct {
	deny   bool
	reason string
}

// persistentEntrypoints は、利用者が開いたセッションを表す entrypoint。
// cli は対話の CLI (2.1.332 で実測)。ほかは ExitWorktree が「started from VS Code / Claude Desktop」と表示する値。
var persistentEntrypoints = map[string]string{
	"cli":               "対話の CLI",
	"claude-vscode":     "VS Code",
	"claude-desktop":    "Claude Desktop",
	"claude-desktop-3p": "Claude Desktop",
}

// persistentKinds は、利用者が止めるまで動き続けるセッションの kind。
var persistentKinds = map[string]string{
	"bg":            "background session",
	"daemon-worker": "background worker",
}

// maxDepth は親をたどる段数の上限。親子の表が循環していても止まるようにする。
const maxDepth = 64

// classify は snap のうち root (worktree) を使っている別のプロセスを分ける。
// 対象の絞り方は ExitWorktree に合わせる: 呼び出し元以外、kind が daemon でない、spare でない、生きている、
// cwd が root かその下。
func classify(snap snapshot, selfSession, root string) []finding {
	root = resolve(root)
	self := 0
	for _, e := range snap.entries {
		if e.SessionID == selfSession && alive(snap, e.PID) {
			self = e.PID
			break
		}
	}

	var out []finding
	for _, e := range snap.entries {
		if e.PID <= 0 || e.PID == self || e.SessionID == selfSession || e.Kind == "daemon" || e.Spare {
			continue
		}
		if !alive(snap, e.PID) || !within(root, e.CWD) {
			continue
		}
		out = append(out, classifyOne(snap, self, e))
	}
	return out
}

func classifyOne(snap snapshot, self int, e registryEntry) finding {
	f := finding{entry: e, class: classUnknown}
	switch {
	case snap.procs == nil:
		f.evidence = fmt.Sprintf("プロセスの親子をたどれない (%v)", snap.procsErr)
	case self == 0:
		f.evidence = "呼び出し元のセッションが登録に見つからず、子孫かどうかを決められない"
	default:
		if hook, ok := descendantVia(snap.procs, e.PID, self); ok {
			f.class = classWaitable
			f.hookPID = hook
			f.evidence = fmt.Sprintf("呼び出し元のセッション (pid %d) の子孫。呼び出し元が起こした pid %d の下で動いている", self, hook)
			return f
		}
	}
	if label, ok := persistentKinds[e.Kind]; ok {
		f.class = classPersistent
		f.evidence = joinEvidence(f.evidence, fmt.Sprintf("kind=%s (%s)", e.Kind, label))
		return f
	}
	if label, ok := persistentEntrypoints[e.Entrypoint]; ok {
		f.class = classPersistent
		f.evidence = joinEvidence(f.evidence, fmt.Sprintf("呼び出し元の子孫ではなく、entrypoint=%s (%s)", e.Entrypoint, label))
		return f
	}
	if f.evidence == "" {
		f.evidence = fmt.Sprintf("呼び出し元の子孫ではなく、entrypoint=%s からは利用者のセッションかどうかを決められない", e.Entrypoint)
	}
	return f
}

func joinEvidence(a, b string) string {
	if a == "" {
		return b
	}
	return a + "。" + b
}

// descendantVia は pid の祖先に self があれば、self の直接の子にあたる祖先 (pid 自身を含む) を返す。
func descendantVia(procs map[int]int, pid, self int) (int, bool) {
	cur := pid
	for range maxDepth {
		ppid, ok := procs[cur]
		if !ok {
			return 0, false
		}
		if ppid == self {
			return cur, true
		}
		if ppid <= 1 {
			return 0, false
		}
		cur = ppid
	}
	return 0, false
}

// alive は pid が生きているかを返す。procs が無いときは scan が死んだ登録を除いてあるので、生きているとみなす。
func alive(snap snapshot, pid int) bool {
	if snap.procs == nil {
		return true
	}
	_, ok := snap.procs[pid]
	return ok
}

func resolve(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}

func within(root, cwd string) bool {
	if cwd == "" || !filepath.IsAbs(cwd) {
		return false
	}
	rel, err := filepath.Rel(root, resolve(cwd))
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// decide は remove を通すか止めるかを決める。
// 待っても居なくならないものか分からないものが居れば、待たずに止める。待てば居なくなるものだけなら、
// それと、その祖先の hook のプロセスが居なくなるまで待つ。hook は 1 回の commit で裏のプロセスを順に
// 起こすことがあり、あいだに誰も居ない時間があるため、hook のプロセスの終わりまで待つ。
// 上限を超えたら通し、ExitWorktree の判定に任せる。
func decide(d deps, in hookInput) decision {
	if in.ToolName != "ExitWorktree" || in.ToolInput.Action != "remove" || in.CWD == "" {
		return decision{}
	}
	root, err := d.toplevel(in.CWD)
	if err != nil || root == "" {
		return decision{}
	}

	deadline := d.now().Add(d.limit)
	hooks := map[int]bool{}
	for {
		snap := d.scan()
		fs := classify(snap, in.SessionID, root)
		waiting := 0
		for _, f := range fs {
			if f.class != classWaitable {
				return decision{deny: true, reason: report(root, fs)}
			}
			waiting++
			hooks[f.hookPID] = true
		}
		for pid := range hooks {
			if _, ok := snap.procs[pid]; !ok {
				delete(hooks, pid)
			}
		}
		if waiting == 0 && len(hooks) == 0 {
			return decision{}
		}
		if !d.now().Before(deadline) {
			return decision{}
		}
		d.sleep(d.interval)
	}
}

func report(root string, fs []finding) string {
	var b strings.Builder
	fmt.Fprintf(&b, "harness (exitworktree-wait): worktree %s を使っている別の Claude Code のプロセスが居るため、ExitWorktree の remove を止めた。\n", root)
	for _, f := range fs {
		e := f.entry
		fmt.Fprintf(&b, "- pid %d [%s] kind=%s entrypoint=%s name=%s cwd=%s\n  根拠: %s\n",
			e.PID, f.class, e.Kind, e.Entrypoint, e.Name, e.CWD, f.evidence)
	}
	b.WriteString("待っても居なくならないものは、利用者か別の作業が使っている。利用者にそのセッションを終えてもらってから呼び直すか、" +
		"action: \"keep\" で元のディレクトリへ戻る。分からないものは、上の pid が何かを利用者へ伝えて判断を仰ぐ。")
	return b.String()
}

// run は hook の入力を読み、止めるときだけ PreToolUse の deny を出す。入力が読めないときは通す。
func run(stdin io.Reader, stdout io.Writer, d deps) int {
	var in hookInput
	if err := json.NewDecoder(stdin).Decode(&in); err != nil {
		fmt.Fprintf(os.Stderr, "exitworktree-wait: cannot read the hook input: %v\n", err)
		return 0
	}
	dec := decide(d, in)
	if !dec.deny {
		return 0
	}
	out := map[string]any{
		"hookSpecificOutput": map[string]any{
			"hookEventName":            "PreToolUse",
			"permissionDecision":       "deny",
			"permissionDecisionReason": dec.reason,
		},
	}
	if err := json.NewEncoder(stdout).Encode(out); err != nil {
		fmt.Fprintf(os.Stderr, "exitworktree-wait: cannot write the decision: %v\n", err)
	}
	return 0
}

// readRegistry は dir の <pid>.json を読む。読めないファイルは飛ばす (書きかけや壊れたファイルがありうる)。
func readRegistry(dir string) []registryEntry {
	paths, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return nil
	}
	var out []registryEntry
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var e registryEntry
		if json.Unmarshal(data, &e) != nil || e.PID <= 0 {
			continue
		}
		out = append(out, e)
	}
	return out
}

// parseProcs は `ps -axo pid=,ppid=` の出力を pid → ppid にする。
func parseProcs(out string) map[int]int {
	procs := map[int]int{}
	for line := range strings.SplitSeq(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		pid, err1 := strconv.Atoi(fields[0])
		ppid, err2 := strconv.Atoi(fields[1])
		if err1 != nil || err2 != nil {
			continue
		}
		procs[pid] = ppid
	}
	return procs
}

// registryDir は登録の置き場を返す。Claude Code の設定の置き場 (CLAUDE_CONFIG_DIR、既定は ~/.claude) の sessions。
func registryDir(home string, getenv func(string) string) string {
	if dir := getenv("CLAUDE_CONFIG_DIR"); filepath.IsAbs(dir) {
		return filepath.Join(dir, "sessions")
	}
	return filepath.Join(home, ".claude", "sessions")
}

func gitToplevel(cwd string) (string, error) {
	out, err := exec.Command("git", "-C", cwd, "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

func scanSystem(dir string) snapshot {
	entries := readRegistry(dir)
	out, err := exec.Command("ps", "-axo", "pid=,ppid=").Output()
	if err == nil {
		if procs := parseProcs(string(out)); len(procs) > 0 {
			return snapshot{entries: entries, procs: procs}
		}
		err = errors.New("ps printed no processes")
	}
	// 親子が見えないときも、死んだ登録は kill(pid, 0) の ESRCH で除く。
	var live []registryEntry
	for _, e := range entries {
		if !errors.Is(syscall.Kill(e.PID, 0), syscall.ESRCH) {
			live = append(live, e)
		}
	}
	return snapshot{entries: live, procsErr: err}
}

func main() {
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "exitworktree-wait: cannot find the home directory: %v\n", err)
		os.Exit(0)
	}
	dir := registryDir(home, os.Getenv)
	os.Exit(run(os.Stdin, os.Stdout, deps{
		toplevel: gitToplevel,
		scan:     func() snapshot { return scanSystem(dir) },
		sleep:    time.Sleep,
		now:      time.Now,
		limit:    90 * time.Second,
		interval: 500 * time.Millisecond,
	}))
}
