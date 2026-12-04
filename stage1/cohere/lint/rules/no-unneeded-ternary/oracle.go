//go:build lintoracle

// Built only through the cohere overlay, so the upstream rule remains the oracle.
package main

import (
	"encoding/json"
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	rules "github.com/system-inc/cohere/internal/typescript_language/rules/core"
)

func oracleNoUnneededTernary(options any) rule.Bound {
	return bindOracle(rules.NoUnneededTernary, options)
}

// oracleNoUnneededTernaryOptions decodes field 5's captured options into the upstream type, and with none gives
// the type's zero value, as the shared oracle's decoder did before this rule moved.
func oracleNoUnneededTernaryOptions(fields []string) any {
	var decoded rules.NoUnneededTernaryOptions
	if fields[5] != "" {
		if decodeError := json.Unmarshal([]byte(fields[5]), &decoded); decodeError != nil {
			// Invariant: field 5 is JSON this package's tests wrote, and each key NoUnneededTernaryOptions declares
			// holds its type there: a captured row is json.Marshal of this type, no witness sidecar names this rule,
			// and the all rows' shared bag gives defaultAssignment a boolean.
			panic(decodeError)
		}
	}
	return decoded
}
