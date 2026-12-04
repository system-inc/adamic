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
	var options json.RawMessage
	if decodeError := json.Unmarshal([]byte(fields[5]), &options); decodeError != nil {
		// Invariant: field 5 is JSON this package's tests wrote, a literal, a capture's json.Marshal of the options
		// a rule ran with, or a sidecar decoded before its row was built, and a json.RawMessage takes any JSON, so
		// this decode only proves the cell parses; no witness sidecar names this rule.
		panic(decodeError)
	}
	return options
}
