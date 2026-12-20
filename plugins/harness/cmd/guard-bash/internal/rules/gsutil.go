package rules

import (
	"slices"
	"strings"

	"github.com/spf13/pflag"

	"github.com/usadamasa/agents-marketplace/plugins/harness/cmd/guard-bash/internal/argrule"
)

// gsutilFlags はサブコマンドの手前に置くグローバルオプション (gsutil の getopt の宣言と同じ)。
// -h は help ではなく、値を取る header。サブコマンドから後ろは解析しない。
func gsutilFlags(fs *pflag.FlagSet) {
	fs.SetInterspersed(false)
	// 値を取る。
	fs.StringArrayP("header-value", "h", nil, "")
	fs.StringP("impersonate-service-account", "i", "", "")
	fs.StringArrayP("option-value", "o", nil, "")
	fs.String("perf-trace-token", "", "")
	fs.String("trace-token", "", "")
	fs.StringP("user-project", "u", "", "")
	// 値を取らない。長い --header と --option は短い形と違って値を取らない。
	fs.BoolP("debug", "d", false, "")
	fs.BoolP("detailedDebug", "D", false, "")
	fs.Bool("header", false, "")
	fs.BoolP("help", "?", false, "")
	fs.BoolP("multithreaded", "m", false, "")
	fs.Bool("option", false, "")
	fs.BoolP("quiet", "q", false, "")
	fs.Bool("testexceptiontraces", false, "")
	fs.BoolP("version", "v", false, "")
}

// gsutilDeleteCommands は削除のサブコマンド (rm・rb とその別名)。
var gsutilDeleteCommands = []string{
	"rm", "del", "delete", "remove",
	"rb", "deletebucket", "removebucket", "removebuckets", "rmdir",
}

// gsutilDeletes はオブジェクトかバケットを削除する形か。
func gsutilDeletes(cl *argrule.Cmdline) bool {
	return argrule.AnyView(cl, "gsutil", func(v *argrule.View) bool {
		pos := skipExpansions(v.Pos, gsutilFlags)
		return len(pos) > 0 && slices.Contains(gsutilDeleteCommands, pos[0])
	})
}

var gsutilRules = &argrule.Group{
	Tool:  "gsutil",
	Flags: gsutilFlags,
	Deny: []argrule.Rule{
		argrule.Check{Desc: "gsutil {" + strings.Join(gsutilDeleteCommands, ", ") + "}", Fn: gsutilDeletes},
	},
	DenyReason: "gsutil の削除 (オブジェクトの rm・バケットの rb) をブロックしました",
}
