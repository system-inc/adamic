//go:build lintoracle

// Built only through the cohere overlay, so the upstream rule remains the oracle.
package main

import (
	"encoding/json"
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	rules "github.com/system-inc/cohere/internal/typescript_language/rules/core"
)

func oracleNoReturnAssign(options any) rule.Bound { return bindOracle(rules.NoReturnAssign, options) }

// oracleNoReturnAssignOptions decodes the rule's one option, a mode written as a bare JSON string such as
// "always". Anything else carries no mode: a null row, or an "all" row's object of other rules' options,
// leaves the rule its default, as the shared oracle's decoder did before this rule moved.
func oracleNoReturnAssignOptions(fields []string) any {
	if fields[5] == "" || fields[5][0] != '"' {
		return nil
	}
	var decoded rules.NoReturnAssignOptions
	if decodeError := json.Unmarshal([]byte(fields[5]), &decoded); decodeError != nil {
		// Invariant: the cell starts with a quote, so it is a JSON string, a captured row's json.Marshal of this mode,
		// and NoReturnAssignOptions is a string type with no decoder of its own, so any JSON string decodes into it; no
		// witness sidecar names this rule.
		panic(decodeError)
	}
	return decoded
}
