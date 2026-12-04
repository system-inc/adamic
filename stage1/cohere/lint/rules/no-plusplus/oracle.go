//go:build lintoracle

// Built only through the cohere overlay, so the upstream rule remains the oracle.
package main

import (
	"encoding/json"
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	rules "github.com/system-inc/cohere/internal/typescript_language/rules/core"
)

func oracleNoPlusplus(options any) rule.Bound { return bindOracle(rules.NoPlusplus, options) }

// oracleNoPlusplusOptions decodes field 5's captured options into the upstream type, and with none leaves the
// rule its defaults, as the shared oracle's decoder did before this rule moved.
func oracleNoPlusplusOptions(fields []string) any {
	if fields[5] == "" {
		return nil
	}
	var decoded rules.NoPlusplusOptions
	if err := json.Unmarshal([]byte(fields[5]), &decoded); err != nil {
		panic(err)
	}
	return decoded
}
