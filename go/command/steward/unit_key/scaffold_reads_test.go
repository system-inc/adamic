package unit_key

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/go/command/steward/closure"
	"github.com/system-inc/adamic/go/internal/compiler_census"
	"github.com/system-inc/adamic/go/internal/reads_lines"
)

// A scaffold, never landed: the files a unit's key reads by content, one READ line each.
func TestScaffoldUnitReads(test *testing.T) {
	root, importPath := os.Getenv("READS_ROOT"), os.Getenv("READS_PACKAGE")
	if root == "" || importPath == "" {
		test.Skip("READS_ROOT or READS_PACKAGE unset")
	}
	executors, _ := os.ReadFile(filepath.Join(root, reads_lines.ExecutorsPath))
	compilerMap, _ := os.ReadFile(filepath.Join(root, compiler_census.MapPath))
	keyer, openError := Open(root, closure.RunCommand, Policy{BaseExecutors: executors, CandidateExecutors: executors,
		BaseCompilerMap: compilerMap, CandidateCompilerMap: compilerMap})
	if openError != nil {
		test.Fatal(openError)
	}
	directory, _ := keyer.directoryOf(importPath)
	held, closureError := keyer.closureOf(importPath)
	if closureError != nil {
		test.Fatal(closureError)
	}
	var compilerFiles []string
	compilerClosures := map[string]*packageClosure{}
	for _, compiler := range keyer.compilerPackages(directory) {
		files, _ := keyer.checkoutFiles(compiler)
		compilerFiles = append(compilerFiles, files...)
		compilerClosures[compiler], _ = keyer.closureOf(compiler)
	}
	closureFiles, _ := keyer.closureDirectoryFiles(held, true)
	readFiles, _, _, readSetError := keyer.readSetWithCompilers(directory, compilerFiles, closureFiles, compilerClosures,
		true)
	if readSetError != nil {
		test.Fatal(readSetError)
	}
	for _, file := range readFiles {
		fmt.Println("READ", file)
	}
}
