//go:build lintoracle

package main

import (
	"encoding/json"

	"github.com/system-inc/cohere/internal/typescript_language/rule"
	"github.com/system-inc/cohere/internal/typescript_language/rules/base"
)

func oracleConsistencyNoHandBuiltDeclaredError(options any) rule.Bound {
	return bindOracle(base.ConsistencyNoHandBuiltDeclaredError, options)
}

func oracleConsistencyNoHandBuiltDeclaredErrorOptions(fields []string) any {
	// Upstream declares no options schema or options type; Run accepts any and ignores it.
	// Retain supplied JSON rather than returning nil and dropping an option-bearing row.
	if len(fields) <= 5 ||
		fields[1] != "base/consistency-no-hand-built-declared-error" ||
		fields[5] == "" ||
		fields[5] == "null" {
		return nil
	}
	var decoded json.RawMessage
	if decodeError := json.Unmarshal([]byte(fields[5]), &decoded); decodeError != nil {
		// Invariant: field 5 is JSON this package's tests wrote, a literal, a capture's json.Marshal of the options
		// a rule ran with, or a sidecar decoded before its row was built, and a json.RawMessage takes any JSON, so
		// this decode only proves the cell parses; no witness sidecar names this rule.
		panic(decodeError)
	}
	return decoded
}
