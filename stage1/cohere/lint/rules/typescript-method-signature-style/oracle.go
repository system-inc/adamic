//go:build lintoracle

// Built only through the cohere overlay, so the upstream rule remains the oracle.
package main

import (
	"encoding/json"
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	"github.com/system-inc/cohere/internal/typescript_language/rules/typescript"
)

func oracleMethodSignatureStyle(options any) rule.Bound {
	return bindOracle(typescript.MethodSignatureStyle, options)
}

// oracleMethodSignatureStyleOptions decodes field 5's captured options into the upstream type, and with none leaves the
// rule its defaults, as the shared oracle's decoder did before this rule moved.
func oracleMethodSignatureStyleOptions(fields []string) any {
	if fields[5] == "" {
		return nil
	}
	var decoded typescript.MethodSignatureStyleOptions
	if decodeError := json.Unmarshal([]byte(fields[5]), &decoded); decodeError != nil {
		// Invariant: field 5 is JSON this package's tests wrote, and each key MethodSignatureStyleOptions declares
		// holds its type there: a captured row is json.Marshal of this type, the generated row gives Style the string
		// "method", and the all rows' shared bag does not name it.
		panic(decodeError)
	}
	return decoded
}
