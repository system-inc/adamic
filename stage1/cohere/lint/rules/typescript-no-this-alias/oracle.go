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
		if err := json.Unmarshal([]byte(fields[5]), &options); err != nil {
			panic(err)
		}
	}
	return options
}
