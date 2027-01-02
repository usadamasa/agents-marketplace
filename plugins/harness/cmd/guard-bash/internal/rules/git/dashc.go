package git

// 単独の `git -C <dir> push` を、-C の先のリポジトリへ照会して決めるときの判定。
//
// 照会で通すのは作業ブランチの push に留める。force の指定と base のブランチ宛ての push は、
// -C の先を照会できなかった頃と同じく ask に残す。

import (
	"slices"
	"strings"

	"github.com/usadamasa/agents-marketplace/plugins/harness/cmd/guard-bash/internal/argrule"
)

// dashCDir は、照会の実行位置に使っている `git -C <dir>` の先。空なら -C の先は照会しない。
var dashCDir string

// SetDashCWorkdir は、先頭の `-C <dir>` の先を照会の実行位置にする。SetWorkdir の後に呼ぶ。
func SetDashCWorkdir(dir string) {
	workdir = dir
	dashCDir = dir
}

// afterLookedUpDashC は、cl が照会の実行位置にした `git -C <dir>` で始まるとき、その後ろの引数を返す。
func afterLookedUpDashC(cl *argrule.Cmdline) (rest []string, ok bool) {
	if dashCDir == "" || len(cl.Args) < 3 || cl.Args[0] != "git" || cl.Args[1] != "-C" || cl.Args[2] != dashCDir {
		return nil, false
	}
	return cl.Args[3:], true
}

// dashCPushForcesOrHitsBase は、-C の先を照会して決める push が、force の指定を持つか base のブランチへ送るか。
// 送り先を照会で決められないときも true を返す。
func dashCPushForcesOrHitsBase(cl *argrule.Cmdline) bool {
	if _, ok := afterLookedUpDashC(cl); !ok {
		return false
	}
	verb, rest := verbArgs(cl)
	if verb != "push" {
		return false
	}
	p := parsePush(rest)
	if p.tagForm {
		return false
	}
	if p.allBranches || pushForces(rest) {
		return true
	}
	dsts, ok := pushDestinations(p)
	if !ok {
		return true
	}
	bases, ok := baseBranches()
	return !ok || slices.ContainsFunc(dsts, func(dst string) bool { return slices.Contains(bases, dst) })
}

// pushForces は git push の引数に force の指定 (-f、--force*、+<refspec>) があるか。
func pushForces(rest []string) bool {
	for _, a := range rest {
		switch {
		case a == "--":
			return false
		// --fo は --follow-tags と区別が付かず、git が受け付けない。
		case strings.HasPrefix(a, "--for"), shortBundleHas(a, 'f', "o"), strings.HasPrefix(a, "+"):
			return true
		}
	}
	return false
}

// pushDestinations は push が書き込む remote のブランチ名を返す。決められないときは ok が false。
func pushDestinations(p pushArgs) (dsts []string, ok bool) {
	srcs, ok := pushSources(p)
	if !ok || slices.Contains(srcs, "") {
		return nil, false
	}
	specs := p.refspecs()
	if len(specs) == 0 {
		// refspec の無い push の送り先は設定 (push.default、upstream) で決まる。
		dst, ok := currentPushBranch()
		return []string{dst}, ok
	}
	for _, spec := range specs {
		src, dst, hasDst := strings.Cut(spec, ":")
		if !hasDst {
			dst = src
		}
		if dst == "HEAD" || dst == "@" {
			if dst, ok = currentBranch(); !ok {
				return nil, false
			}
		}
		dsts = append(dsts, strings.TrimPrefix(dst, "refs/heads/"))
	}
	return dsts, true
}

// currentPushBranch は、refspec の無い push が現在のブランチを送る先のブランチ名を返す。
// 送り先の設定が無ければ、現在のブランチと同名になる。
func currentPushBranch() (string, bool) {
	if disabled || workdir == "" {
		return "", false
	}
	if lines, ok := gitLines(workdir, "rev-parse", "--symbolic-full-name", "@{push}"); ok && len(lines) == 1 {
		if rest, isRemote := strings.CutPrefix(lines[0], "refs/remotes/"); isRemote {
			_, name, _ := strings.Cut(rest, "/")
			return name, true
		}
	}
	return currentBranch()
}

// currentBranch は checkout しているブランチ名を返す。detached HEAD は ok が false。
func currentBranch() (string, bool) {
	if disabled || workdir == "" {
		return "", false
	}
	lines, ok := gitLines(workdir, "symbolic-ref", "--short", "HEAD")
	if !ok || len(lines) != 1 {
		return "", false
	}
	return lines[0], true
}

// baseBranches は base のブランチ名 (main、master、remote の既定ブランチ) を返す。
func baseBranches() ([]string, bool) {
	if disabled || workdir == "" {
		return nil, false
	}
	// remote の HEAD だけが symref を持つ。ほかの ref の行は空になり、gitLines が落とす。
	lines, ok := gitLines(workdir, "for-each-ref", "--format=%(symref)", "refs/remotes")
	if !ok {
		return nil, false
	}
	bases := []string{"main", "master"}
	for _, ref := range lines {
		if rest, isRemote := strings.CutPrefix(ref, "refs/remotes/"); isRemote {
			_, name, _ := strings.Cut(rest, "/")
			bases = append(bases, name)
		}
	}
	return bases, true
}
