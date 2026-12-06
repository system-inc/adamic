//go:build lintoracle

package main

import (
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	rules "github.com/system-inc/cohere/internal/typescript_language/rules/nexus"
)

func oracleNexusConsistencyNoSingleLineJsdoc(options any) rule.Bound {
	return bindOracle(rules.ConsistencyNoSingleLineJsDoc, options)
}

// Upstream declares no options type and ignores options. Decode supplied JSON explicitly;
// returning the decoded value preserves that contract without dropping a captured options row.
func oracleNexusConsistencyNoSingleLineJsdocOptions(fields []string) any {
	decoded := any(struct{}{})
	if fields[5] != "" {
		decodeOptionsCell(rules.ConsistencyNoSingleLineJsDoc.Name, fields, &decoded)
	}
	return decoded
}
