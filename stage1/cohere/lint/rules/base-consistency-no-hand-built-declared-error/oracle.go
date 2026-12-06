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
	decodeOptionsCell(base.ConsistencyNoHandBuiltDeclaredError.Name, fields, &decoded)
	return decoded
}
