//go:build lintoracle

package main

import (
	"encoding/json"

	"github.com/system-inc/cohere/internal/typescript_language/rule"
	rules "github.com/system-inc/cohere/internal/typescript_language/rules/core"
)

func oracleNoScriptUrl(options any) rule.Bound { return bindOracle(rules.NoScriptUrl, options) }

// NoScriptUrl has no upstream option fields. Decode the complete JSON value anyway:
// supplied options must reach the unchanged upstream rule, not a nil adapter.
func oracleNoScriptUrlOptions(fields []string) any {
	if fields[5] == "" || fields[5] == "null" {
		return struct{}{}
	}
	var decoded json.RawMessage
	if decodeError := json.Unmarshal([]byte(fields[5]), &decoded); decodeError != nil {
		// Invariant: field 5 is JSON this package's tests wrote, a literal, a capture's json.Marshal of the options
		// a rule ran with, or a sidecar decoded before its row was built, and a json.RawMessage takes any JSON, so
		// this decode only proves the cell parses; this rule's one witness sidecar is {}.
		panic(decodeError)
	}
	if string(decoded) == "null" {
		return struct{}{}
	}
	return decoded
}
