package rules

import (
	"encoding/csv"
	"path"
	"slices"
	"strings"

	"github.com/spf13/pflag"

	"github.com/usadamasa/agents-marketplace/plugins/harness/cmd/guard-bash/internal/argrule"
)

// dockerFlags はサブコマンドの手前に置くグローバルフラグ。
// -v がサブコマンドで別の意味 (volume) になるので、サブコマンドから後ろは dockerRunFlags で読み直す。
func dockerFlags(fs *pflag.FlagSet) {
	fs.SetInterspersed(false)
	// 値を取る。
	fs.String("config", "", "")
	fs.StringP("context", "c", "", "")
	fs.StringP("host", "H", "", "")
	fs.StringP("log-level", "l", "", "")
	fs.String("tlscacert", "", "")
	fs.String("tlscert", "", "")
	fs.String("tlskey", "", "")
	// 値を取らない。
	fs.BoolP("debug", "D", false, "")
	fs.BoolP("help", "h", false, "")
	fs.Bool("tls", false, "")
	fs.Bool("tlsverify", false, "")
	fs.BoolP("version", "v", false, "")
}

// dockerRunFlags は run と create のフラグ。イメージから後ろはコンテナの引数なので解析しない。
//
// 値を取る長いフラグは、判定に使うものと短縮形を持つものだけを宣言する。
// 宣言の無いフラグは、次のトークンが `-` で始まらなければ値として読み飛ばされる。
func dockerRunFlags(fs *pflag.FlagSet) {
	fs.SetInterspersed(false)
	// 値を取る。-h は help ではなく hostname。
	fs.StringArrayP("attach", "a", nil, "")
	fs.StringP("cpu-shares", "c", "", "")
	fs.StringArrayP("env", "e", nil, "")
	fs.StringP("hostname", "h", "", "")
	fs.StringArrayP("label", "l", nil, "")
	fs.StringP("memory", "m", "", "")
	fs.StringArray("mount", nil, "")
	fs.StringArrayP("publish", "p", nil, "")
	fs.StringP("user", "u", "", "")
	fs.StringArrayP("volume", "v", nil, "")
	fs.StringP("workdir", "w", "", "")
	// -1 を値に取る。
	fs.String("memory-swap", "", "")
	fs.String("memory-swappiness", "", "")
	fs.String("oom-score-adj", "", "")
	fs.String("pids-limit", "", "")
	// 値を取らない。
	fs.BoolP("detach", "d", false, "")
	fs.Bool("disable-content-trust", false, "")
	fs.Bool("help", false, "")
	fs.Bool("init", false, "")
	fs.BoolP("interactive", "i", false, "")
	fs.Bool("no-healthcheck", false, "")
	fs.Bool("oom-kill-disable", false, "")
	fs.Bool("privileged", false, "")
	fs.BoolP("publish-all", "P", false, "")
	fs.BoolP("quiet", "q", false, "")
	fs.Bool("read-only", false, "")
	fs.Bool("rm", false, "")
	fs.Bool("sig-proxy", false, "")
	fs.BoolP("tty", "t", false, "")
	fs.Bool("use-api-socket", false, "")
}

// dockerMountsHostRoot は run / create がホストのルートを bind mount する形か。
func dockerMountsHostRoot(cl *argrule.Cmdline) bool {
	return argrule.AnyView(cl, "docker", func(v *argrule.View) bool {
		pos := skipExpansions(v.Pos, dockerFlags)
		if len(pos) > 0 && pos[0] == "container" {
			pos = skipExpansions(pos[1:], dockerFlags)
		}
		if len(pos) == 0 || (pos[0] != "run" && pos[0] != "create") {
			return false
		}
		// 展開を含む引数 (空文字) はフラグの並びかもしれないので、イメージと決めずに後ろも読む。
		for rest := pos[1:]; ; {
			run := argrule.Parse(rest, dockerRunFlags)
			if help, _ := run.FS.GetBool("help"); !run.OK || help {
				return false
			}
			if dockerRunMountsRoot(run) {
				return true
			}
			if len(run.Pos) == 0 || run.Pos[0] != "" {
				return false
			}
			rest = run.Pos[1:]
		}
	})
}

func dockerRunMountsRoot(run *argrule.View) bool {
	volumes, _ := run.FS.GetStringArray("volume")
	mounts, _ := run.FS.GetStringArray("mount")
	return slices.ContainsFunc(volumes, dockerVolumeIsRoot) || slices.ContainsFunc(mounts, dockerMountIsRoot)
}

// dockerVolumeIsRoot は --volume の値がホストのルートを指すか。コロンの無い値はコンテナ側のパスだけの匿名 volume。
func dockerVolumeIsRoot(value string) bool {
	src, _, ok := strings.Cut(value, ":")
	return ok && isRootPath(src)
}

// dockerMountIsRoot は --mount の値がホストのルートを指すか。docker と同じく CSV で読み、key の大文字小文字を区別しない。
func dockerMountIsRoot(value string) bool {
	fields, err := csv.NewReader(strings.NewReader(value)).Read()
	if err != nil {
		return false
	}
	return slices.ContainsFunc(fields, func(f string) bool {
		key, value, _ := strings.Cut(f, "=")
		switch strings.ToLower(key) {
		case "source", "src":
			return isRootPath(value)
		case "volume-opt":
			// local driver の volume は device のパスを bind mount できる。
			device, ok := strings.CutPrefix(value, "device=")
			return ok && isRootPath(device)
		}
		return false
	})
}

// isRootPath は字面で / に解決されるパスか (`//`、`/.`、`/tmp/..` を含む)。
func isRootPath(p string) bool { return path.Clean(p) == "/" }

var dockerRules = &argrule.Group{
	Tool:  "docker",
	Flags: dockerFlags,
	Deny: []argrule.Rule{
		argrule.Check{
			Desc: "docker [container] run | create の -v・--volume・--mount でホストのルート / を bind mount する形",
			Fn:   dockerMountsHostRoot,
		},
	},
	DenyReason: "docker でホストのルート / を bind mount する形をブロックしました。コンテナに要るディレクトリだけを mount してください",
}
