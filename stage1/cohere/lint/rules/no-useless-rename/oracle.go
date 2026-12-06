//go:build lintoracle

package main

import (
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	rules "github.com/system-inc/cohere/internal/typescript_language/rules/core"
)

func oracleNoUselessRename(options any) rule.Bound {
	return bindOracle(rules.NoUselessRename, options)
}
func oracleNoUselessRenameOptions(fields []string) any {
	settings := rules.DefaultNoUselessRenameSettings()
	if fields[5] != "" && fields[5] != "null" {
		decodeOptionsCell(rules.NoUselessRename.Name, fields, &settings)
	}
	return settings
}
