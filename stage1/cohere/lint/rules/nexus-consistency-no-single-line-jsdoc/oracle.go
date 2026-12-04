//go:build lintoracle

package main

import (
	"encoding/json"
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	rules "github.com/system-inc/cohere/internal/typescript_language/rules/nexus"
)

func oracleNexusConsistencyNoSingleLineJsdoc(options any) rule.Bound {
	return bindOracle(rules.ConsistencyNoSingleLineJsDoc, options)
}

// Upstream declares no options type and ignores options. Decode supplied JSON explicitly;
// returning the decoded value preserves that contract without dropping a captured options row.
func oracleNexusConsistencyNoSingleLineJsdocOptions(fields []string) any {
	decoded := any(struct{}{})
	if fields[5] != "" {
		if decodeError := json.Unmarshal([]byte(fields[5]), &decoded); decodeError != nil {
			// Invariant: field 5 is JSON this package's tests wrote, a literal, a capture's json.Marshal of the options
			// a rule ran with, or a sidecar decoded before its row was built, and decoding through a pointer to an
			// interface takes any JSON, so this only proves the cell parses; no witness sidecar names this rule.
			panic(decodeError)
		}
	}
	return decoded
}
