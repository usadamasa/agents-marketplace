package rules

import (
	"slices"
	"strings"

	"github.com/spf13/pflag"

	"github.com/usadamasa/agents-marketplace/plugins/harness/cmd/guard-bash/internal/argrule"
)

// psNames は ps として判定するコマンド名。selectGroups は先頭のトークンで group を選ぶので、
// 絶対パスで呼ぶ形にも group を宣言する。
var psNames = []string{"ps", "/bin/ps"}

// psDashValueFlags は、`-` 付きの形で受け付ける ps のどれでも値を取るフラグ
// (-D・-J・-k・-q は受け付けない ps ではエラーになる)。束ねた残りか次のトークンを値として読み飛ばす。
const psDashValueFlags = "DGJkOopqtU"

// psBSDValueFlags は、BSD 形式 (`-` の無い引数) で値を取るフラグ。psDashValueFlags より狭い。
const psBSDValueFlags = "kOopqtU"

// psFormatFlags は値に出す列 (format) を取るフラグ。procps は keyword environ で環境変数を列に出す。
const psFormatFlags = "Oo"

// psMaybeValueFlags は値を取るかが実装で割れるフラグ (例: macOS の -u は値を取り、FreeBSD の -u と
// BSD 形式の u は取らない)。束ねた残りはフラグとして読み続け、束の末尾にあるときは値を取る読み方と
// 取らない読み方の両方を試す。
const psMaybeValueFlags = "CgMNnsTu"

// psGNUDashBoolFlags は psMaybeValueFlags のうち、procps の `-` 付きの形で値を取らないもの。
// 残りの `-` 付きの形が値を取らない読み方は macOS・FreeBSD と、procps がエラーで全体を BSD 形式として
// 読み直すとき (-n・-g・-s・-u。-n はどの ps にも値を取る形が無いが、両方の読み方を試す) で、どちらも `-` の無い次の引数をフラグとして読まない。
const psGNUDashBoolFlags = "MNT"

// psMacOSDashBoolFlags は psMaybeValueFlags のうち、macOS の `-` 付きの形で値を取らないもの。
// 次のトークンが展開ならフラグの位置になるので止める。
const psMacOSDashBoolFlags = "CMT"

// psLongValueOptions は procps の long option のうち値を取るもの。値は `=` か `:` でつなぐか、次のトークンに置く。
var psLongValueOptions = []string{
	"--cols", "--columns", "--date-format", "--delimiter", "--format", "--group", "--Group", "--lines",
	"--pid", "--ppid", "--quick-pid", "--rows", "--sid", "--sort", "--tty", "--user", "--User", "--width",
}

// psFormatShowsEnv は format の値が環境変数の列 (procps の keyword environ) を含みうるか。
// 展開 (空文字) は中身が決まらないので含みうるとみなす。
func psFormatShowsEnv(v string) bool {
	return v == "" || strings.Contains(v, "environ")
}

// psShowsEnv は ps の引数が、macOS・FreeBSD・GNU のどれかの ps の読み方で環境変数を出す形か。
func psShowsEnv(cl *argrule.Cmdline) bool {
	if !slices.Contains(psNames, cl.Args[0]) {
		return false
	}
	s := &psScanner{args: cl.Args[1:], memo: map[int]bool{}}
	return s.from(0)
}

// psScanner は ps の引数を読む。値を取るかが実装で割れるフラグでは読み方が分かれるので、
// 位置ごとの結果を memo に持って両方の読み方を試す。
type psScanner struct {
	args []string
	memo map[int]bool
}

// from は args[i] から先を引数として読んだとき、どれかの読み方で環境変数を出すか。
func (s *psScanner) from(i int) bool {
	if i >= len(s.args) {
		return false
	}
	if v, ok := s.memo[i]; ok {
		return v
	}
	v := s.read(i)
	s.memo[i] = v
	return v
}

