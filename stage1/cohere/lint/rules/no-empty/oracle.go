//go:build lintoracle

// Built only through the cohere overlay, so the upstream rule remains the oracle.
package main

import (
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	rules "github.com/system-inc/cohere/internal/typescript_language/rules/core"
)

func oracleNoEmpty(options any) rule.Bound { return bindOracle(rules.NoEmpty, options) }
func oracleNoEmptyOptions(fields []string) any {
	if len(fields) > 5 && fields[5] != "" && fields[5] != "null" {
		options := rules.NoEmptyOptions{AllowEmptyCatch: fields[4] == "true"}
		decodeOptionsCell(rules.NoEmpty.Name, fields, &options)
		return options
	}

	return rules.NoEmptyOptions{AllowEmptyCatch: fields[4] == "true"}
}
