// Package jsonflag は root のグローバルオプション --json の配線を持つ。どのサブコマンドも対応し、付けると結果を
// JSON で stdout に出す。flag の組み合わせで JSON にできないとき (harvest --detach) は、コマンドが Reject で error にする
// (文字の出力を JSON と思い込んで読む事故を避ける)。
package jsonflag

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/spf13/cobra"
)

// Name は flag の名前。
const Name = "json"

// Add は root に --json を足す。
func Add(root *cobra.Command) {
	root.PersistentFlags().Bool(Name, false, "出力を JSON にする")
}

// Reject は what の flag を付けた cmd が --json に対応していない error を返す。
func Reject(cmd *cobra.Command, what string) error {
	return fmt.Errorf("%s %s は --json に対応していない", cmd.CommandPath(), what)
}

// Enabled は --json が付いているかを返す。root に Add していない (テストで単体のコマンドを動かす) ときは false。
func Enabled(cmd *cobra.Command) bool {
	on, err := cmd.Flags().GetBool(Name)
	return err == nil && on
}

// Write は v を字下げ付きの JSON で w に書く。
func Write(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}
