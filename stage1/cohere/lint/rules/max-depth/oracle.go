//go:build lintoracle

package main

import (
	"encoding/json"
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	rules "github.com/system-inc/cohere/internal/typescript_language/rules/core"
)

func oracleMaxDepth(options any) rule.Bound { return bindOracle(rules.MaxDepth, options) }

func oracleMaxDepthOptions(fields []string) any {
	settings := rules.DefaultMaxDepthSettings()
	if len(fields) > 5 && fields[5] != "" && fields[5] != "null" {
		if decodeError := json.Unmarshal([]byte(fields[5]), &settings); decodeError != nil {
			// Invariant: field 5 is JSON this package's tests wrote, and each key MaxDepthSettings declares holds its
			// type there: a captured row is json.Marshal of this type, no witness sidecar names this rule, and the all
			// rows' shared bag names neither maximum nor disabled.
			panic(decodeError)
		}
	}
	return settings
}
