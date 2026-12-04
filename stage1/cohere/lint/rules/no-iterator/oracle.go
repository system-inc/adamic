//go:build lintoracle

package main

import (
	"encoding/json"
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	rules "github.com/system-inc/cohere/internal/typescript_language/rules/core"
)

func oracleNoIterator(options any) rule.Bound { return bindOracle(rules.NoIterator, options) }

// NoIterator defines no options type and ignores options upstream. Preserve any
// supplied JSON value rather than dropping it before the shared adapter guard.
func oracleNoIteratorOptions(fields []string) any {
	if len(fields) <= 5 || fields[5] == "" || fields[5] == "null" {
		return nil
	}
	var options any
	if err := json.Unmarshal([]byte(fields[5]), &options); err != nil {
		panic(err)
	}
	return options
}
