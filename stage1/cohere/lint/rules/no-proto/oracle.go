//go:build lintoracle

package main

import (
	"encoding/json"
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	rules "github.com/system-inc/cohere/internal/typescript_language/rules/core"
)

func oracleNoProto(options any) rule.Bound { return bindOracle(rules.NoProto, options) }

// Upstream has no configuration type. Preserve supplied JSON rather than silently
// dropping it: the oracle's option guard also applies to configuration-free rules.
func oracleNoProtoOptions(fields []string) any {
	if len(fields) <= 5 || fields[5] == "" || fields[5] == "null" {
		return nil
	}
	var options any
	if err := json.Unmarshal([]byte(fields[5]), &options); err != nil {
		panic(err)
	}
	return options
}
