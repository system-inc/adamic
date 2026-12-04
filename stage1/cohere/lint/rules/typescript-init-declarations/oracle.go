//go:build lintoracle

package main

import (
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
	decodeOptionsCell(typescript.InitDeclarations.Name, fields, &decoded)
	return decoded
}
