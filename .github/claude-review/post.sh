#!/usr/bin/env bash
# verdict.sh の判定を、PR のレビューのコメント (event は COMMENT) と head SHA の commit status に書き、
# 判定の起点のラベルを外す。ラベルを付け直せば、同じ PR をもう一度判定できる。
# approve も request changes もしない。status の context は claude-review で、必須の check にはしない。
#
# 入力 (env): REPO, PR_NUMBER, HEAD_SHA, RUN_URL, WORK_DIR (絶対パス), TRIGGER_LABEL,
#             VERDICT (verdict.sh の出力。空なら error の high)
set -euo pipefail

: "${REPO:?}" "${PR_NUMBER:?}" "${HEAD_SHA:?}" "${RUN_URL:?}" "${WORK_DIR:?}" "${TRIGGER_LABEL:?}"
if [[ "$WORK_DIR" != /* ]]; then
  printf 'post: WORK_DIR must be absolute: %s\n' "$WORK_DIR" >&2
  exit 2
fi
readonly CONTEXT=claude-review

verdict=${VERDICT:-}
readonly SHAPE='(.risk | IN("low", "high")) and (.risk_reason | type == "string") and (.summary | type == "string")
  and (.findings | type == "array") and (.paths | type == "array") and (.review_error | type == "string")'
if [ -z "$verdict" ] || ! printf '%s' "$verdict" | jq -e "$SHAPE" > /dev/null; then
  verdict=$(jq -cn '"レビューの job から結果を受け取れなかった" as $why
    | {risk: "high", source: "error", risk_reason: $why, claude_risk: null, summary: "", findings: [], paths: [],
       review_error: $why}')
fi
readonly verdict

mkdir -p "$WORK_DIR"
printf '%s' "$verdict" | jq -r --arg sha "$HEAD_SHA" --arg run "$RUN_URL" '
  # パスも指摘も PR の側が決められる。mention を通知させず、code span を閉じさせない
  def esc: gsub("@"; "@​");
  def code: gsub("`"; "'\''") | esc;
  "<!-- claude-review -->",
  "## claude-review",
  "",
  "対象: `\($sha)`",
  "",
  "### 要約",
  "",
  (if .review_error != "" then "レビューを得られなかった: \(.review_error | esc)"
   else (.summary | esc) end),
  "",
  "### 指摘",
  "",
  (if (.findings | length) == 0 then "なし"
   else (.findings[]
     | "- **\(.severity)** [\(.aspect)] `\(.path | code)\(if .line then ":\(.line)" else "" end)`",
       "  - 問題: \(.problem | esc)",
       "  - 直し方: \(.suggestion | esc)")
   end),
  "",
  "### リスク: \(.risk)",
  "",
  "- 理由: \(.risk_reason | esc)",
  "- 出どころ: \(.source)",
  (if .claude_risk != null and .claude_risk != .risk then "- Claude の判定: \(.claude_risk)" else empty end),
  (if (.paths | length) > 0 then "- 固定パス:", (.paths[] | "  - `\(code)`") else empty end),
  "- 実行: \($run)",
  "",
  "このレビューは計測用で、マージを止めない。"
' > "$WORK_DIR/review.md"

risk=$(printf '%s' "$verdict" | jq -r .risk)
source=$(printf '%s' "$verdict" | jq -r .source)
readonly risk source

gh api --method POST "repos/$REPO/pulls/$PR_NUMBER/reviews" \
  -f event=COMMENT -f commit_id="$HEAD_SHA" -F body=@"$WORK_DIR/review.md" > /dev/null

# high でも state は success にする。必須でない check でも failure は PR を赤く見せるため、risk は description で示す
gh api --method POST "repos/$REPO/statuses/$HEAD_SHA" \
  -f state=success -f context="$CONTEXT" -f description="risk: $risk ($source)" -f target_url="$RUN_URL" > /dev/null

label_path=$(jq -rn --arg label "$TRIGGER_LABEL" '$label | @uri')
readonly label_path
gh api --method DELETE "repos/$REPO/issues/$PR_NUMBER/labels/$label_path" > /dev/null
