//go:build lintoracle

// Built only through the cohere overlay, so the upstream rule remains the oracle.
package main

import (
	"encoding/json"
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	rules "github.com/system-inc/cohere/internal/typescript_language/rules/core"
)

func oracleNoWarningComments(options any) rule.Bound {
	return bindOracle(rules.NoWarningComments, options)
}

// oracleNoWarningCommentsOptions decodes field 5's captured options into the upstream type, and with none gives
// the type's zero value, as the shared oracle's decoder did before this rule moved.
func oracleNoWarningCommentsOptions(fields []string) any {
	var decoded rules.NoWarningCommentsOptions
	if fields[5] != "" {
		if decodeError := json.Unmarshal([]byte(fields[5]), &decoded); decodeError != nil {
			// Invariant: field 5 is JSON this package's tests wrote, and each key NoWarningCommentsOptions declares
			// holds what it reads: terms and decoration are lists of strings in every row, and location is "anywhere"
			// in the generated rows and the all rows' shared bag, or a capture's json.Marshal of
			// NoWarningCommentsLocation, which writes what its decoder reads.
			panic(decodeError)
		}
	}
	return decoded
}
