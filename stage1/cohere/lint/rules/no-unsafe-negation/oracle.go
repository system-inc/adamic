//go:build lintoracle

package main

import (
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	rules "github.com/system-inc/cohere/internal/typescript_language/rules/core"
)

func oracleNoUnsafeNegation(options any) rule.Bound {
	return bindOracle(rules.NoUnsafeNegation, options)
}
func oracleNoUnsafeNegationOptions(fields []string) any {
	var options rules.NoUnsafeNegationOptions
	if len(fields) > 5 && fields[5] != "" {
		decodeOptionsCell(rules.NoUnsafeNegation.Name, fields, &options)
	}
	return options
}
