//go:build lintoracle

package main

import (
	"encoding/json"
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	rules "github.com/system-inc/cohere/internal/typescript_language/rules/core"
)

func oracleNoMultiAssign(options any) rule.Bound { return bindOracle(rules.NoMultiAssign, options) }

// All-rule rows also carry options belonging to other rules. Decode the fields
// this rule owns into its upstream type, as the unified adapters do.
func oracleNoMultiAssignOptions(fields []string) any {
	var options rules.NoMultiAssignOptions
	if len(fields) > 5 && fields[5] != "" && fields[5] != "null" {
		if decodeError := json.Unmarshal([]byte(fields[5]), &options); decodeError != nil {
			// Invariant: field 5 is JSON this package's tests wrote, and each key NoMultiAssignOptions declares holds
			// its type there: a captured row is json.Marshal of this type, the witness sidecar gives
			// ignoreNonDeclaration a boolean, and the all rows' shared bag does not name it.
			panic(decodeError)
		}
	}
	return options
}
