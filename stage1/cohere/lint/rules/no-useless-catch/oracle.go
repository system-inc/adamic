//go:build lintoracle

package main

import (
	"encoding/json"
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
	if fields[5] == "null" {
		return struct{}{}
	}
	var options json.RawMessage
	decodeOptionsCell(rules.NoUselessCatch.Name, fields, &options)
	return options
}
