//go:build lintoracle

// Built only through the cohere overlay, so the upstream rule remains the oracle.
package main

import (
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	rules "github.com/system-inc/cohere/internal/typescript_language/rules/core"
)

func oracleNoTemplateCurlyInString(options any) rule.Bound {
	return bindOracle(rules.NoTemplateCurlyInString, options)
}
func oracleNoTemplateCurlyInStringOptions(fields []string) any { return nil }
