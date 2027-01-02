module github.com/usadamasa/agents-marketplace/plugins/harness

// encoding/json の脆弱性 (GO-2026-7038) は go1.27.5 で修正された。go 行を下限にして、
// build-guards.sh と build-analyze-tokens.sh による利用者の手元のビルドも修正版に限る
go 1.27.5

require (
	github.com/santhosh-tekuri/jsonschema/v6 v6.0.3
	github.com/spf13/pflag v1.0.10
	github.com/vektah/gqlparser/v2 v2.5.62
	go.yaml.in/yaml/v4 v4.0.0
	mvdan.cc/sh/v3 v3.14.0
)

require golang.org/x/text v0.45.0 // indirect
