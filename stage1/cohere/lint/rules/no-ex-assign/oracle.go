//go:build lintoracle

package main

import (
	"encoding/json"
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	rules "github.com/system-inc/cohere/internal/typescript_language/rules/core"
)

func oracleNoExAssign(options any) rule.Bound { return bindOracle(rules.NoExAssign, options) }

// Upstream has no options type and reads no options. Validate supplied JSON
// and return an explicit empty value so the harness never silently drops it.
func oracleNoExAssignOptions(fields []string) any {
	var options struct{}
	if fields[5] != "" {
		if err := json.Unmarshal([]byte(fields[5]), &options); err != nil {
			panic(err)
		}
	}
	return options
}
