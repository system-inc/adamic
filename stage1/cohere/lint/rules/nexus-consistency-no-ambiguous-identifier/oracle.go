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
	if len(fields) < 6 || fields[5] == "" || fields[5] == "null" {
		return nil
	}
	// Upstream defines no options type and ignores options. Preserve the decoded
	// payload, including unknown fields, rather than silently discarding it.
	var options json.RawMessage
	decodeOptionsCell(nexus.ConsistencyNoAmbiguousIdentifier.Name, fields, &options)
	return options
}
