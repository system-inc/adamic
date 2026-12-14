package build_floor

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The floor's tests judge fixtures: a checkout written into a temporary directory, Go sources the floor parses and
// never compiles, so a test file may call what it likes. Each test makes its own checkout, so the tests run in
// parallel and leave nothing behind for the next.

const (
	// floorModule is the module the fixtures' root go.mod names, and floorPackage the package of the unit they judge,
	// which sits in the directory a.
	floorModule  = "example.test/m"
	floorPackage = floorModule + "/a"

	// floorImports is the import block every fixture test file opens with.
	floorImports = `import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
)
`
)

// floorSource is the text of a's test file: the imports, each of moreImports as an import of its own, and TestFloor
// holding the statements, one to a line. A statement that a test reads the line of ends in a marker comment.
func floorSource(moreImports []string, statements ...string) string {
	var source strings.Builder
	source.WriteString("package a\n\n" + floorImports)
	for _, moreImport := range moreImports {
		fmt.Fprintf(&source, "import %q\n", moreImport)
	}
	source.WriteString("\nfunc TestFloor(test *testing.T) {\n")
	for _, statement := range statements {
		source.WriteString("\t" + statement + "\n")
	}
	source.WriteString("}\n")
	return source.String()
}

// floorTestSource is floorSource with no import beyond the usual ones.
func floorTestSource(statements ...string) string {
	return floorSource(nil, statements...)
}

// floorMarkedLine is the line of source that ends in the comment "// <marker>".
func floorMarkedLine(test *testing.T, source, marker string) int {
	test.Helper()
	for index, line := range strings.Split(source, "\n") {
		if strings.HasSuffix(line, "// "+marker) {
			return index + 1
		}
	}
	test.Fatalf("no line of the source is marked %s", marker)
	return 0
}

// floorFiles are the files of a fixture whose a/floor_test.go holds source: a's own, and more beside them.
func floorFiles(source string, more map[string]string) map[string]string {
	files := map[string]string{"a/a.go": "package a\n", "a/floor_test.go": source}
	maps.Copy(files, more)
	return files
}

// floorCheckout writes files, by their slash separated names, under a temporary root with a go.mod naming floorModule
// (a file of files named go.mod replaces it), and is the checkout of them all.
func floorCheckout(test *testing.T, files map[string]string) Checkout {
	test.Helper()
	root := test.TempDir()
	written := map[string]string{"go.mod": "module " + floorModule + "\n\ngo 1.27\n"}
	maps.Copy(written, files)
	for name, content := range written {
		floorWriteFile(test, root, name, content)
	}
	return Checkout{Root: root, Tracked: slices.Sorted(maps.Keys(written)), Value: floorValue(root)}
}

