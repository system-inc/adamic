//go:build lintoracle

package main

import (
	"encoding/json"
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	rules "github.com/system-inc/cohere/internal/typescript_language/rules/core"
)

func oracleNoUselessRename(options any) rule.Bound {
	return bindOracle(rules.NoUselessRename, options)
}
func oracleNoUselessRenameOptions(fields []string) any {
	settings := rules.DefaultNoUselessRenameSettings()
	if fields[5] != "" && fields[5] != "null" {
		if decodeError := json.Unmarshal([]byte(fields[5]), &settings); decodeError != nil {
			// Invariant: field 5 is JSON this package's tests wrote, and each key NoUselessRenameSettings declares
			// holds its type there: a captured row is json.Marshal of this type, the witness sidecar gives IgnoreImport
			// and IgnoreExport booleans, and the all rows' shared bag names none of its three.
			panic(decodeError)
		}
	}
	return settings
}
