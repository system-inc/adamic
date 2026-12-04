//go:build lintoracle

package main

import (
	"encoding/json"
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	rules "github.com/system-inc/cohere/internal/typescript_language/rules/typescript"
)

func oracleAdjacentOverloadSignatures(options any) rule.Bound {
	return bindOracle(rules.AdjacentOverloadSignatures, options)
}

// This upstream rule has an empty options schema and ignores options in Run.
// Decode supplied JSON rather than silently dropping the manifest field.
func oracleAdjacentOverloadSignaturesOptions(fields []string) any {
	var options struct{}
	if len(fields) > 5 && fields[5] != "" {
		if decodeError := json.Unmarshal([]byte(fields[5]), &options); decodeError != nil {
			// Invariant: field 5 is JSON this package's tests wrote, and for this rule it is an object or null, the
			// shapes an empty struct decodes: the rule takes rule.NoOptions, which a capture marshals as {}, no witness
			// sidecar names it, and the all rows' shared bag is an object.
			panic(decodeError)
		}
	}
	return options
}