// floorWriteFile writes content to the file name, slash separated, under root, replacing what it held.
func floorWriteFile(test *testing.T, root, name, content string) {
	test.Helper()
	location := filepath.Join(root, filepath.FromSlash(name))
	if makeError := os.MkdirAll(filepath.Dir(location), 0o755); makeError != nil {
		test.Fatal(makeError)
	}
	if writeError := os.WriteFile(location, []byte(content), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
}

// floorValue is a checkout's Value: the hex sha256 of a file's content as it stands under root when asked.
func floorValue(root string) func(string) (string, error) {
	return func(relative string) (string, error) {
		content, readError := os.ReadFile(filepath.Join(root, filepath.FromSlash(relative)))
		if readError != nil {
			return "", readError
		}
		sum := sha256.Sum256(content)
		return hex.EncodeToString(sum[:]), nil
	}
}

// floorUnit is the test unit of package a: its closure is a's own two files and closure besides, and its key reads
// reads besides.
func floorUnit(closure []string, reads ...string) Unit {
	return Unit{
		Package:   floorPackage,
		Directory: "a",
		Module:    floorModule,
		Closure:   append([]string{"a/a.go", "a/floor_test.go"}, closure...),
		Reads:     reads,
	}
}

// floorBaseline is the baseline of a baseline file's content, failing the test when the file holds none.
func floorBaseline(test *testing.T, content string) Baseline {
	test.Helper()
	baseline, parseError := ParseBaseline([]byte(content))
	if parseError != nil {
		test.Fatal(parseError)
	}
	return baseline
}

// floorBaselineFile is the content of a baseline file holding the sites shadowed and the sites ruled.
func floorBaselineFile(test *testing.T, shadowed []siteName, ruled []ruledSite) string {
	test.Helper()
	content, marshalError := json.Marshal(struct {
		Sites []siteName  `json:"sites"`
		Ruled []ruledSite `json:"ruled"`
	}{Sites: shadowed, Ruled: ruled})
	if marshalError != nil {
		test.Fatal(marshalError)
	}
	return string(content)
}

// floorJudge is the verdict on unit of a fresh floor of files under a baseline that holds nothing.
func floorJudge(test *testing.T, files map[string]string, unit Unit) Verdict {
	test.Helper()
	return New(floorCheckout(test, files), floorBaseline(test, `{}`)).Judge(unit)
}

// floorSiteAt is the site a verdict names for the call on the marked line of a's test file, in TestFloor.
func floorSiteAt(test *testing.T, source, marker, call string) Site {
	test.Helper()
	return Site{
		Package:  floorPackage,
		File:     "a/floor_test.go",
		Line:     floorMarkedLine(test, source, marker),
		Function: "TestFloor",
		Call:     call,
	}
}

// A floorWideWant is one site a verdict keys wide in a's test file: the marker of its line, its call, its function when
// that isn't TestFloor (or outsideFunction when the site sits at package level, in none), and the parts its why must
// say.
type floorWideWant struct {
	marker          string
	call            string
	function        string
	outsideFunction bool
	whyParts        []string
}

// assertFloorWide compares every wide site of a verdict with wants, in order: all but the why and the call hash whole,
// the why by the parts it must say.
func assertFloorWide(test *testing.T, verdict Verdict, source string, wants ...floorWideWant) {
	test.Helper()
	if len(verdict.Wide) != len(wants) {
		test.Fatalf("%d wide sites, want %d: %v", len(verdict.Wide), len(wants), verdict.Wide)
	}
	for index, want := range wants {
		site := floorSiteAt(test, source, want.marker, want.call)
		if want.function != "" {
			site.Function = want.function
		}
		if want.outsideFunction {
			site.Function = ""
		}
		assertFloorSite(test, verdict.Wide[index], site, want.whyParts...)
	}
}

// assertFloorSite compares a site with want in every field but its why, which must say each of whyParts, and its call
// hash, which must be a sha256 in hex.
func assertFloorSite(test *testing.T, got, want Site, whyParts ...string) {
	test.Helper()
	if len(got.CallHash) != 64 {
		test.Errorf("site %s has a call hash of %d characters, want 64", got, len(got.CallHash))
	}
	for _, part := range whyParts {
		if !strings.Contains(got.Why, part) {
			test.Errorf("site %s: its why doesn't say %q", got, part)
		}
	}
	got.CallHash, got.Why = "", ""
	want.CallHash, want.Why = "", ""
	if got != want {
		test.Errorf("site %+v, want %+v", got, want)
	}
}

// assertFloorLists compares what a verdict holds beside its wide sites: how many it shadows, its flags and the files it
// read.
func assertFloorLists(test *testing.T, verdict Verdict, shadowed int, flags []FlagReading, read []string) {
	test.Helper()
	if len(verdict.Shadowed) != shadowed {
		test.Errorf("%d shadowed sites, want %d: %v", len(verdict.Shadowed), shadowed, verdict.Shadowed)
	}
	if !slices.Equal(verdict.Flags, flags) {
		test.Errorf("flags %+v, want %+v", verdict.Flags, flags)
	}
	if !slices.Equal(verdict.Read, read) {
		test.Errorf("read %v, want %v", verdict.Read, read)
	}
}
