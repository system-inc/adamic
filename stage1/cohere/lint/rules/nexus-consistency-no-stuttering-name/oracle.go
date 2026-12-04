//go:build lintoracle

package main

import (
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	"github.com/system-inc/cohere/internal/typescript_language/rules/nexus"
)

func oracleNexusNoStutteringName(options any) rule.Bound {
	return bindOracle(nexus.ConsistencyNoStutteringName, options)
}
func oracleNexusNoStutteringNameOptions(fields []string) any {
	var options nexus.ConsistencyNoStutteringNameOptions
	if len(fields) > 5 && fields[5] != "" && fields[5] != "null" {
		decodeOptionsCell(nexus.ConsistencyNoStutteringName.Name, fields, &options)
	}
	return options
}
