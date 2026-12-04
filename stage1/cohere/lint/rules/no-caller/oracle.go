//go:build lintoracle

package main

import (
	"encoding/json"

	"github.com/system-inc/cohere/internal/typescript_language/rule"
	rules "github.com/system-inc/cohere/internal/typescript_language/rules/core"
)

func oracleNoCaller(options any) rule.Bound { return bindOracle(rules.NoCaller, options) }

// NoCaller defines no options struct and ignores its any argument. Decode captured
// JSON nevertheless so an explicit options row never silently drops its payload.
func oracleNoCallerOptions(fields []string) any {
	if len(fields) <= 5 || fields[5] == "" {
		return nil
	}
	var decoded json.RawMessage
	if decodeError := json.Unmarshal([]byte(fields[5]), &decoded); decodeError != nil {
		// Invariant: field 5 is JSON this package's tests wrote, a literal, a capture's json.Marshal of the options
		// a rule ran with, or a sidecar decoded before its row was built, and a json.RawMessage takes any JSON, so
		// this decode only proves the cell parses; no witness sidecar names this rule.
		panic(decodeError)
	}
	// A null cell carries no options, so the rule runs unconfigured.
	if string(decoded) == "null" {
		return nil
	}
	return decoded
}
