//go:build lintoracle

// Built only through the cohere overlay, so the upstream rule remains the oracle.
package main

import (
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	rules "github.com/system-inc/cohere/internal/typescript_language/rules/core"
)

func oracleNoEmptyPattern(options any) rule.Bound { return bindOracle(rules.NoEmptyPattern, options) }

func oracleNoEmptyPatternOptions(fields []string) any {
	var options rules.NoEmptyPatternOptions
	if len(fields) > 5 && fields[5] != "" && fields[5] != "null" {
		decodeOptionsCell(rules.NoEmptyPattern.Name, fields, &options)
	}
	return options
}
