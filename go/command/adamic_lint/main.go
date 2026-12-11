// adamic_lint runs adamic's own static analysis rules as a vet tool: go vet -vettool=$(which adamic_lint) ./...
package main

import (
	"golang.org/x/tools/go/analysis/unitchecker"

	"github.com/system-inc/adamic/go/internal/adamic_lint/parallel"
	"github.com/system-inc/adamic/go/internal/adamic_lint/repo_walk"
	"github.com/system-inc/adamic/go/internal/adamic_lint/wait_delay"
)

func main() {
	unitchecker.Main(wait_delay.Analyzer, repo_walk.Analyzer, parallel.Analyzer)
}
