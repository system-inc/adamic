//go:build lintoracle

package main

import (
	"encoding/json"
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	rules "github.com/system-inc/cohere/internal/typescript_language/rules/core"
	"strings"
)

func oracleMaxNestedCallbacks(options any) rule.Bound {
	return bindOracle(rules.MaxNestedCallbacks, options)
}

func oracleMaxNestedCallbacksOptions(fields []string) any {
	if len(fields) < 6 || fields[5] == "" || fields[5] == "null" {
		return rules.DefaultMaxNestedCallbacksSettings()
	}
	raw := []byte(fields[5])
	// The shared all-rules rows carry a union of unrelated rule options.
	// Keep this rule's fields before invoking its strict production decoder.
	if len(fields) > 1 && fields[1] == "all" && strings.HasPrefix(fields[5], "{") {
		var union map[string]json.RawMessage
		if decodeError := json.Unmarshal(raw, &union); decodeError != nil {
			// Invariant: an all row's cell is the shared bag this package's tests write as an object literal, and
			// this branch is taken only when the cell starts with a brace.
			panic(decodeError)
		}
		own := map[string]json.RawMessage{}
		for key, value := range union {
			switch strings.ToLower(key) {
			case "maximum", "max", "checkconstructorcallcallbacks":
				own[key] = value
			}
		}
		var marshalError error
		raw, marshalError = json.Marshal(own)
		if marshalError != nil {
			// Invariant: own maps strings to json.RawMessage values cut from an object that just parsed, and
			// json.Marshal writes such a map back without fail.
			panic(marshalError)
		}
	}
	// Captured RunWithOptions rows serialize the already decoded Go struct.
	// Decode that wire shape back into the same upstream type.
	if strings.Contains(string(raw), `"Maximum"`) || strings.Contains(string(raw), `"CheckConstructorCallCallbacks"`) {
		options := rules.DefaultMaxNestedCallbacksSettings()
		if decodeError := json.Unmarshal(raw, &options); decodeError != nil {
			// Invariant: a cell naming Maximum or CheckConstructorCallCallbacks is a captured row, json.Marshal of
			// this same MaxNestedCallbacksOptions, so it decodes back into it.
			panic(decodeError)
		}
		return options
	}
	options, decodeMaximumNestedCallbacksOptionsError := rules.DecodeMaxNestedCallbacksOptions(raw)
	if decodeMaximumNestedCallbacksOptionsError != nil {
		// Invariant: what reaches the upstream decoder is an all row's bag cut to this rule's own keys, which the
		// shared bag never names, so it is {}, the object the decoder reads as its defaults; no witness sidecar
		// names this rule.
		panic(decodeMaximumNestedCallbacksOptionsError)
	}
	return options
}
