//go:build lintoracle

// Built only through the cohere overlay, so the upstream rule remains the oracle.
package main

import (
	"encoding/json"
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	rules "github.com/system-inc/cohere/internal/typescript_language/rules/core"
)

func oracleEqeqeq(options any) rule.Bound { return bindOracle(rules.Eqeqeq, options) }
func oracleEqeqeqOptions(fields []string) any {
	if len(fields) > 5 && fields[5] != "" && fields[5] != "null" {
		options := rules.EqeqeqOptions{Mode: rules.EqeqeqMode(fields[2]), Null: rules.EqeqeqNullPolicy(fields[3])}
		if decodeError := json.Unmarshal([]byte(fields[5]), &options); decodeError != nil {
			// Invariant: field 5 is JSON this package's tests wrote, and each key EqeqeqOptions declares holds its type
			// there: a captured row is json.Marshal of this type, and the all rows' shared bag names neither mode nor
			// null.
			panic(decodeError)
		}
		return options
	}

	return rules.EqeqeqOptions{Mode: rules.EqeqeqMode(fields[2]), Null: rules.EqeqeqNullPolicy(fields[3])}
}
