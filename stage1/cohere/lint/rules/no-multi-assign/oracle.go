//go:build lintoracle

package main

import (
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	rules "github.com/system-inc/cohere/internal/typescript_language/rules/core"
)

func oracleNoMultiAssign(options any) rule.Bound { return bindOracle(rules.NoMultiAssign, options) }

// All-rule rows also carry options belonging to other rules. Decode the fields
// this rule owns into its upstream type, as the unified adapters do.
func oracleNoMultiAssignOptions(fields []string) any {
	var options rules.NoMultiAssignOptions
	if len(fields) > 5 && fields[5] != "" && fields[5] != "null" {
		decodeOptionsCell(rules.NoMultiAssign.Name, fields, &options)
	}
	return options
}
