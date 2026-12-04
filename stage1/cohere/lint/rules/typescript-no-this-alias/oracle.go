//go:build lintoracle

package main

import (
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	rules "github.com/system-inc/cohere/internal/typescript_language/rules/typescript"
)

func oracleNoThisAlias(options any) rule.Bound { return bindOracle(rules.NoThisAlias, options) }
func oracleNoThisAliasOptions(fields []string) any {
	var options rules.NoThisAliasOptions
	if len(fields) > 5 && fields[5] != "" && fields[5] != "null" {
		decodeOptionsCell(rules.NoThisAlias.Name, fields, &options)
	}
	return options
}
