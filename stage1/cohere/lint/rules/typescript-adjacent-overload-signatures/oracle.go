//go:build lintoracle

package main

import (
	"encoding/json"
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	rules "github.com/system-inc/cohere/internal/typescript_language/rules/typescript"
)

func oracleAdjacentOverloadSignatures(options any) rule.Bound {
	return bindOracle(rules.AdjacentOverloadSignatures, options)
}

// This upstream rule has an empty options schema and ignores options in Run.
// Decode supplied JSON rather than silently dropping the manifest field.
func oracleAdjacentOverloadSignaturesOptions(fields []string) any {
	var options struct{}
	if len(fields) > 5 && fields[5] != "" {
		if err := json.Unmarshal([]byte(fields[5]), &options); err != nil {
			panic(err)
		}
	}
	return options
}
