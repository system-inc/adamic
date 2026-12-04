//go:build lintoracle

// Built only through the cohere overlay, so the upstream rule remains the oracle.
package main

import (
	"encoding/json"
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	rules "github.com/system-inc/cohere/internal/typescript_language/rules/core"
)

func oracleNoEmptyStaticBlock(options any) rule.Bound {
	return bindOracle(rules.NoEmptyStaticBlock, options)
}

// Upstream has no configurable options or options type. Decode its empty object
// explicitly so an options-bearing row cannot reach a nil adapter result.
func oracleNoEmptyStaticBlockOptions(fields []string) any {
	var decoded struct{}
	if len(fields) > 5 && fields[5] != "" {
		if decodeError := json.Unmarshal([]byte(fields[5]), &decoded); decodeError != nil {
			// Invariant: field 5 is JSON this package's tests wrote, and for this rule it is an object or null, the
			// shapes an empty struct decodes: the rule takes rule.NoOptions, which a capture marshals as {}, no witness
			// sidecar names it, and the all rows' shared bag is an object.
			panic(decodeError)
		}
	}
	return decoded
}
