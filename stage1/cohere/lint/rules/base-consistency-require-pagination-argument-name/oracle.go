//go:build lintoracle

package main

import (
	"encoding/json"
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	"github.com/system-inc/cohere/internal/typescript_language/rules/base"
)

func oracleRequirePaginationArgumentName(options any) rule.Bound {
	return bindOracle(base.ConsistencyRequirePaginationArgumentName, options)
}

// Upstream has no options type and ignores its options argument. Decode and retain
// the actual JSON payload so the shared no-dropped-options guard remains intact.
func oracleRequirePaginationArgumentNameOptions(fields []string) any {
	if len(fields) <= 5 || fields[5] == "" || fields[5] == "null" {
		return struct{}{}
	}
	var options json.RawMessage
	if decodeError := json.Unmarshal([]byte(fields[5]), &options); decodeError != nil {
		// Invariant: field 5 is JSON this package's tests wrote, a literal, a capture's json.Marshal of the options
		// a rule ran with, or a sidecar decoded before its row was built, and a json.RawMessage takes any JSON, so
		// this decode only proves the cell parses; no witness sidecar names this rule.
		panic(decodeError)
	}
	return options
}
