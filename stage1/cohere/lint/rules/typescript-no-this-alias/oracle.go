//go:build lintoracle

package main

import (
	"encoding/json"
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	rules "github.com/system-inc/cohere/internal/typescript_language/rules/typescript"
)

func oracleNoThisAlias(options any) rule.Bound { return bindOracle(rules.NoThisAlias, options) }
func oracleNoThisAliasOptions(fields []string) any {
	var options rules.NoThisAliasOptions
	if len(fields) > 5 && fields[5] != "" && fields[5] != "null" {
		if decodeError := json.Unmarshal([]byte(fields[5]), &options); decodeError != nil {
			// Invariant: field 5 is JSON this package's tests wrote, and each key NoThisAliasOptions declares holds its
			// type there: a captured row is json.Marshal of this type, no witness sidecar names this rule, and the all
			// rows' shared bag names neither of its two.
			panic(decodeError)
		}
	}
	return options
}
