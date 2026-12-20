package rules

import (
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/pflag"

	"github.com/usadamasa/agents-marketplace/plugins/harness/cmd/guard-bash/internal/argrule"
)

// terraformFlags はサブコマンドの手前に置くグローバルオプション。
//
// terraform の長いオプションは `-chdir=DIR` のように `-` 1 つで始まり、pflag は短いフラグの束と読む。
// 先頭の 1 文字を宣言して 1 トークンを読み切らせ、サブコマンドから後ろは解析しない。
func terraformFlags(fs *pflag.FlagSet) {
	fs.SetInterspersed(false)
	fs.StringP("chdir", "c", "", "")
	fs.BoolP("help", "h", false, "")
	fs.BoolP("version", "v", false, "")
}

// terraformDestroys は全リソースを破棄する形か。-help は位置を問わず使い方の表示になる。
func terraformDestroys(cl *argrule.Cmdline) bool {
	return argrule.AnyView(cl, "terraform", func(v *argrule.View) bool {
		pos := skipExpansions(v.Pos, terraformFlags)
		if len(pos) == 0 || slices.Contains(pos, "-help") {
			return false
		}
		switch pos[0] {
		case "destroy":
			return true
		case "apply":
			return slices.ContainsFunc(pos[1:], terraformDestroyFlag)
		}
		return false
	})
}

// terraformDestroyFlag は arg が -destroy を有効にするか。Go の flag は `--destroy` と `-destroy=<bool>` も受ける。
func terraformDestroyFlag(arg string) bool {
	name, value, hasValue := strings.Cut(arg, "=")
	if name != "-destroy" && name != "--destroy" {
		return false
	}
	if !hasValue {
		return true
	}
	on, err := strconv.ParseBool(value)
	return err == nil && on
}

// terraformRules は全リソースの破棄だけを止める。
//
// `plan -destroy -out` で保存した plan を apply する形は、argv から中身が分からないので通る。
var terraformRules = &argrule.Group{
	Tool:  "terraform",
	Flags: terraformFlags,
	Deny: []argrule.Rule{
		argrule.Check{Desc: "terraform destroy、terraform apply -destroy", Fn: terraformDestroys},
	},
	DenyReason: "terraform の全リソースの破棄 (destroy・apply -destroy) をブロックしました",
}
