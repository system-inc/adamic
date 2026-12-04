//go:build lintoracle

// Built only through the cohere overlay, so the upstream rule remains the oracle.
package main

import (
	"encoding/json"
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	typescript "github.com/system-inc/cohere/internal/typescript_language/rules/typescript"
)

func oraclePreferLiteralEnumMember(options any) rule.Bound {
	return bindOracle(typescript.PreferLiteralEnumMember, options)
}

// oraclePreferLiteralEnumMemberOptions decodes field 5's captured options into the upstream type, and with none leaves
// the rule its defaults, as the shared oracle's decoder did before this rule moved.
func oraclePreferLiteralEnumMemberOptions(fields []string) any {
	if fields[5] == "" {
		return nil
	}
	var decoded typescript.PreferLiteralEnumMemberOptions
	if err := json.Unmarshal([]byte(fields[5]), &decoded); err != nil {
		panic(err)
	}
	return decoded
}
