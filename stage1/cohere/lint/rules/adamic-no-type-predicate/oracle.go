//go:build lintoracle

// Built only through the cohere overlay, so the upstream rule remains the oracle.
package main

import (
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	adamic "github.com/system-inc/cohere/internal/typescript_language/rules/adamic"
)

func oracleNoTypePredicate(options any) rule.Bound {
	return bindOracle(adamic.NoTypePredicate, options)
}
func oracleNoTypePredicateOptions(fields []string) any { return nil }
