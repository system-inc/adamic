//go:build lintoracle

package main

import (
	"encoding/json"
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	rules "github.com/system-inc/cohere/internal/typescript_language/rules/core"
)

func oraclePreferDestructuring(options any) rule.Bound {
	return bindOracle(rules.PreferDestructuring, options)
}

// Captures carry the shipped decoder's typed result, not its raw schema tuple.
func oraclePreferDestructuringOptions(fields []string) any {
	enabled := true
	decoded := rules.PreferDestructuringOptions{
		VariableDeclarator:   rules.PreferDestructuringKindOptions{Array: &enabled, Object: &enabled},
		AssignmentExpression: rules.PreferDestructuringKindOptions{Array: &enabled, Object: &enabled},
	}
	if fields[5] != "" && fields[5] != "null" {
		decoded = rules.PreferDestructuringOptions{}
		if decodeError := json.Unmarshal([]byte(fields[5]), &decoded); decodeError != nil {
			// Invariant: field 5 is JSON this package's tests wrote, and each key PreferDestructuringOptions declares
			// holds its type there: a captured row is json.Marshal of this type, the witness sidecar is one too, and
			// the all rows' shared bag names none of its three.
			panic(decodeError)
		}
	}
	return decoded
}
