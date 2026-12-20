package rules

import (
	"flag"
	"io"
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

// anyTerraform は fn に当たる terraform の呼び出しがあるか。fn にはサブコマンドから後ろを渡す。
// -help は位置を問わず使い方の表示になる。
func anyTerraform(cl *argrule.Cmdline, fn func(pos []string) bool) bool {
	return argrule.AnyView(cl, "terraform", func(v *argrule.View) bool {
		pos := skipExpansions(v.Pos, terraformFlags)
		return len(pos) > 0 && !slices.Contains(pos, "-help") && fn(pos)
	})
}

// terraformDestroys は全リソースを破棄する形か。
func terraformDestroys(cl *argrule.Cmdline) bool {
	return anyTerraform(cl, func(pos []string) bool {
		switch pos[0] {
		case "destroy":
			return true
		case "apply":
			return slices.ContainsFunc(pos[1:], terraformDestroyFlag)
		}
		return false
	})
}

// terraformRemovesState は state からリソースを外す形か。
func terraformRemovesState(cl *argrule.Cmdline) bool {
	return anyTerraform(cl, func(pos []string) bool {
		return len(pos) > 1 && pos[0] == "state" && pos[1] == "rm" && !terraformStateRmDryRun(pos[2:])
	})
}

// terraformStateRmDryRun は `state rm` の引数 args で -dry-run が有効になるか。
//
// `-backup -dry-run` の -dry-run は値で、アドレスの後ろの -dry-run はフラグにならない。
// terraform と同じ標準の flag で読み、読めない形は有効とみなさない。
func terraformStateRmDryRun(args []string) bool {
	fs := flag.NewFlagSet("state rm", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dryRun := fs.Bool("dry-run", false, "")
	fs.Bool("ignore-remote-version", false, "")
	fs.Bool("lock", true, "")
	for _, name := range []string{"backup", "lock-timeout", "state", "var", "var-file"} {
		fs.String(name, "", "")
	}
	// terraform はこの 2 つを、値の位置にあってもフラグの解析より先に取り除く。
	rest := slices.DeleteFunc(slices.Clone(args), func(a string) bool {
		return a == "-no-color" || a == "-compact-warnings"
	})
	return fs.Parse(rest) == nil && *dryRun
}

// terraformDeletesWorkspace は workspace を state ごと消す形か。env は workspace の旧名。
func terraformDeletesWorkspace(cl *argrule.Cmdline) bool {
	return anyTerraform(cl, func(pos []string) bool {
		return len(pos) > 1 && (pos[0] == "workspace" || pos[0] == "env") && pos[1] == "delete"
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

// terraformRules は全リソースの破棄と、state・workspace の削除を止める。
//
// `plan -destroy -out` で保存した plan を apply する形は、argv から中身が分からないので通る。
var terraformRules = &argrule.Group{
	Tool:  "terraform",
	Flags: terraformFlags,
	Deny: []argrule.Rule{
		argrule.Check{Desc: "terraform destroy、terraform apply -destroy", Fn: terraformDestroys},
		argrule.Hinted{
			Rule: argrule.Check{Desc: "terraform state rm (-dry-run を除く)", Fn: terraformRemovesState},
			Hint: "アドレスの前に -dry-run を付けた形は通ります",
		},
		argrule.Check{Desc: "terraform workspace delete (旧名 env delete)", Fn: terraformDeletesWorkspace},
	},
	DenyReason: "terraform の破棄と削除 (destroy・apply -destroy・state rm・workspace delete) をブロックしました",
}
