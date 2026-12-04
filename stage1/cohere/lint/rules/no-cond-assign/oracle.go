//go:build lintoracle

// Built through the cohere overlay, with the pinned Go rule unchanged.
package main

import (
	"encoding/json"
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	rules "github.com/system-inc/cohere/internal/typescript_language/rules/core"
)

func oracleNoAssignmentInCondition(options any) rule.Bound {
	return bindOracle(rules.NoAssignmentInCondition, options)
}
func oracleNoAssignmentInConditionOptions(fields []string) any {
	if fields[5] == "" || fields[5][0] != '"' {
		return nil
	}
	var options rules.NoAssignmentInConditionOptions
	if decodeError := json.Unmarshal([]byte(fields[5]), &options); decodeError != nil {
		// Invariant: the cell starts with a quote, so it is a JSON string, as both witness sidecars ("always" and the
		// misspelled "alwyas") are, and NoAssignmentInConditionOptions is a string type with no decoder of its own, so
		// any JSON string decodes into it.
		panic(decodeError)
	}
	return options
}
