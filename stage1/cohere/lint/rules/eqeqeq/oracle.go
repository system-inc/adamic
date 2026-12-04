//go:build lintoracle

// Built only through the cohere overlay, so the upstream rule remains the oracle.
package main

import (
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	rules "github.com/system-inc/cohere/internal/typescript_language/rules/core"
)

func oracleEqeqeq(options any) rule.Bound { return bindOracle(rules.Eqeqeq, options) }
func oracleEqeqeqOptions(fields []string) any {
	if len(fields) > 5 && fields[5] != "" && fields[5] != "null" {
		// Fields 2 and 3 seed Mode and Null, and any of the cell's own keys decode over them.
		options := rules.EqeqeqOptions{Mode: rules.EqeqeqMode(fields[2]), Null: rules.EqeqeqNullPolicy(fields[3])}
		decodeOptionsCell(rules.Eqeqeq.Name, fields, &options)
		return options
	}

	return rules.EqeqeqOptions{Mode: rules.EqeqeqMode(fields[2]), Null: rules.EqeqeqNullPolicy(fields[3])}
}
