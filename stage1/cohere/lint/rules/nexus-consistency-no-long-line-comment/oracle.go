//go:build lintoracle

package main

import (
	"github.com/system-inc/cohere/internal/typescript_language/rule"
	"github.com/system-inc/cohere/internal/typescript_language/rules/nexus"
)

func oracleNexusConsistencyNoLongLineComment(options any) rule.Bound {
	return bindOracle(nexus.ConsistencyNoLongLineComment, options)
}
func oracleNexusConsistencyNoLongLineCommentOptions(fields []string) any {
	var decoded nexus.ConsistencyNoLongLineCommentOptions
	if fields[5] != "" {
		decodeOptionsCell(nexus.ConsistencyNoLongLineComment.Name, fields, &decoded)
	}
	return decoded
}
