//go:build lintoracle

// Built only through the cohere overlay, so the upstream rule remains the oracle.
package main

import (
	"encoding/json"
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	rules "github.com/system-inc/cohere/internal/typescript_language/rules/core"
)

func oracleNoBitwise(options any) rule.Bound { return bindOracle(rules.NoBitwise, options) }

// oracleNoBitwiseOptions decodes field 5's captured options into the upstream type, and with none gives
// the type's zero value, as the shared oracle's decoder did before this rule moved.
func oracleNoBitwiseOptions(fields []string) any {
	var decoded rules.NoBitwiseOptions
	if fields[5] != "" {
		if decodeError := json.Unmarshal([]byte(fields[5]), &decoded); decodeError != nil {
			// Invariant: field 5 is JSON this package's tests wrote, and each key NoBitwiseOptions declares holds its
			// type there: a captured row is json.Marshal of this type, the witness sidecar gives allow a list of
			// strings, and the all rows' shared bag gives allow a list of strings and int32Hint a boolean.
			panic(decodeError)
		}
	}
	return decoded
}
