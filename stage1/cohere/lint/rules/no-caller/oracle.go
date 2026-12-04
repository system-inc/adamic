//go:build lintoracle

package main

import (
	"encoding/json"

	"github.com/system-inc/cohere/internal/typescript_language/rule"
	rules "github.com/system-inc/cohere/internal/typescript_language/rules/core"
)

func oracleNoCaller(options any) rule.Bound { return bindOracle(rules.NoCaller, options) }

// NoCaller defines no options struct and ignores its any argument. Decode captured
// JSON nevertheless so an explicit options row never silently drops its payload.
func oracleNoCallerOptions(fields []string) any {
	if len(fields) <= 5 || fields[5] == "" || fields[5] == "null" {
		return nil
	}
	var decoded json.RawMessage
	decodeOptionsCell(rules.NoCaller.Name, fields, &decoded)
	return decoded
}
