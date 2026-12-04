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
		if err := json.Unmarshal([]byte(fields[5]), &settings); err != nil {
			panic(err)
		}
	}
	return settings
}
