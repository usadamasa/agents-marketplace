package rules

import (
	"slices"

	"github.com/usadamasa/agents-marketplace/plugins/harness/cmd/guard-bash/internal/argrule"
	"github.com/usadamasa/agents-marketplace/plugins/harness/cmd/guard-bash/internal/bashguard"
)

// Decision は簡単コマンド 1 つに対する判定結果。
type Decision int

const (
	Pass Decision = iota
	Ask
	Deny
)

// Verdict は簡単コマンド 1 つの判定と、その根拠。
type Verdict struct {
	Decision Decision
	// Reason は deny/ask 時にユーザーへ返す説明。どのコマンドが止まったかを名指しする。
	Reason string
	// Pattern は一致したルールの説明 (ログ用)。Pass でも allow に当たった場合は入る。
	Pattern string
}

// specs は tool ごとの FlagSpec。group の宣言から init で組み立てる。
// ルールの関数が解析を呼ぶので、all を直接参照すると初期化が循環する。
var specs = map[string]argrule.FlagSpec{}

func init() {
	for _, g := range all {
		if g.Flags != nil {
			specs[g.Tool] = g.Flags
		}
	}
}

// specFor は tool の FlagSpec を返す。宣言が無い tool は nil。
func specFor(tool string) argrule.FlagSpec { return specs[tool] }

// isHelp は help フラグを持つか。--help は位置を問わないが、-h は gh auth の
// --hostname 短縮形でもあるため、末尾のトークンのときだけ help とみなす。
// ps は help とみなさない。-h はヘッダーを繰り返すだけのフラグで、--help は値の位置にも置ける。
// docker run のイメージより後ろの -h と --help はコンテナの引数で、docker はコンテナを起動する。
// gsutil の -h は値を取る header で、help になるのは --help だけ。
func isHelp(args []string) bool {
	if slices.Contains(psNames, args[0]) {
		return false
	}
	cl := argrule.NewCmdline(args, specFor)
	if !slices.Contains(args, "--help") && (args[len(args)-1] != "-h" || gsutilDeletes(cl) || gsutilRsyncDeletes(cl)) {
		return false
	}
	return !dockerMountsHostRoot(cl)
}

// skipExpansions は、サブコマンドの手前に並ぶ展開だけの引数 (空文字) を飛ばす。
// 展開は `--context="$CTX"` のようなフラグかもしれないので、サブコマンドと決めずに後ろを読み直す。
func skipExpansions(pos []string, spec argrule.FlagSpec) []string {
	for len(pos) > 0 && pos[0] == "" {
		pos = argrule.Parse(pos[1:], spec).Pos
	}
	return pos
}

// Evaluate は簡単コマンド 1 つの argv を判定する。
//
// argv は mvdan.cc/sh が切り出した簡単コマンドの引数で、args[0] はコマンド名。
// コマンドライン全体の文字列は見ない。PR 本文やコミットメッセージは 1 トークンに
// 収まるので、そこに危険なコマンドを書いても照合されない。
func Evaluate(args []string) Verdict {
	if len(args) == 0 || isHelp(args) {
		return Verdict{Decision: Pass}
	}

	wrapped := bashguard.IsExecWrapper(args[0])
	if wrapped {
		if envSplitUnreadable(args) {
			return Verdict{
				Decision: Ask,
				Reason:   "env -S の文字列に、bash と違う規則で語に分けうる文字 (\\、${、#) があり、実行する操作を判定できませんでした。実行してよいか確認してください",
				Pattern:  "(env -S の文字列を判定できない)",
			}
		}
		args = wrappedCommand(args)
	}
	groups := selectGroups(args)
	if len(groups) == 0 {
		return Verdict{Decision: Pass}
	}

	cl := argrule.NewCmdline(args, specFor)
	// 引数を解釈できないと、どのルールにも当たらずに素通りしてしまう。
	// ラッパーのフラグは宣言していないので、ラッパーなら内側の CLI の解析を見る。
	if failed := parseFailedTool(cl, groups, wrapped); failed != "" {
		return Verdict{
			Decision: Ask,
			Reason:   failed + " の引数を解釈できませんでした。実行してよいか確認してください",
			Pattern:  "(引数の解析に失敗)",
		}
	}
	// `echo 'repo delete x' | xargs gh` は操作が全部 stdin から来るので、どのルールにも当たらない。
	if tool, ok := stdinOnlyTool(args); ok {
		return Verdict{
			Decision: Ask,
			Reason:   tool + " の後ろに引数が無く、実行する操作を判定できませんでした。実行してよいか確認してください",
			Pattern:  "(ラッパーの後ろの CLI に引数が無い)",
		}
	}

	// allow → deny → ask の順に group 横断で評価する。
	for _, g := range groups {
		if p, ok := argrule.FirstMatch(g.Allow, cl); ok {
			return Verdict{Decision: Pass, Pattern: p}
		}
	}
	for _, g := range groups {
		if r, ok := argrule.FirstMatchRule(g.Deny, cl); ok {
			return Verdict{Decision: Deny, Reason: withHint(g.DenyReason, r), Pattern: r.Describe()}
		}
	}
	for _, g := range groups {
		if r, ok := argrule.FirstMatchRule(g.Ask, cl); ok {
			return Verdict{Decision: Ask, Reason: withHint(g.AskReason, r), Pattern: r.Describe()}
		}
	}
	// どのルールにも当たらなくても、xargs が stdin から操作を足しうる。
	if tool, ok := xargsTool(args); ok {
		return Verdict{
			Decision: Ask,
			Reason:   "xargs で実行する " + tool + " は、stdin から足される引数で操作が変わりうるため判定できませんでした。実行してよいか確認してください",
			Pattern:  "(xargs で包んだ CLI)",
		}
	}
	return Verdict{Decision: Pass}
}

