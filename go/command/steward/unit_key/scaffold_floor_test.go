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

// A scaffold, never landed: every unit's floor verdict, each wide site and each shadowed one with its call hash.
func TestScaffoldFloorSites(test *testing.T) {
	root := os.Getenv("FLOOR_ROOT")
	if root == "" {
		test.Skip("FLOOR_ROOT unset")
	}
	executors, _ := os.ReadFile(filepath.Join(root, reads_lines.ExecutorsPath))
	compilerMap, _ := os.ReadFile(filepath.Join(root, compiler_census.MapPath))
	keyer, openError := Open(root, closure.RunCommand, Policy{BaseExecutors: executors, CandidateExecutors: executors,
		BaseCompilerMap: compilerMap, CandidateCompilerMap: compilerMap})
	if openError != nil {
		test.Fatal(openError)
	}
	for _, importPath := range keyer.Packages() {
		unit := Unit{Package: importPath}
		directory, _ := keyer.directoryOf(importPath)
		held, closureError := keyer.closureOf(importPath)
		if closureError != nil {
			test.Fatal(closureError)
		}
		reached := append([]*listedPackage(nil), held.packages...)
		var compilerFiles []string
		compilerClosures := map[string]*packageClosure{}
		for _, compiler := range keyer.compilerPackages(directory) {
			files, _ := keyer.checkoutFiles(compiler)
			compilerFiles = append(compilerFiles, files...)
			compilerClosure, _ := keyer.closureOf(compiler)
			compilerClosures[compiler] = compilerClosure
			reached = append(reached, compilerClosure.packages...)
		}
		closureFiles, _ := keyer.closureDirectoryFiles(held, true)
		readFiles, _, _, readSetError := keyer.readSetWithCompilers(directory, compilerFiles, closureFiles,
			compilerClosures, true)
		if readSetError != nil {
			test.Fatal(readSetError)
		}
		reading, sitesError := keyer.buildSites(unit, directory, readFiles, reached)
		if sitesError != nil {
			test.Fatal(sitesError)
		}
		for _, site := range reading.verdict.Wide {
			fmt.Printf("FLOOR wide\t%s\t%s\t%s\t%s\t%s\n", importPath, site.Package, site.Function, site.CallHash, site)
		}
		for _, site := range reading.verdict.Shadowed {
			if site.Call != "build_cache.Inputs.Files" {
				continue
			}
			fmt.Printf("FLOOR shadowed\t%s\t%s\t%s\t%s\t%s\n", importPath, site.Package, site.Function, site.CallHash, site)
		}
	}
}
