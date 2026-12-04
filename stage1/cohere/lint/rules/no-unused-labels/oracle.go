//go:build lintoracle

package main

import (
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	rules "github.com/system-inc/cohere/internal/typescript_language/rules/core"
)

func oracleNoUnusedLabels(options any) rule.Bound     { return bindOracle(rules.NoUnusedLabels, options) }
func oracleNoUnusedLabelsOptions(fields []string) any { return nil }