// read は args[i] を引数として読む。
//
// `-` の無い引数は BSD 形式のフラグの束として読む (macOS と FreeBSD は第 1 引数だけ、GNU は全部をそう読む)。
// 値を取るフラグの値を除いた残りに e / E があれば、環境変数を出す形とみなす。
func (s *psScanner) read(i int) bool {
	a := s.args[i]
	switch {
	case a == "":
		// 展開を含む引数は空文字で届く。フラグの位置では中身が決まらないので止める側に倒す
		return true
	case a == "--":
		return slices.ContainsFunc(s.args[i+1:], func(t string) bool { return strings.ContainsAny(t, "eE") })
	case strings.HasPrefix(a, "--"):
		name, value, joined := strings.Cut(a, "=")
		if n, v, ok := strings.Cut(a, ":"); ok && len(n) < len(name) {
			name, value, joined = n, v, true
		}
		if !slices.Contains(psLongValueOptions, name) {
			return s.from(i + 1)
		}
		if !joined {
			if i+1 >= len(s.args) {
				return false
			}
			value = s.args[i+1]
		}
		if name == "--format" && psFormatShowsEnv(value) {
			return true
		}
		if joined {
			return s.from(i + 1)
		}
		return s.from(i + 2)
	}
	dash := strings.HasPrefix(a, "-")
	cluster := strings.TrimPrefix(a, "-")
	valueFlags := psBSDValueFlags
	if dash {
		valueFlags = psDashValueFlags
	}
	for j, c := range cluster {
		last := j == len(cluster)-1
		switch {
		case c == 'e' || c == 'E':
			return true
		case !dash && c == 't' && last:
			// macOS と FreeBSD は BSD 形式の末尾の t を、次の引数が - か数字で始まると値を取らない -T に読み替える
			return s.from(i+2) || s.from(i+1)
		case !dash && i == 0 && strings.ContainsRune(psDashValueFlags, c) && !strings.ContainsRune(psBSDValueFlags, c):
			// macOS と FreeBSD は - の無い第 1 引数を - 付きと同じに読むので値を取り、GNU は値を取らない。
			// 値を取る読み方を先に試し、取らない読み方は束の続きを読む
			valueAt := i + 1
			if last {
				valueAt = i + 2
			}
			if s.from(valueAt) {
				return true
			}
		case strings.ContainsRune(valueFlags, c):
			if !last {
				if strings.ContainsRune(psFormatFlags, c) && psFormatShowsEnv(cluster[j+1:]) {
					return true
				}
				return s.from(i + 1)
			}
			if i+1 < len(s.args) && strings.ContainsRune(psFormatFlags, c) && psFormatShowsEnv(s.args[i+1]) {
				return true
			}
			return s.from(i + 2)
		case strings.ContainsRune(psMaybeValueFlags, c) && last:
			if dash && i+1 < len(s.args) && s.args[i+1] == "" && strings.ContainsRune(psMacOSDashBoolFlags, c) {
				return true
			}
			return s.from(i+2) || s.afterBoolFlag(i, dash && !strings.ContainsRune(psGNUDashBoolFlags, c))
		}
	}
	return s.from(i + 1)
}

// afterBoolFlag は args[i] の末尾のフラグが値を取らない読み方で、args[i+1] から先を読む。
// onlyBSDFamily は、その読み方をするのが macOS か FreeBSD だけかを表す。そこでは `-` の無い引数は
// フラグにならないので、値を取る読み方 (from(i+2)) と同じ結果になる。展開 (空文字) もここでは値として扱う。
// 値を取らないのが FreeBSD だけのフラグ (-u) の次の展開まで止めると、`ps -u "$USER"` が通らなくなる。
func (s *psScanner) afterBoolFlag(i int, onlyBSDFamily bool) bool {
	if onlyBSDFamily && (i+1 >= len(s.args) || !strings.HasPrefix(s.args[i+1], "-")) {
		return false
	}
	return s.from(i + 1)
}

// psEnvRules は ps が環境変数を出す形を止める。
//
// sandbox の外で動く ps は、ほかのプロセスの環境変数 (トークンや API キー) まで出せる。
// 環境変数を出すのは -E、BSD 形式の e、FreeBSD と macOS の legacy mode (COMMAND_MODE=legacy) の -e、
// procps の format の keyword environ。macOS の既定の mode と procps の -e は -A と同じだが、procps は
// ほかの引数がエラーになると -e を BSD 形式の e として読み直す。どの意味になるかは argv から決まらないので -e も止める。
var psEnvRules = psEnvGroup("ps")

// psAbsEnvRules は絶対パスで呼ぶ形に同じ判定を当てる。
var psAbsEnvRules = psEnvGroup("/bin/ps")

// psFlags は ps の -h (ヘッダーの繰り返し) と --help を宣言する。宣言しないと pflag が help とみなして
// 解析に失敗する。ほかのフラグは psShowsEnv が自分で読む。
func psFlags(fs *pflag.FlagSet) {
	fs.BoolP("repeat-header", "h", false, "")
	fs.Bool("help", false, "")
}

func psEnvGroup(tool string) *argrule.Group {
	return &argrule.Group{
		Tool:  tool,
		Flags: psFlags,
		Deny: []argrule.Rule{
			argrule.Check{Desc: "ps の -E / -e、BSD 形式の e、format の environ (環境変数の表示)", Fn: psShowsEnv},
		},
		DenyReason: "ps で環境変数を表示する形 (-E / -e / BSD 形式の e / format の environ) をブロックしました。" +
			"全プロセスは -A で選び、出す列は `ps -Ao pid,pcpu,rss,comm -r` のように -o で指定してください",
	}
}
