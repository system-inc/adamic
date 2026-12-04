//go:build lintoracle

package main

import (
	"encoding/json"
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	rules "github.com/system-inc/cohere/internal/typescript_language/rules/core"
)

func oracleNoUnsafeOptionalChaining(options any) rule.Bound {
	return bindOracle(rules.NoUnsafeOptionalChaining, options)
}
func oracleNoUnsafeOptionalChainingOptions(fields []string) any {
	var options rules.NoUnsafeOptionalChainingOptions
	if len(fields) > 5 && fields[5] != "" {
		if decodeError := json.Unmarshal([]byte(fields[5]), &options); decodeError != nil {
			// Invariant: field 5 is JSON this package's tests wrote, and each key NoUnsafeOptionalChainingOptions
			// declares holds its type there: a captured row is json.Marshal of this type, no witness sidecar names this
			// rule, and the all rows' shared bag does not name disallowArithmeticOperators.
			panic(decodeError)
		}
	}
	return options
}
