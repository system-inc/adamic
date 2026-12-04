//go:build lintoracle

package main

import (
	"encoding/json"
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	"github.com/system-inc/cohere/internal/typescript_language/rules/nexus"
)

func oracleNexusConsistencyNoAmbiguousIdentifier(options any) rule.Bound {
	return bindOracle(nexus.ConsistencyNoAmbiguousIdentifier, options)
}

func oracleNexusConsistencyNoAmbiguousIdentifierOptions(fields []string) any {
	if len(fields) < 6 || fields[5] == "" {
		return nil
	}
	// Upstream defines no options type and ignores options. Preserve the decoded
	// payload, including unknown fields, rather than silently discarding it.
	var options json.RawMessage
	if decodeError := json.Unmarshal([]byte(fields[5]), &options); decodeError != nil {
		// Invariant: field 5 is JSON this package's tests wrote, a literal, a capture's json.Marshal of the options
		// a rule ran with, or a sidecar decoded before its row was built, and a json.RawMessage takes any JSON, so
		// this decode only proves the cell parses; this rule's one witness sidecar is {}.
		panic(decodeError)
	}
	// A null cell carries no options, so the rule runs unconfigured.
	if string(options) == "null" {
		return nil
	}
	return options
}
