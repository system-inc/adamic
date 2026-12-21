package unit_key

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"maps"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/command/steward/closure"
	"github.com/system-inc/adamic/go/internal/compiler_census"
	"github.com/system-inc/adamic/go/internal/reads_lines"
)

// A scaffold probe, never landed: prints a unit's closure files and read files, each with a sha256 of its bytes.
func TestScaffoldProbeReadSet(test *testing.T) {
	packages := strings.Fields(os.Getenv("PROBE_PACKAGES"))
	if len(packages) == 0 {
		test.Skip("PROBE_PACKAGES unset")
	}
	root := os.Getenv("PROBE_ROOT")
	executors, _ := os.ReadFile(filepath.Join(root, reads_lines.ExecutorsPath))
	compilerMap, _ := os.ReadFile(filepath.Join(root, compiler_census.MapPath))
	keyer, openError := Open(root, closure.RunCommand, Policy{BaseExecutors: executors, CandidateExecutors: executors,
		BaseCompilerMap: compilerMap, CandidateCompilerMap: compilerMap})
	if openError != nil {
		test.Fatal(openError)
	}
	value := func(name string) string {
		data, readError := os.ReadFile(filepath.Join(root, name))
		if readError != nil {
			return "unread"
		}
		sum := sha256.Sum256(data)
		return hex.EncodeToString(sum[:8])
	}
	for _, importPath := range packages {
		directory, _ := keyer.directoryOf(importPath)
		held, closureError := keyer.closureOf(importPath)
		if closureError != nil {
			test.Fatal(closureError)
		}
		for _, name := range slices.Sorted(maps.Keys(held.files)) {
			fmt.Printf("PROBE %s closure %s %s\n", importPath, name, held.files[name])
		}
		var compilerFiles []string
		compilerClosures := map[string]*packageClosure{}
		for _, compiler := range keyer.compilerPackages(directory) {
			files, _ := keyer.checkoutFiles(compiler)
			compilerFiles = append(compilerFiles, files...)
			compilerClosures[compiler], _ = keyer.closureOf(compiler)
		}
		for _, way := range []bool{true, false} {
			closureFiles, _ := keyer.closureDirectoryFiles(held, way)
			readFiles, readNames, readError := keyer.readSetWithCompilers(directory, compilerFiles, closureFiles,
				compilerClosures, way)
			if readError != nil {
				test.Fatal(readError)
			}
			for _, name := range readFiles {
				fmt.Printf("PROBE %s reads-%v %s %s\n", importPath, way, name, value(name))
			}
			for _, name := range readNames {
				fmt.Printf("PROBE %s readname-%v %s\n", importPath, way, name)
			}
		}
	}
}
