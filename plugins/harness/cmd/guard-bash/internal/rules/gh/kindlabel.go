package gh

// 自分が所有するリポジトリの自分の PR へ、種類と area のラベルを足すだけの操作の判定。

import (
	"slices"
	"strings"

	"github.com/spf13/pflag"

	"github.com/usadamasa/agents-marketplace/plugins/harness/cmd/guard-bash/internal/argrule"
	"github.com/usadamasa/agents-marketplace/plugins/harness/cmd/guard-bash/internal/ghauthor"
)

// kindLabels は PR の種類のラベル。リリースノートの分類に使うだけで、workflow の引き金にならない。
// バージョンを決める tagpr:*、判定を表す risk:* は含めない。
// chore は一部のリポジトリにだけ残る分類のラベルで、同じく workflow の引き金にならない。
var kindLabels = []string{"bug", "chore", "documentation", "enhancement", "investigation", "refactor"}

// areaLabelPrefix は機能の area を表すラベルの接頭辞。
const areaLabelPrefix = "area: "

// onlyKindLabels は labels が 1 つ以上あり、すべて種類か area のラベルか。
func onlyKindLabels(labels []string) bool {
	return len(labels) > 0 && !slices.ContainsFunc(labels, func(l string) bool {
		return !slices.Contains(kindLabels, l) && !strings.HasPrefix(l, areaLabelPrefix)
	})
}

// ownPR は target が、自分が所有するリポジトリの、自分が作成した PR か issue だと確定したか。
func ownPR(target []string, repo string) bool {
	return ghauthor.OwnedBySelf(repo) && ghauthor.AuthoredBySelf(target)
}

// parseKindLabelEdit は `gh pr edit <番号 | URL> --add-label <種類か area>` だけの形を読み、対象のリポジトリを返す。
// ほかのフラグが付く形と、対象を書かない形は ok=false。
func parseKindLabelEdit(cl *argrule.Cmdline) (repo string, ok bool) {
	if cl.Args[0] != "gh" {
		return "", false
	}
	fs, pos, ok := argrule.ParseStrict(cl.Args[1:], func(fs *pflag.FlagSet) {
		fs.StringP("repo", "R", "", "")
		// gh と同じくカンマで分ける。
		fs.StringSlice("add-label", nil, "")
	})
	if !ok || len(pos) != 3 || pos[0] != "pr" || pos[1] != "edit" {
		return "", false
	}
	labels, _ := fs.GetStringSlice("add-label")
	repo, _ = fs.GetString("repo")
	if !onlyKindLabels(labels) || (repo == "" && fs.Changed("repo")) {
		return "", false
	}
	if strings.Contains(pos[2], "://") {
		return pos[2], true
	}
	return repo, true
}

func isKindLabelEdit(cl *argrule.Cmdline) bool {
	_, ok := parseKindLabelEdit(cl)
	return ok
}

func kindLabelTargetConfirmed(cl *argrule.Cmdline) bool {
	repo, _ := parseKindLabelEdit(cl)
	return ownPR(cl.Args, repo)
}

// kindLabelsDesc は一覧に出す、足してよいラベルの並び。
var kindLabelsDesc = strings.Join(kindLabels, " | ") + " | " + areaLabelPrefix + "*"
