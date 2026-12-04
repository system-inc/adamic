//go:build lintoracle

package main

import (
	"encoding/json"
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	rules "github.com/system-inc/cohere/internal/typescript_language/rules/core"
)

func oracleMaxClassesPerFile(options any) rule.Bound {
	return bindOracle(rules.MaxClassesPerFile, options)
}

func oracleMaxClassesPerFileOptions(fields []string) any {
	decoded := rules.DefaultMaxClassesPerFileSettings()
	if len(fields) <= 5 || fields[5] == "" || fields[5] == "null" {
		return decoded
	}
	// All-rule rows can carry another rule's fields. Like the other adapters,
	// decode only our fields, retaining typed defaults rather than rejecting theirs.
	var object map[string]json.RawMessage
	if json.Unmarshal([]byte(fields[5]), &object) == nil {
		if decodeError := json.Unmarshal([]byte(fields[5]), &decoded); decodeError != nil {
			// Invariant: the cell is an object, and each key MaxClassesPerFileOptions declares holds its type there:
			// a captured row is json.Marshal of this type, no witness sidecar names this rule, and the all rows'
			// shared bag names neither maximum nor ignoreExpressions.
			panic(decodeError)
		}
		// Raw configuration calls this max; captured upstream settings call it Maximum.
		if raw, exists := object["max"]; exists {
			if decodeError := json.Unmarshal(raw, &decoded.Maximum); decodeError != nil {
				// Invariant: no row this package's tests write gives this rule a max key, since its captured rows
				// say Maximum and the all rows' shared bag has none, so a max that is not a number is never read.
				panic(decodeError)
			}
		}
		if decoded.Maximum != nil && *decoded.Maximum < 1 {
			// Invariant: a captured row's maximum came out of DecodeMaxClassesPerFileOptions, which refuses one
			// below 1, as upstream's schema does, and no other row gives this rule a maximum.
			panic("max-classes-per-file takes a maximum of at least 1")
		}
		return decoded
	}
	// Raw witness/configuration options use the upstream polymorphic decoder.
	options, decodeMaximumClassesPerFileOptionsError := rules.DecodeMaxClassesPerFileOptions([]byte(fields[5]))
	if decodeMaximumClassesPerFileOptionsError != nil {
		// Invariant: only a cell that is not an object reaches here, and no row gives this rule one: its captured
		// rows are json.Marshal of the options struct, no witness sidecar names it, and the all rows' bag is an object.
		panic(decodeMaximumClassesPerFileOptionsError)
	}
	return options
}
