//go:build lintoracle

package main

import (
	"encoding/json"
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	rules "github.com/system-inc/cohere/internal/typescript_language/rules/core"
)

func oracleNoEmptyCharacterClass(options any) rule.Bound {
	return bindOracle(rules.NoEmptyCharacterClass, options)
}

// The upstream rule has no options type and never reads options. Decode supplied
// JSON instead of silently dropping it; retain a non-nil value for the guard.
func oracleNoEmptyCharacterClassOptions(fields []string) any {
	if len(fields) <= 5 || fields[5] == "" || fields[5] == "null" {
		return struct{}{}
	}
	var options json.RawMessage
	decodeOptionsCell(rules.NoEmptyCharacterClass.Name, fields, &options)
	return options
}
