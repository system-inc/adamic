//go:build lintoracle

// Built through the cohere overlay, with the pinned Go rule unchanged.
package main

import (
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
	decodeOptionsCell(rules.NoAssignmentInCondition.Name, fields, &options)
	return options
}