// parseFailedTool は解析に失敗した tool の名前を返す。失敗が無ければ空文字。
// 先頭が CLI ならその CLI を、ラッパーなら argv に現れた group の tool を見る。
func parseFailedTool(cl *argrule.Cmdline, groups []*argrule.Group, wrapped bool) string {
	if !wrapped {
		if cl.HeadView() == nil {
			return cl.Args[0]
		}
		return ""
	}
	for _, g := range groups {
		if cl.ParseFailed(g.Tool) {
			return g.Tool
		}
	}
	return ""
}

// withHint は group の理由文の後ろに、一致したルールの案内 (argrule.Hinted) を付ける。
func withHint(reason string, r argrule.Rule) string {
	if h := argrule.HintOf(r); h != "" {
		return reason + "。" + h
	}
	return reason
}

// ownArgsOnly は、引数に別の CLI の名前が現れても、その CLI を手元で実行しない CLI。
// 引数の中の CLI 名から後ろを、その CLI の引数として読まない。
//
//   - docker: 引数に現れる CLI はコンテナの中で動く。
//   - pup: `pup integrations databricks accounts create` の databricks は pup の noun で、databricks の
//     引数と読むと pup の ask より先に databricks の deny が当たる。引数を別のプログラムへ渡す形
//     (`pup setup`、extension) は read の形に当たらないので、pup の ask が拾う。
//
// ここに足すのは、引数のコマンドを実行する形 (`op run -- <cmd>`、`git bisect run <cmd>`) を持たないと
// 確かめた CLI だけにする。足すと、その CLI を先頭にした argv では他の CLI のルールが効かなくなる。
var ownArgsOnly = []string{"docker", "pup"}

// selectGroups は評価対象の group を宣言順で返す。
//
// ゲートは「コマンド名がガード対象の CLI か、引数のコマンドを実行するラッパー
// (bashguard.IsExecWrapper) か」だけを見る。引数のどこかに CLI 名が現れたら対象にする
// 方式だと、`echo gcloud auth login` のような言及で止まる。
//
// ゲートを通れば、argv に tool 名がトークンとして現れた group を全て評価する。
// `op run -- gcloud auth login` や `xargs curl -d ...` のようにラップされた形でも内側の CLI を拾うため。
//
// 先頭が引数のコマンドを手元で実行しない CLI (ownArgsOnly) なら、その CLI の group だけを評価する。
func selectGroups(args []string) []*argrule.Group {
	head := args[0]
	if !bashguard.IsExecWrapper(head) && !slices.ContainsFunc(all, func(g *argrule.Group) bool { return g.Tool == head }) {
		return nil
	}
	var out []*argrule.Group
	for _, g := range all {
		if slices.Contains(ownArgsOnly, head) && g.Tool != head {
			continue
		}
		if slices.Contains(args, g.Tool) {
			out = append(out, g)
		}
	}
	return out
}
