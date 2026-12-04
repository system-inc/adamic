//go:build lintoracle

package main

import (
	"encoding/json"
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	"github.com/system-inc/cohere/internal/typescript_language/rules/nexus"
)

func oracleNexusNoStutteringName(options any) rule.Bound {
	return bindOracle(nexus.ConsistencyNoStutteringName, options)
}
func oracleNexusNoStutteringNameOptions(fields []string) any {
	var options nexus.ConsistencyNoStutteringNameOptions
	if len(fields) > 5 && fields[5] != "" && fields[5] != "null" {
		if decodeError := json.Unmarshal([]byte(fields[5]), &options); decodeError != nil {
			// Invariant: field 5 is JSON this package's tests wrote, and each key ConsistencyNoStutteringNameOptions
			// declares holds its type there: a captured row is json.Marshal of this type, no witness sidecar names this
			// rule, and the all rows' shared bag does not name genericNames.
			panic(decodeError)
		}
	}
	return options
}
