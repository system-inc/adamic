//go:build lintoracle

// Built only through the cohere overlay, so the upstream rule remains the oracle.
package main

import (
	"encoding/json"

	"github.com/system-inc/cohere/internal/typescript_language/rule"
	rules "github.com/system-inc/cohere/internal/typescript_language/rules/core"
)

func oracleNoEmptyPattern(options any) rule.Bound { return bindOracle(rules.NoEmptyPattern, options) }

func oracleNoEmptyPatternOptions(fields []string) any {
	var options rules.NoEmptyPatternOptions
	if len(fields) > 5 && fields[5] != "" && fields[5] != "null" {
		if decodeError := json.Unmarshal([]byte(fields[5]), &options); decodeError != nil {
			// Invariant: field 5 is JSON this package's tests wrote, and each key NoEmptyPatternOptions declares holds
			// its type there: a captured row is json.Marshal of this type, no witness sidecar names this rule, and the
			// all rows' shared bag does not name allowObjectPatternsAsParameters.
			panic(decodeError)
		}
	}
	return options
}
