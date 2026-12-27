package rules

import (
	"mvdan.cc/sh/v3/syntax"

	"github.com/usadamasa/agents-marketplace/plugins/harness/cmd/guard-bash/internal/bashguard"
	"github.com/usadamasa/agents-marketplace/plugins/harness/cmd/guard-bash/internal/envwalk"
)

// CurlConfigDir は、curl が既定で読む curlrc の置き場を環境変数で差し替える形を止める。
// curlrc は --config と同じく任意のオプションを足せるので、フラグに現れない送信を隠せる。
//
// CURL_HOME は curl だけが読むので deny にする。HOME と XDG_CONFIG_HOME は、同じコマンドの中の
// 別のコマンドのために変えることもあるので、curl を一緒に実行するときだけ ask にする。
func CurlConfigDir(src string, file *syntax.File) *bashguard.Verdict {
	moved, runsCurl := "", false
	v := envwalk.Walk(src, file, envwalk.Visitor{
		Assign: func(name, _ string) *bashguard.Verdict {
			switch name {
			case "CURL_HOME":
				return bashguard.Deny("CURL_HOME で curl の設定 (.curlrc) の置き場を差し替える形をブロックしました。代入を外し、要るオプションは curl の引数に書いてください")
			case "HOME", "XDG_CONFIG_HOME":
				moved = name
			}
			return nil
		},
		Words: func(words []string) *bashguard.Verdict {
			if _, ok := bashguard.ToolArgs(words, "curl"); ok {
				runsCurl = true
			}
			return nil
		},
	})
	if v == nil && moved != "" && runsCurl {
		return bashguard.Ask("%s を変えたコマンドで curl を実行します。変えた先の .curlrc が、引数に現れない送信のオプションを足しうるため確認します。curl に要らない代入なら、curl を別のコマンドに分けてください", moved)
	}
	return v
}
