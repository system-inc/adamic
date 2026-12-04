//go:build lintoracle

package main

import (
	"encoding/json"
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	"github.com/system-inc/cohere/internal/typescript_language/rules/nexus"
)

func oracleNexusConsistencyNoLongLineComment(options any) rule.Bound {
	return bindOracle(nexus.ConsistencyNoLongLineComment, options)
}
func oracleNexusConsistencyNoLongLineCommentOptions(fields []string) any {
	var decoded nexus.ConsistencyNoLongLineCommentOptions
	if fields[5] != "" {
		if decodeError := json.Unmarshal([]byte(fields[5]), &decoded); decodeError != nil {
			// Invariant: field 5 is JSON this package's tests wrote, and each key ConsistencyNoLongLineCommentOptions
			// declares holds its type there: a captured row is json.Marshal of this type, the witness sidecar gives
			// maximumLineCount the number 2, and the all rows' shared bag does not name it.
			panic(decodeError)
		}
	}
	return decoded
}
