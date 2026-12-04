//go:build lintoracle

package main

import (
	"encoding/json"

	"github.com/system-inc/cohere/internal/typescript_language/rule"
	"github.com/system-inc/cohere/internal/typescript_language/rules/typescript"
)

func oracleInitDeclarations(options any) rule.Bound {
	return bindOracle(typescript.InitDeclarations, options)
}

// Captured rows carry the decoded upstream struct, including its deliberately inert zero mode.
func oracleInitDeclarationsOptions(fields []string) any {
	if fields[5] == "" || fields[5] == "null" {
		return nil
	}
	decoded := typescript.DefaultInitDeclarationsSettings()
	if decodeError := json.Unmarshal([]byte(fields[5]), &decoded); decodeError != nil {
		// Invariant: field 5 is JSON this package's tests wrote, and each key InitDeclarationsOptions declares holds
		// its type there: a captured row is json.Marshal of this type, the three witness sidecars give Mode a string
		// and IgnoreForLoopInit a boolean, and the all rows' shared bag names neither.
		panic(decodeError)
	}
	return decoded
}
