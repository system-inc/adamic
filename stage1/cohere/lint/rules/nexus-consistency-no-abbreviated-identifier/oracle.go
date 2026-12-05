//go:build lintoracle

package main

import (
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	"github.com/system-inc/cohere/internal/typescript_language/rules/nexus"
)

func oracleConsistencyNoAbbreviatedIdentifier(options any) rule.Bound {
	return bindOracle(nexus.ConsistencyNoAbbreviatedIdentifier, options)
}
func oracleConsistencyNoAbbreviatedIdentifierOptions(fields []string) any {
	var options nexus.ConsistencyNoAbbreviatedIdentifierOptions
	if len(fields) > 5 && fields[5] != "" && fields[5] != "null" {
		decodeOptionsCell(nexus.ConsistencyNoAbbreviatedIdentifier.Name, fields, &options)
	}
	return options
}
