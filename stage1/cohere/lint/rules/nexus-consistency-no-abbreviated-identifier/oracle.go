//go:build lintoracle

package main

import (
	"encoding/json"
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	"github.com/system-inc/cohere/internal/typescript_language/rules/nexus"
)

func oracleConsistencyNoAbbreviatedIdentifier(options any) rule.Bound {
	return bindOracle(nexus.ConsistencyNoAbbreviatedIdentifier, options)
}
func oracleConsistencyNoAbbreviatedIdentifierOptions(fields []string) any {
	var options nexus.ConsistencyNoAbbreviatedIdentifierOptions
	if len(fields) > 5 && fields[5] != "" && fields[5] != "null" {
		if decodeError := json.Unmarshal([]byte(fields[5]), &options); decodeError != nil {
			// Invariant: field 5 is JSON this package's tests wrote, and each key
			// ConsistencyNoAbbreviatedIdentifierOptions declares holds its type there: a captured row is json.Marshal
			// of this type, no witness sidecar names this rule, and the all rows' shared bag names none of its four
			// lists.
			panic(decodeError)
		}
	}
	return options
}
