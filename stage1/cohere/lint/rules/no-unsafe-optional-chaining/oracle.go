//go:build lintoracle

package main

import (
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	rules "github.com/system-inc/cohere/internal/typescript_language/rules/core"
)

func oracleNoUnsafeOptionalChaining(options any) rule.Bound {
	return bindOracle(rules.NoUnsafeOptionalChaining, options)
}
func oracleNoUnsafeOptionalChainingOptions(fields []string) any {
	var options rules.NoUnsafeOptionalChainingOptions
	if len(fields) > 5 && fields[5] != "" {
		decodeOptionsCell(rules.NoUnsafeOptionalChaining.Name, fields, &options)
	}
	return options
}
