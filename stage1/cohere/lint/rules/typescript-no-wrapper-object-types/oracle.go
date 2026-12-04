//go:build lintoracle

// Built only through the cohere overlay, so the upstream rule remains the oracle.
package main

import (
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	typescript "github.com/system-inc/cohere/internal/typescript_language/rules/typescript"
)

func oracleNoWrapperObjectTypes(options any) rule.Bound {
	return bindOracle(typescript.NoWrapperObjectTypes, options)
}
func oracleNoWrapperObjectTypesOptions(fields []string) any { return nil }
