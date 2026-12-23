package setup

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/toolchain"

	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
)

// sandboxed_products settles only the product tests its find pass didn't pass: before any wave, one go test -json runs
// every product test of the packages under ADAMIC_BUILD_CACHE=find, and a test whose products are all in place passes
// there and never runs again. A warm settle with nothing moved ran all 740 product tests to find each product already
// there (232 s, J-7404rmh). The test sources the script in a temporary tree beside a stand-in go that answers the find
// pass with JSON events from a fixture, each test passing with a find hit logged (build_cache's hit marker), passing
// with none, passing with a miss logged, missing (its output carries build_cache's miss marker) or failing another
// way, lists from the same fixture, and writes down each wave's run with the ADAMIC_BUILD_CACHE it saw. app is named,
// compiler-dependencies.json lists lib under it, app's TestProduct_App waits on lib's TestProduct_Lib, and
// TestProduct_AppLate waits on TestProduct_App.
//
// Held: a test the pass passed with a hit and no miss never runs; a miss runs, and so does any other failure, a pass
// with no hit and a pass that logged a miss (fail closed); a test that waits,
// however far, on one that runs runs too, while a wait on a passed test needs nothing run; a pass with no events or a
// build failure settles everything, saying so; a caller's ADAMIC_BUILD_CACHE other than unset runs no pass, and a
// caller's find is refused before anything runs; find reaches the pass's own go test alone, never a wave's or the
// caller's shell after the settle; and a cold settle, where neither the cache nor the output directory holds a key's
// entry at its top or in its local directory, runs no pass and settles everything, saying so, while a product in either
// place, at either depth, runs it. Each case but the cold ones lays one product in the cache's local directory.
//
// Mutants: every listed test taken for found (the reader's found test made `if True:`, red on the miss); a test that
// failed without the marker taken for found (the found test made true for any `outcome == 'fail'` without the marker,
// red on the other failure); the closure over waits dropped (its `if needs[test] & settling:` made `if False:`, red on
// the miss and the other failure: app's later tests never run); find exported in the settle's own shell
// (`export ADAMIC_BUILD_CACHE=find` before the pass, red on every case that settles: the waves refuse it, and the shell
// after holds it); a pass with no hit taken for found (the found test's `hits.get((package, test), 0) > 0 and ` taken
// out, red on the pass with no hit); every settle taken for cold (sandboxed_products'
// `elif ! sandboxedJobHoldsProducts` made `elif true`, red on every case the pass runs in); no settle taken for cold
// (made `elif false`, red on each cold case); the cache's top unread (sandboxedJobHoldsProducts'
// `"$root" "$root/local"` made `"$root/local"`, red on the product at the cache's top); the output directory unread
// (its `${ADAMIC_BUILD_OUTPUT_DIR:+...}` taken out, red on the product in the output directory alone). The pass's own
// `ADAMIC_BUILD_CACHE=find go test` runs in a command substitution, a subshell, so even an export there would end with
// it.
func TestSandboxedProductsSettlesOnlyWhatTheFindPassDidntPass(test *testing.T) {
	test.Parallel()
	script, absolutePathError := filepath.Abs("sandboxed-job.sh")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	allFour := []string{
		"lib ^(TestProduct_Lib|TestProduct_LibToo)$ unset",
		"app ^(TestProduct_App)$ unset",
		"app ^(TestProduct_AppLate)$ unset",
	}
	// The settle's build cache is the preamble's own, adamic-build in the job's `TMPDIR`, which the test puts at tmp in
	// its directory; a product's place is named by its key.
	cache, key := filepath.Join("tmp", "adamic-build"), strings.Repeat("ab", 32)
	coldSaid := "no find pass, since no place the settle reads holds a product"
	for _, testCase := range []struct {
		name string
		// outcomes are each test's answer to the find pass by name, pass when unnamed; find is the pass's whole
		// answer, "" for the outcomes, none for no events and broken for a build failure; cache is the caller's
		// ADAMIC_BUILD_CACHE, unset when empty.
		outcomes map[string]string
		find     string
		cache    string
		runs     []string
		settled  bool
		said     []string
		// passed is whether the find pass ran.
		passed bool
		// laid are the entries made before the settle, each a path under the test's directory, a file when it ends in
		// .json or .reads and a directory otherwise; nil lays one product in the cache's local directory. output is
		// ADAMIC_BUILD_OUTPUT_DIR under the test's directory, unset when empty.
		laid   []string
		output string
	}{
		{
			name:    "everything found runs nothing",
			runs:    nil,
			settled: true,
			said: []string{
				"4 found, 0 missing, 0 failed otherwise, 0 skipped",
				"products settled for 2 packages in 0 waves, 0 product tests, 4 found in place",
			},
			passed: true,
		},
		{
			name:     "a miss runs, and so does what waits on it",
			outcomes: map[string]string{"TestProduct_Lib": "missing"},
			runs: []string{
				"lib ^(TestProduct_Lib)$ unset",
				"app ^(TestProduct_App)$ unset",
				"app ^(TestProduct_AppLate)$ unset",
			},
			settled: true,
			said: []string{
				"3 found, 1 missing, 0 failed otherwise, 0 skipped",
				"products settled for 2 packages in 3 waves, 3 product tests, 1 found in place",
			},
			passed: true,
		},
		{
			name:     "a failure other than a miss runs too",
			outcomes: map[string]string{"TestProduct_App": "failed"},
			runs:     []string{"app ^(TestProduct_App)$ unset", "app ^(TestProduct_AppLate)$ unset"},
			settled:  true,
			said: []string{
				"3 found, 0 missing, 1 failed otherwise, 0 skipped",
				"products settled for 2 packages in 2 waves, 2 product tests, 2 found in place",
			},
			passed: true,
		},
		{
			name:     "a wait on a found test needs nothing run",
			outcomes: map[string]string{"TestProduct_AppLate": "missing"},
			runs:     []string{"app ^(TestProduct_AppLate)$ unset"},
			settled:  true,
			said:     []string{"products settled for 2 packages in 1 waves, 1 product tests, 3 found in place"},
			passed:   true,
		},
		{
			name:     "a pass with no hit runs",
			outcomes: map[string]string{"TestProduct_LibToo": "nohit"},
			runs:     []string{"lib ^(TestProduct_LibToo)$ unset"},
			settled:  true,
			said: []string{
				"3 found, 0 missing, 0 failed otherwise, 0 skipped, 1 passed with no hit",
				"products settled for 2 packages in 1 waves, 1 product tests, 3 found in place",
			},
			passed: true,
		},
		{
			name:     "a pass that logged a miss runs",
			outcomes: map[string]string{"TestProduct_LibToo": "passmissed"},
			runs:     []string{"lib ^(TestProduct_LibToo)$ unset"},
			settled:  true,
			said:     []string{"products settled for 2 packages in 1 waves, 1 product tests, 3 found in place"},
			passed:   true,
		},
		{
			name:    "no events settle everything",
			find:    "none",
			runs:    allFour,
			settled: true,
			said: []string{
				"can't be trusted whole (go test -json gave no events), so every product test settles",
				"products settled for 2 packages in 3 waves, 4 product tests\n",
			},
			passed: true,
		},
		{
			name:    "a build failure settles everything",
			find:    "broken",
			runs:    allFour,
			settled: true,
			said: []string{
				"didn't build), so every product test settles",
				"products settled for 2 packages in 3 waves, 4 product tests\n",
			},
			passed: true,
		},
		{
			name:  "a caller's cache mode runs no pass",
			cache: "off",
			runs: []string{
				"lib ^(TestProduct_Lib|TestProduct_LibToo)$ off",
				"app ^(TestProduct_App)$ off",
				"app ^(TestProduct_AppLate)$ off",
			},
			settled: true,
			said: []string{
				"no find pass under ADAMIC_BUILD_CACHE=off, so every product test settles",
				"products settled for 2 packages in 3 waves, 4 product tests\n",
			},
		},
		{
			name:    "a cold cache runs no pass and settles everything",
			laid:    []string{},
			runs:    allFour,
			settled: true,
			said:    []string{coldSaid, "products settled for 2 packages in 3 waves, 4 product tests\n"},
		},
		{
			name: "a cache holding no key's entry is cold",
			laid: []string{
				filepath.Join(cache, "local", key+".json"),
				filepath.Join(cache, key+".reads"),
				filepath.Join(cache, "local", "pending"),
				filepath.Join(cache, "local", key[:63]),
			},
			runs:    allFour,
			settled: true,
			said:    []string{coldSaid, "products settled for 2 packages in 3 waves, 4 product tests\n"},
		},
		{
			name:    "an output directory that isn't there, over an empty cache, is cold",
			laid:    []string{},
			output:  "output",
			runs:    allFour,
			settled: true,
			said:    []string{coldSaid, "products settled for 2 packages in 3 waves, 4 product tests\n"},
		},
		{
			name:    "a product at the cache's top runs the pass",
			laid:    []string{filepath.Join(cache, key)},
			settled: true,
			said:    []string{"products settled for 2 packages in 0 waves, 0 product tests, 4 found in place"},
			passed:  true,
		},
		{
			name:    "a product in the output directory alone runs the pass",
			laid:    []string{filepath.Join("output", "local", key)},
			output:  "output",
			settled: true,
			said:    []string{"products settled for 2 packages in 0 waves, 0 product tests, 4 found in place"},
			passed:  true,
		},
		{
			name:  "a caller's find is refused",
			cache: "find",
			said:  []string{"ADAMIC_BUILD_CACHE=find is the settle's own find pass, never a caller's"},
		},
	} {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			directory := test.TempDir()
			tree, bin := filepath.Join(directory, "tree"), filepath.Join(directory, "bin")
			for _, made := range []string{
				filepath.Join(tree, "go", "command", "steward", "policy"),
				filepath.Join(tree, "app"),
				filepath.Join(tree, "lib"),
				bin,
			} {
				if createDirectoryError := os.MkdirAll(made, 0o755); createDirectoryError != nil {
					test.Fatal(createDirectoryError)
				}
			}
			orderData, encodeError := json.Marshal(map[string]any{"version": 1, "waits": map[string][]string{
				"app TestProduct_App":     {"lib TestProduct_Lib"},
				"app TestProduct_AppLate": {"app TestProduct_App"},
			}})
			if encodeError != nil {
				test.Fatal(encodeError)
			}
			fixture := ""
			for _, each := range []string{
				"lib TestProduct_Lib",
				"lib TestProduct_LibToo",
				"app TestProduct_App",
				"app TestProduct_AppLate",
			} {
				outcome := testCase.outcomes[strings.Fields(each)[1]]
				if outcome == "" {
					outcome = "pass"
				}
				fixture += each + " " + outcome + "\n"
			}
			for _, file := range [][2]string{
				{
					filepath.Join(tree, "go", "command", "steward", "policy", "compiler-dependencies.json"),
					`{"packages":{"app":["lib"]}}` + "\n",
				},
				{filepath.Join(tree, "go", "command", "steward", "policy", "product-order.json"), string(orderData)},
				{filepath.Join(directory, "fixture"), fixture},
			} {
				if writeError := os.WriteFile(file[0], []byte(file[1]), 0o644); writeError != nil {
					test.Fatal(writeError)
				}
			}
			laid := testCase.laid
			if laid == nil {
				laid = []string{filepath.Join(cache, "local", key)}
			}
			for _, entry := range laid {
				place := filepath.Join(directory, entry)
				if createDirectoryError := os.MkdirAll(filepath.Dir(place), 0o755); createDirectoryError != nil {
					test.Fatal(createDirectoryError)
				}
				if strings.HasSuffix(entry, ".json") || strings.HasSuffix(entry, ".reads") {
					if writeError := os.WriteFile(place, []byte("{}\n"), 0o644); writeError != nil {
						test.Fatal(writeError)
					}
				} else if createDirectoryError := os.MkdirAll(place, 0o755); createDirectoryError != nil {
					test.Fatal(createDirectoryError)
				}
			}
			// Every call writes down the ADAMIC_BUILD_CACHE it saw; a listing is standInListing's, from the fixture's
			// first two fields; the find pass answers in go test -json's events, a test's output carrying
			// build_cache's miss marker when it misses, and each wave writes down its run.
			stand := `#!/bin/sh
echo "${ADAMIC_BUILD_CACHE:-unset} $*" >> "$GO_CALLS"
` + standInListing + `for argument; do last=$argument; done
if [ "$ADAMIC_BUILD_CACHE" = find ]; then
	module=github.com/system-inc/adamic
	case "$GO_FIND" in
	none) exit 1 ;;
	broken)
		printf '{"Action":"build-fail","ImportPath":"%s/lib [%s/lib.test]"}\n' "$module" "$module"
		exit 1
		;;
	esac
	for argument; do
		case "$argument" in ./*) ;; *) continue ;; esac
		package=${argument#./}
		package=${package%/}
		ended=pass
		while read -r named name outcome; do
			[ "$named" = "$package" ] || continue
			printf '{"Action":"run","Package":"%s/%s","Test":"%s"}\n' "$module" "$package" "$name"
			case "$outcome" in
			missing)
				printf '{"Action":"output","Package":"%s/%s","Test":"%s","Output":"    product.go:1: build_cache find: product x is not found\\n"}\n' "$module" "$package" "$name"
				printf '{"Action":"fail","Package":"%s/%s","Test":"%s"}\n' "$module" "$package" "$name"
				ended=fail
				;;
			failed)
				printf '{"Action":"output","Package":"%s/%s","Test":"%s","Output":"    product.go:1: an assertion\\n"}\n' "$module" "$package" "$name"
				printf '{"Action":"fail","Package":"%s/%s","Test":"%s"}\n' "$module" "$package" "$name"
				ended=fail
				;;
			nohit) printf '{"Action":"pass","Package":"%s/%s","Test":"%s"}\n' "$module" "$package" "$name" ;;
			passmissed)
				printf '{"Action":"output","Package":"%s/%s","Test":"%s","Output":"    product.go:1: build_cache find: product x is not found\\n"}\n' "$module" "$package" "$name"
				printf '{"Action":"pass","Package":"%s/%s","Test":"%s"}\n' "$module" "$package" "$name"
				;;
			*)
				printf '{"Action":"output","Package":"%s/%s","Test":"%s","Output":"    product.go:1: build_cache find hit: product x\\n"}\n' "$module" "$package" "$name"
				printf '{"Action":"pass","Package":"%s/%s","Test":"%s"}\n' "$module" "$package" "$name"
				;;
			esac
		done < "$GO_FIXTURE"
		printf '{"Action":"%s","Package":"%s/%s"}\n' "$ended" "$module" "$package"
	done
	exit 1
fi
while [ $# -gt 0 ]; do
	[ "$1" != -run ] || expression=$2
	shift
done
package=${last#./}
package=${package%/}
echo "$package $expression ${ADAMIC_BUILD_CACHE:-unset}" >> "$GO_RUNS"
`
			if writeError := child_guard.WriteProgram(filepath.Join(bin, "go"), []byte(stand)); writeError != nil {
				test.Fatal(writeError)
			}
			// The TypeScript copy is the image's road, not this test's: it stands in as done.
			command := toolchain.Command("bash", "-c", `. "$SANDBOXED_JOB_SCRIPT" || exit 1
sandboxed_typescript_source() { :; }
if sandboxed_products ./app; then echo "settled=ok"; fi
echo "after=${ADAMIC_BUILD_CACHE-unset}"
`)
			if command.Err != nil {
				test.Fatal(command.Err)
			}
			command.Dir = tree
			environment := command.Env
			if environment == nil {
				environment = os.Environ()
			}
			path := os.Getenv("PATH")
			kept := make([]string, 0, len(environment)+9)
			for _, variable := range environment {
				name, value, _ := strings.Cut(variable, "=")
				switch name {
				case "PATH":
					path = value
				case "TMPDIR", "ADAMIC_BUILD_CACHE_DIR", "ADAMIC_BUILD_OUTPUT_DIR", "LOOM_JOB_SCRATCH",
					"SANDBOXED_PRODUCTS_AT_ONCE", "ADAMIC_BUILD_CACHE":
				default:
					kept = append(kept, variable)
				}
			}
			runs, calls := filepath.Join(directory, "runs"), filepath.Join(directory, "calls")
			command.Env = append(
				kept,
				"PATH="+bin+":"+path,
				"TMPDIR="+filepath.Join(directory, "tmp"),
				"SANDBOXED_JOB_SCRIPT="+script,
				"SANDBOXED_PRODUCTS_AT_ONCE=1",
				"GO_FIXTURE="+filepath.Join(directory, "fixture"),
				"GO_LISTING="+filepath.Join(directory, "fixture"),
				"GO_FIND="+testCase.find,
				"GO_RUNS="+runs,
				"GO_CALLS="+calls,
			)
			if testCase.cache != "" {
				command.Env = append(command.Env, "ADAMIC_BUILD_CACHE="+testCase.cache)
			}
			if testCase.output != "" {
				command.Env = append(command.Env, "ADAMIC_BUILD_OUTPUT_DIR="+filepath.Join(directory, testCase.output))
			}
			output, combinedOutputError := command.CombinedOutput()
			said := string(output)
			if combinedOutputError != nil {
				test.Fatalf("bash: %v\n%s", combinedOutputError, said)
			}
			if settled := strings.Contains(said, "settled=ok"); settled != testCase.settled {
				test.Fatalf("want sandboxed_products to return 0 %v, got:\n%s", testCase.settled, said)
			}
			for _, want := range testCase.said {
				if !strings.Contains(said, want) {
					test.Errorf("want %q said, got:\n%s", want, said)
				}
			}
			callerCache := testCase.cache
			if callerCache == "" {
				callerCache = "unset"
			}
			if !strings.Contains(said, "after="+callerCache+"\n") {
				test.Errorf("the caller's shell after the settle doesn't hold its own ADAMIC_BUILD_CACHE, %s:\n%s",
					callerCache, said)
			}
			linesOf := func(file string) []string {
				data, readError := os.ReadFile(file)
				if readError != nil && !os.IsNotExist(readError) {
					test.Fatal(readError)
				}
				if text := strings.TrimSpace(string(data)); text != "" {
					return strings.Split(text, "\n")
				}
				return nil
			}
			if ran := linesOf(runs); !slices.Equal(ran, testCase.runs) {
				test.Errorf(
					"want the runs\n  %s\ngot\n  %s\n%s",
					strings.Join(testCase.runs, "\n  "),
					strings.Join(ran, "\n  "),
					said,
				)
			}
			// Only the find pass's own go test carries find, and only when the pass runs; the listing is a go test
			// -json too, and never carries it.
			passes := 0
			for _, call := range linesOf(calls) {
				carriesFind := strings.HasPrefix(call, "find ")
				isPass := strings.Contains(call, " -json ") && !strings.Contains(call, " -list ")
				if carriesFind != isPass {
					test.Errorf("a go call %s find: %q", map[bool]string{true: "carries", false: "lacks"}[carriesFind],
						call)
				}
				if isPass {
					passes++
				}
			}
			if wantPasses := map[bool]int{true: 1, false: 0}[testCase.passed]; passes != wantPasses {
				test.Errorf("the find pass ran %d times, want %d\n%s", passes, wantPasses, said)
			}
		})
	}
}
