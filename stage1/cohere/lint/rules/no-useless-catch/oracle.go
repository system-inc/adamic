//go:build lintoracle

package main

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/system-inc/cohere/internal/typescript_language/rule"
	rules "github.com/system-inc/cohere/internal/typescript_language/rules/core"
)

func oracleNoUselessCatch(options any) rule.Bound { return bindOracle(rules.NoUselessCatch, options) }

// Upstream declares no options type and ignores options. Decode supplied JSON
// without inventing fields or returning nil for a row that carries options.
func oracleNoUselessCatchOptions(fields []string) any {
	if len(fields) <= 5 || strings.TrimSpace(fields[5]) == "" {
		return nil
	}
	var options json.RawMessage
	if decodeError := json.Unmarshal([]byte(fields[5]), &options); decodeError != nil {
		// Invariant: field 5 is JSON this package's tests wrote, a literal, a capture's json.Marshal of the options
		// a rule ran with, or a sidecar decoded before its row was built, and a json.RawMessage takes any JSON, so
		// this decode only proves the cell parses; no witness sidecar names this rule.
		panic(fmt.Sprintf("no-useless-catch: options: %v", decodeError))
	}
	if string(options) == "null" {
		return struct{}{}
	}
	return options
}
