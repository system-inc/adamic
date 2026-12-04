//go:build lintoracle

package main

import (
	"encoding/json"
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	rules "github.com/system-inc/cohere/internal/typescript_language/rules/core"
)

func oracleNoUnsafeNegation(options any) rule.Bound {
	return bindOracle(rules.NoUnsafeNegation, options)
}
func oracleNoUnsafeNegationOptions(fields []string) any {
	var options rules.NoUnsafeNegationOptions
	if len(fields) > 5 && fields[5] != "" {
		if decodeError := json.Unmarshal([]byte(fields[5]), &options); decodeError != nil {
			// Invariant: field 5 is JSON this package's tests wrote, and each key NoUnsafeNegationOptions declares
			// holds its type there: a captured row is json.Marshal of this type, the witness sidecar gives
			// enforceForOrderingRelations a boolean, and the all rows' shared bag does not name it.
			panic(decodeError)
		}
	}
	return options
}
