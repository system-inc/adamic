//go:build lintoracle

package main

import (
	"encoding/json"

	"github.com/system-inc/cohere/internal/typescript_language/rule"
	rules "github.com/system-inc/cohere/internal/typescript_language/rules/base"
)

func oracleBaseBoundaryNoGlobalContainer(options any) rule.Bound {
	return bindOracle(rules.BoundaryNoGlobalContainer, options)
}

func oracleBaseBoundaryNoGlobalContainerOptions(fields []string) any {
	if len(fields) <= 5 || fields[5] == "" || fields[5] == "null" {
		return nil
	}
	// Upstream declares schema [] and no options type. Decode supplied JSON
	// rather than dropping it; the upstream listener deliberately ignores it.
	var decoded json.RawMessage
	if decodeError := json.Unmarshal([]byte(fields[5]), &decoded); decodeError != nil {
		// Invariant: field 5 is JSON this package's tests wrote, a literal, a capture's json.Marshal of the options a
		// rule ran with, or a sidecar decoded before its row was built, and a json.RawMessage takes any JSON, so this
		// decode only proves the cell parses; no witness sidecar names this rule.
		panic(decodeError)
	}
	return decoded
}
