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
	decodeOptionsCell(base.ConsistencyRequirePaginationArgumentName.Name, fields, &options)
	return options
}
