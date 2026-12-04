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
	if fields[5] == "" {
		return nil
	}
	var decoded json.RawMessage
	if decodeError := json.Unmarshal([]byte(fields[5]), &decoded); decodeError != nil {
		// Invariant: field 5 is JSON this package's tests wrote, a literal, a capture's json.Marshal of the options
		// a rule ran with, or a sidecar decoded before its row was built, and a json.RawMessage takes any JSON, so
		// this decode only proves the cell parses; this rule's one witness sidecar is {}.
		panic(decodeError)
	}
	// A null cell carries no options, so the rule runs unconfigured.
	if string(decoded) == "null" {
		return nil
	}
	return decoded
}
