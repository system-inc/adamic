//go:build lintoracle

// Built only through the cohere overlay, so the upstream rule remains the oracle.
package main

import (
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	rules "github.com/system-inc/cohere/internal/typescript_language/rules/core"
)

func oracleNoEmptyStaticBlock(options any) rule.Bound {
	return bindOracle(rules.NoEmptyStaticBlock, options)
}

// Upstream has no configurable options or options type. Decode its empty object
// explicitly so an options-bearing row cannot reach a nil adapter result.
func oracleNoEmptyStaticBlockOptions(fields []string) any {
	var decoded struct{}
	if len(fields) > 5 && fields[5] != "" {
		decodeOptionsCell(rules.NoEmptyStaticBlock.Name, fields, &decoded)
	}
	return decoded
}
