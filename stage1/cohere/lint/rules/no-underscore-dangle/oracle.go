//go:build lintoracle

package main

import (
	"encoding/json"
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	rules "github.com/system-inc/cohere/internal/typescript_language/rules/core"
)

func oracleNoUnderscoreDangle(options any) rule.Bound {
	return bindOracle(rules.NoUnderscoreDangle, options)
}
func oracleNoUnderscoreDangleOptions(fields []string) any {
	var options rules.NoUnderscoreDangleOptions
	if len(fields) > 5 && fields[5] != "" {
		if err := json.Unmarshal([]byte(fields[5]), &options); err != nil {
			panic(err)
		}
	}
	return options
}
