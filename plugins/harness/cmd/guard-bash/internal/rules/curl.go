package rules

import (
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/spf13/pflag"

	"github.com/usadamasa/agents-marketplace/plugins/harness/cmd/guard-bash/internal/argrule"
)

// curlSendFlags はボディ・フォーム・アップロード・資格情報を送るフラグ。
// -K/--config は別ファイルから任意のオプションを読み込むので、上のフラグを隠せる。
var curlSendFlags = []string{
	"config",
	"cookie",
	"data",
	"data-ascii",
	"data-binary",
	"data-raw",
	"data-urlencode",
	"form",
	"form-string",
	"json",
	"oauth2-bearer",
	"upload-file",
	"user",
}

// curlWriteMethods は明示されたら止める HTTP メソッド。GET / HEAD だけを対象外に
// するのではなく危険な側を列挙する (allow に置くと同 group の deny を追い越すため)。
var curlWriteMethods = []string{"CONNECT", "DELETE", "OPTIONS", "PATCH", "POST", "PUT", "TRACE"}

// curlFlags は curl のフラグ。短縮フラグは `-sSd` のように束ねられるので、
// 日常的に使う短縮フラグは値の有無まで宣言しておく。未宣言の短縮フラグが束に
// 混ざると、pflag は後ろの位置引数をその値として読み飛ばしてしまう。
func curlFlags(fs *pflag.FlagSet) {
	for _, s := range []struct{ long, short string }{
		{"data", "d"}, {"form", "F"}, {"upload-file", "T"}, {"config", "K"},
		{"cookie", "b"}, {"user", "u"}, {"request", "X"},
		{"header", "H"}, {"output", "o"}, {"write-out", "w"}, {"user-agent", "A"},
		{"referer", "e"}, {"range", "r"}, {"cookie-jar", "c"}, {"dump-header", "D"},
		{"proxy", "x"}, {"max-time", "m"}, {"cert", "E"}, {"continue-at", "C"},
	} {
		fs.StringArrayP(s.long, s.short, nil, "")
	}
	for _, long := range []string{
		"data-ascii", "data-binary", "data-raw", "data-urlencode", "json",
		"form-string", "oauth2-bearer",
	} {
		fs.StringArray(long, nil, "")
	}
	for _, s := range []struct{ long, short string }{
		{"silent", "s"}, {"show-error", "S"}, {"fail", "f"}, {"insecure", "k"},
		{"location", "L"}, {"verbose", "v"}, {"include", "i"}, {"head", "I"},
		{"get", "G"}, {"globoff", "g"}, {"no-buffer", "N"}, {"remote-name", "O"},
		{"remote-header-name", "J"}, {"junk-session-cookies", "j"}, {"netrc", "n"},
		{"list-only", "l"}, {"progress-bar", "#"}, {"ipv4", "4"}, {"ipv6", "6"},
		{"http1.0", "0"}, {"compressed", ""},
	} {
		fs.BoolP(s.long, s.short, false, "")
	}
}

// curlSends は curl がデータを送る形か。Atlassian の添付アップロードは除く。
func curlSends(cl *argrule.Cmdline) bool {
	if len(cl.Args) > 0 && cl.Args[0] == "curl" && curlAtlassianUpload(cl.Args[1:]) {
		return false
	}
	return argrule.AnyView(cl, "curl", func(v *argrule.View) bool {
		if v.Changed(curlSendFlags...) {
			return true
		}
		methods, _ := v.FS.GetStringArray("request")
		return slices.ContainsFunc(methods, func(m string) bool {
			return slices.ContainsFunc(curlWriteMethods, func(w string) bool { return strings.HasPrefix(m, w) })
		})
	})
}

// curlAtlassianUploadURL は Atlassian MCP の createConfluenceAttachment が返す宛先。
// 文字列全体を照合し、userinfo・クエリ・glob のように curl と解釈がずれる形を落とす。
var curlAtlassianUploadURL = regexp.MustCompile(`^https://([a-z0-9][a-z0-9-]*)\.atlassian\.net/wiki/api/v2/content/[0-9]+/attachment-upload$`)

// curlAtlassianSitesEnv は添付を上げてよい site (`<site>.atlassian.net` の <site>) をカンマ区切りで持つ。
// 任意の site を通すと、渡された URL とトークンで手元のファイルを他人の Confluence へ上げられる。
// site を公開リポジトリに書かないよう、利用者の環境から受け取る。未設定なら例外を無効にする。
const curlAtlassianSitesEnv = "GUARD_BASH_ATLASSIAN_SITES"

func curlAtlassianSiteAllowed(site string) bool {
	for s := range strings.SplitSeq(os.Getenv(curlAtlassianSitesEnv), ",") {
		if s = strings.TrimSpace(s); s != "" && s == site {
			return true
		}
	}
	return false
}

// curlAtlassianUploadFlags は添付アップロードで付けてよいフラグ。
// 未宣言のフラグ (--url、--next) は宛先を足せるので、ParseStrict で弾く。
var curlAtlassianUploadFlags = []string{"fail", "form", "header", "location", "request", "show-error", "silent"}

// curlAtlassianUpload は curl の引数が、Atlassian の添付 1 件への --form の POST だけか。
//
// 見た argv と実行時の argv が一致する形に限る。argv の先頭が curl でない形 (xargs や op run の
// ラップ) は後ろに引数を足せる。展開を含む引数 (空文字になる) と、glob・ブレースの字を含む引数は
// 語分割や展開で増えうる。クォートの有無は argv から分からないので、字を含めば止める。
func curlAtlassianUpload(args []string) bool {
	if slices.ContainsFunc(args, func(a string) bool { return a == "" || strings.ContainsAny(a, "*?[]{}") }) {
		return false
	}
	fs, pos, ok := argrule.ParseStrict(args, curlFlags)
	if !ok || len(pos) != 1 || !fs.Changed("form") {
		return false
	}
	m := curlAtlassianUploadURL.FindStringSubmatch(pos[0])
	if m == nil || !curlAtlassianSiteAllowed(m[1]) {
		return false
	}
	allowed := true
	fs.Visit(func(f *pflag.Flag) {
		if !slices.Contains(curlAtlassianUploadFlags, f.Name) {
			allowed = false
		}
	})
	methods, _ := fs.GetStringArray("request")
	return allowed && !slices.ContainsFunc(methods, func(m string) bool { return m != "POST" })
}

// curlRules は curl のうちデータを送る形だけを止める。
//
// permissions の `Bash(curl:*)` deny は prefix マッチでフラグを解析できないため、
// 取得のためだけの curl まで巻き込んで止めていた (直近30日で 20 件)。curl は
// sandbox.excludedCommands に無いので sandbox の中で動き、到達先は
// sandbox.network.allowedDomains に縛られている。egress 先の制御はそちらに任せ、
// ここでは「ボディを送る形」と「資格情報をフラグで渡す形」だけを落とす。
//
// `-H 'Authorization: ...'` のような自前ヘッダは通す。ヘッダは取得のために日常的に
// 要るもので、これを止めると deny の範囲が元の blanket deny に戻ってしまう。
var curlRules = &argrule.Group{
	Tool:  "curl",
	Flags: curlFlags,
	Deny: []argrule.Rule{
		argrule.Check{
			Desc: "curl のボディ・フォーム・アップロード・資格情報のフラグ、非 GET の --request (GUARD_BASH_ATLASSIAN_SITES の site の添付アップロードへの --form は除く)",
			Fn:   curlSends,
		},
	},
	DenyReason: "curl のデータ送信 (ボディ・アップロード・資格情報・非 GET メソッド) をブロックしました",
}
