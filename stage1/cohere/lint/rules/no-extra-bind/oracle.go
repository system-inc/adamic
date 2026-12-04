//go:build lintoracle

package main

import (
	"encoding/json"
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	rules "github.com/system-inc/cohere/internal/typescript_language/rules/core"
)

func oracleNoExtraBind(options any) rule.Bound { return bindOracle(rules.NoExtraBind, options) }

// The upstream rule has an empty options schema and ignores options.
func oracleNoExtraBindOptions(fields []string) any {
	if len(fields) > 5 && fields[5] != "" && fields[5] != "null" {
		var options map[string]json.RawMessage
		if decodeError := json.Unmarshal([]byte(fields[5]), &options); decodeError != nil {
			// Invariant: field 5 is JSON this package's tests wrote, and for this rule it is an object, the one shape a
			// map decodes: the rule takes rule.NoOptions, which a capture marshals as {}, no witness sidecar names it,
			// and the all rows' shared bag is an object.
			panic(decodeError)
		}
		return options
	}
	return nil
}
