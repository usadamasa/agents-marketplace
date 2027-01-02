package git

import (
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"

	"github.com/usadamasa/agents-marketplace/plugins/harness/cmd/guard-bash/internal/bashguard"
	"github.com/usadamasa/agents-marketplace/plugins/harness/cmd/guard-bash/internal/envwalk"
)

const hooksPathKey = "core.hookspath"

const hooksPathReason = "git の hook の置き場 (core.hooksPath) を差し替える形はフックによりブロックされました。" +
	"pre-commit や commit-msg の hook を飛ばさず、hook が落ちる原因を直してから、差し替えを外して実行し直してください"

// HooksPath は core.hooksPath を差し替える形を deny する。--no-verify と同じく hook を飛ばせるため。
//
// 値が展開を含む形 (`-c core.hooksPath=$X`) も key は字面で決まるので、argv ではなく語の字面を見る。
//
// 関数へ引数で渡す形 (`g() { git "$@"; }; g -c core.hooksPath=x status`) は、key が呼び出しの側に
// あって git の語の字面に現れない。こちらは引数を本体に当てはめた argv で見る。
func HooksPath(src string, file *syntax.File) *bashguard.Verdict {
	if v := hooksPathWords(src, file); v != nil {
		return v
	}
	for _, args := range bashguard.CommandArgs(file) {
		if rest, ok := bashguard.ToolArgs(args, "git"); ok && overridesHooksPath(rest) {
			return bashguard.Deny(hooksPathReason)
		}
	}
	return nil
}

func hooksPathWords(src string, file *syntax.File) *bashguard.Verdict {
	return envwalk.Walk(src, file, envwalk.Visitor{
		Assign: func(name, value string) *bashguard.Verdict {
			value = strings.ToLower(strings.Trim(value, `"'`))
			if strings.HasPrefix(name, "GIT_CONFIG_KEY_") && value == hooksPathKey ||
				name == "GIT_CONFIG_PARAMETERS" && strings.Contains(value, hooksPathKey) {
				return bashguard.Deny(hooksPathReason)
			}
			return nil
		},
		Words: func(words []string) *bashguard.Verdict {
			if args, ok := bashguard.ToolArgs(words, "git"); ok && overridesHooksPath(args) {
				return bashguard.Deny(hooksPathReason)
			}
			return nil
		},
	})
}

// overridesHooksPath は git の引数が core.hooksPath をその場で渡すか、設定へ書き込むか。
func overridesHooksPath(args []string) bool {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "-") {
			return a == "config" && writesHooksPath(args[i+1:])
		}
		value, inline := strings.CutPrefix(a, "--config-env=")
		if !inline && globalOptsWithValue[a] && i+1 < len(args) {
			i++
			value = args[i]
			inline = a == "-c" || a == "--config-env"
		}
		if key, _, _ := strings.Cut(value, "="); inline && strings.EqualFold(key, hooksPathKey) {
			return true
		}
	}
	return false
}

// writesHooksPath は git config の引数が core.hooksPath を書き換えるか。
func writesHooksPath(args []string) bool {
	i := slices.IndexFunc(args, func(a string) bool { return strings.EqualFold(a, hooksPathKey) })
	if i < 0 || args[0] == "get" || slices.ContainsFunc(args, bashguard.IsGitConfigReadFlag) {
		return false
	}
	return i+1 < len(args) || args[0] == "unset" || slices.ContainsFunc(args, func(a string) bool {
		return strings.HasPrefix(a, "--unset")
	})
}
