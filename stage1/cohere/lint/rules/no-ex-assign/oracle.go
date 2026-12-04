//go:build lintoracle

package main

import (
	"encoding/json"
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	rules "github.com/system-inc/cohere/internal/typescript_language/rules/core"
)

func oracleNoExAssign(options any) rule.Bound { return bindOracle(rules.NoExAssign, options) }

// Upstream has no options type and reads no options. Validate supplied JSON
// and return an explicit empty value so the harness never silently drops it.
func oracleNoExAssignOptions(fields []string) any {
	var options struct{}
	if fields[5] != "" {
		if decodeError := json.Unmarshal([]byte(fields[5]), &options); decodeError != nil {
			// Invariant: field 5 is JSON this package's tests wrote, and for this rule it is an object or null, the
			// shapes an empty struct decodes: the rule takes rule.NoOptions, which a capture marshals as {}, no witness
			// sidecar names it, and the all rows' shared bag is an object.
			panic(decodeError)
		}
	}
	return options
}
