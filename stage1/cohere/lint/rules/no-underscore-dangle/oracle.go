//go:build lintoracle

package main

import (
	"encoding/json"
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	rules "github.com/system-inc/cohere/internal/typescript_language/rules/core"
)

func oracleNoUnderscoreDangle(options any) rule.Bound {
	return bindOracle(rules.NoUnderscoreDangle, options)
}
func oracleNoUnderscoreDangleOptions(fields []string) any {
	var options rules.NoUnderscoreDangleOptions
	if len(fields) > 5 && fields[5] != "" {
		if decodeError := json.Unmarshal([]byte(fields[5]), &options); decodeError != nil {
			// Invariant: field 5 is JSON this package's tests wrote, and each key NoUnderscoreDangleOptions declares
			// holds its type there: a captured row is json.Marshal of this type, the witness sidecar gives
			// allowAfterThisConstructor a boolean, and the all rows' shared bag gives allow a list of strings.
			panic(decodeError)
		}
	}
	return options
}
