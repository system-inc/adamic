//go:build lintoracle

package main

import (
	"encoding/json"

	"github.com/system-inc/cohere/internal/typescript_language/rule"
	rules "github.com/system-inc/cohere/internal/typescript_language/rules/nexus"
)

func oracleConsistencyNoMultilineArrowFunction(options any) rule.Bound {
	return bindOracle(rules.ConsistencyNoMultilineArrowFunction, options)
}

// Upstream accepts any and reads no options. Decode the actual JSON value rather than
// returning nil for an option-bearing row; there is no upstream concrete options struct.
func oracleConsistencyNoMultilineArrowFunctionOptions(fields []string) any {
	if fields[5] == "" || fields[5] == "null" {
		return nil
	}
	var decoded json.RawMessage
	decodeOptionsCell(rules.ConsistencyNoMultilineArrowFunction.Name, fields, &decoded)
	return decoded
}
