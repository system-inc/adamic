package setup

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/toolchain"

	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
)

// standInListing is the stand-in go's answer to sandboxed_products' one listing call, `go test -json -list` over every
// package of a round: for each ./<path>/ argument, go test -json's events naming the module's <path>, one output line a
// test `$GO_LISTING` names under <path> (its first two fields, `<path> <test>`) and go's own ok line, and a pass. A
// package `$GO_BROKEN` names fails to build as go 1.24 and later say it, its build output and build-fail under its
// ImportPath, then a fail naming FailedBuild, and go exits 1; one `$GO_SILENT` names says nothing at all. Each listing
// call's arguments go to `$GO_LISTS` when it names a file.
const standInListing = `case " $* " in
*" -list "*)
	[ -z "$GO_LISTS" ] || echo "$*" >> "$GO_LISTS"
	module=github.com/system-inc/adamic
	status=0
	for argument; do
		case "$argument" in ./*) ;; *) continue ;; esac
		package=${argument#./}
		package=${package%/}
		case " $GO_SILENT " in *" $package "*) continue ;; esac
		case " $GO_BROKEN " in
		*" $package "*)
			binary="$module/$package [$module/$package.test]"
			printf '{"ImportPath":"%s","Action":"build-output","Output":"# %s\\n"}\n' "$binary" "$binary"
			printf '{"ImportPath":"%s","Action":"build-output","Output":"%s/broken.go:1:1: undefined: missing\\n"}\n' "$binary" "$package"
			printf '{"ImportPath":"%s","Action":"build-fail"}\n' "$binary"
			printf '{"Action":"start","Package":"%s/%s"}\n' "$module" "$package"
			printf '{"Action":"output","Package":"%s/%s","Output":"FAIL\\t%s/%s [build failed]\\n"}\n' "$module" "$package" "$module" "$package"
			printf '{"Action":"fail","Package":"%s/%s","FailedBuild":"%s"}\n' "$module" "$package" "$binary"
			status=1
			continue
			;;
		esac
		printf '{"Action":"start","Package":"%s/%s"}\n' "$module" "$package"
		awk -v package="$package" '$1 == package { print $2 }' "$GO_LISTING" | while read -r name; do
			printf '{"Action":"output","Package":"%s/%s","Output":"%s\\n"}\n' "$module" "$package" "$name"
		done
		printf '{"Action":"output","Package":"%s/%s","Output":"ok  \\t%s/%s\\t0.01s\\n"}\n' "$module" "$package" "$module" "$package"
		printf '{"Action":"pass","Package":"%s/%s"}\n' "$module" "$package"
	done
	exit $status
	;;
esac
`

// sandboxed_products gives its go test no clock but the job's own ceiling: go's default 10 minutes killed
// go/tests/oracle's products before they settled on Lunatic's 8 cores (Library's J-1xphvcc, routed by Runtime on
// #jobs), so a slow box read as the head's red. The test sources the script in a temporary tree beside a stand-in go
// that lists one product test and writes down the arguments its run was given, and holds that the products' go test
// asked `-timeout 0`.
//
// Mutant: the `-timeout 0` taken out of sandboxed_products' go test (the stand-in's arguments name no timeout, red
// here).
func TestSandboxedProductsGivesGoNoClockButTheJobs(test *testing.T) {
	test.Parallel()
	script, absolutePathError := filepath.Abs("sandboxed-job.sh")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	directory := test.TempDir()
	tree, bin := filepath.Join(directory, "tree"), filepath.Join(directory, "bin")
	for _, made := range []string{
		filepath.Join(tree, "go", "command", "steward", "policy"),
		filepath.Join(tree, "go", "tests", "oracle"),
		bin,
	} {
		if createDirectoryError := os.MkdirAll(made, 0o755); createDirectoryError != nil {
			test.Fatal(createDirectoryError)
		}
	}
	if writeError := os.WriteFile(
		filepath.Join(tree, "go", "command", "steward", "policy", "compiler-dependencies.json"),
		[]byte(`{"packages":{}}`+"\n"),
		0o644,
	); writeError != nil {
		test.Fatal(writeError)
	}
	said, listing := filepath.Join(directory, "go-arguments"), filepath.Join(directory, "listing")
	if writeError := os.WriteFile(listing, []byte("go/tests/oracle TestProduct_Oracle\n"), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	stand := "#!/bin/sh\n" + standInListing + "printf '%s\\n' \"$@\" > \"$GO_ARGUMENTS\"\n"
	if writeError := child_guard.WriteProgram(filepath.Join(bin, "go"), []byte(stand)); writeError != nil {
		test.Fatal(writeError)
	}
	// The TypeScript copy is the image's road, not this test's: it stands in as done.
	sourced := `. "$SANDBOXED_JOB_SCRIPT" || exit 1
sandboxed_typescript_source() { :; }
sandboxed_products ./go/tests/oracle
`
	command := toolchain.Command("bash", "-c", sourced)
	if command.Err != nil {
		test.Fatal(command.Err)
	}
	command.Dir = tree
	environment := command.Env
	if environment == nil {
		environment = os.Environ()
	}
	path := os.Getenv("PATH")
	kept := make([]string, 0, len(environment)+4)
	for _, variable := range environment {
		name, value, _ := strings.Cut(variable, "=")
		switch name {
		case "PATH":
			path = value
		case "TMPDIR", "ADAMIC_BUILD_CACHE_DIR", "LOOM_JOB_SCRATCH":
		default:
			kept = append(kept, variable)
		}
	}
	command.Env = append(kept, "PATH="+bin+":"+path, "TMPDIR="+filepath.Join(directory, "tmp"), "GO_ARGUMENTS="+said,
		"GO_LISTING="+listing, "SANDBOXED_JOB_SCRIPT="+script)
	if output, combinedOutputError := command.CombinedOutput(); combinedOutputError != nil {
		test.Fatalf("sandboxed_products: %v\n%s", combinedOutputError, output)
	}
	data, readError := os.ReadFile(said)
	if readError != nil {
		test.Fatalf("the stand-in go was never run: %v", readError)
	}
	arguments := strings.Split(strings.TrimSpace(string(data)), "\n")
	for index, argument := range arguments {
		if argument == "-timeout" && index+1 < len(arguments) && arguments[index+1] == "0" {
			return
		}
		if argument == "-timeout=0" {
			return
		}
	}
	test.Fatalf(
		"sandboxed_products' go test named no -timeout 0, so go's own 10 minutes would end a slow settle: %q",
		arguments,
	)
}

// sandboxed_products lists every package of a round in one go test -json -list, so go builds their test binaries side
// by side: one go test -list a package, each building its binary in turn, took about 175 s over 117 packages cold
// (#4vy86dv). Each listed name is its package's by the event's Package. The test sources the script in a temporary
// tree beside a stand-in go that lists with standInListing and writes down each run. app is named,
// compiler-dependencies.json lists empty and lib under it, and empty lists no product test, so it brings nothing. A
// package that didn't build refuses naming it and saying go's own output for it, a product test name that isn't Go's
// identifier characters refuses naming its package, and so does a package go said nothing of; none of them settles
// anything.
//
// Mutants: every name taken for the round's first package (the listing's
// `package = packageOf.get(event.get('Package'))` made `package = packages[0] if event.get('Package') in packageOf
// else None`, red on two packages: lib's tests run under app); a package's failure unread (its
// `if package in broken or ended.get(package) not in ('pass', 'skip'):` made `if False:`, red on the build failure:
// go's exit still refuses, but names no package and says none of go's output), and go's exit unread too
// (`if status != 0 and not refusals:` made `if False:` as well, red on the build failure: app settles alone); the
// name's pattern unchecked (`if not productTest.fullmatch(name):` made `if False:`, red on the malformed name).
func TestSandboxedProductsListsEveryPackageInOneGoTest(test *testing.T) {
	test.Parallel()
	script, absolutePathError := filepath.Abs("sandboxed-job.sh")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	for _, testCase := range []struct {
		name string
		// extra is a line more in the listing; broken and silent are the stand-in's GO_BROKEN and GO_SILENT.
		extra, broken, silent string
		runs                  []string
		settled               bool
		said                  []string
	}{
		{
			name:    "two packages in one call",
			runs:    []string{"lib ^(TestProduct_Lib|TestProduct_LibToo)$", "app ^(TestProduct_App)$"},
			settled: true,
			said:    []string{"products settled for 3 packages in 1 waves, 3 product tests\n"},
		},
		{
			name:   "a package that didn't build refuses naming it",
			broken: "lib",
			said: []string{
				"lib/broken.go:1:1: undefined: missing\n",
				"sandboxed-job: ./lib/ didn't build in go test -list '^TestProduct_', so its product tests can't be " +
					"listed\n",
			},
		},
		{
			name:  "a malformed product test name refuses naming its package",
			extra: "lib TestProduct_Bad-Name",
			said:  []string{"sandboxed-job: ./lib/ lists a product test named 'TestProduct_Bad-Name'\n"},
		},
		{
			name:   "a package go said nothing of refuses naming it",
			silent: "lib",
			said:   []string{"sandboxed-job: ./lib/ never ended in go test -list '^TestProduct_'"},
		},
	} {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			directory := test.TempDir()
			tree, bin := filepath.Join(directory, "tree"), filepath.Join(directory, "bin")
			for _, made := range []string{
				filepath.Join(tree, "go", "command", "steward", "policy"),
				filepath.Join(tree, "app"),
				filepath.Join(tree, "empty"),
				filepath.Join(tree, "lib"),
				bin,
			} {
				if createDirectoryError := os.MkdirAll(made, 0o755); createDirectoryError != nil {
					test.Fatal(createDirectoryError)
				}
			}
			listing := "app TestProduct_App\nlib TestProduct_Lib\nlib TestProduct_LibToo\n"
			if testCase.extra != "" {
				listing += testCase.extra + "\n"
			}
			for _, file := range [][2]string{
				{
					filepath.Join(tree, "go", "command", "steward", "policy", "compiler-dependencies.json"),
					`{"packages":{"app":["empty","lib"]}}` + "\n",
				},
				{filepath.Join(directory, "listing"), listing},
			} {
				if writeError := os.WriteFile(file[0], []byte(file[1]), 0o644); writeError != nil {
					test.Fatal(writeError)
				}
			}
			// A run's package is go test's last argument, ./<path>/. The cache holds no product, so the settle runs no
			// find pass.
			stand := `#!/bin/sh
[ "$ADAMIC_BUILD_CACHE" != find ] || exit 1
` + standInListing + `for argument; do last=$argument; done
package=${last#./}
package=${package%/}
while [ $# -gt 0 ]; do
	[ "$1" != -run ] || expression=$2
	shift
done
echo "$package $expression" >> "$GO_RUNS"
`
			if writeError := child_guard.WriteProgram(filepath.Join(bin, "go"), []byte(stand)); writeError != nil {
				test.Fatal(writeError)
			}
			// The TypeScript copy is the image's road, not this test's: it stands in as done.
			command := toolchain.Command("bash", "-c", `. "$SANDBOXED_JOB_SCRIPT" || exit 1
sandboxed_typescript_source() { :; }
if sandboxed_products ./app; then echo "settled=ok"; fi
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
			runs, lists := filepath.Join(directory, "runs"), filepath.Join(directory, "lists")
			command.Env = append(
				kept,
				"PATH="+bin+":"+path,
				"TMPDIR="+filepath.Join(directory, "tmp"),
				"SANDBOXED_JOB_SCRIPT="+script,
				"SANDBOXED_PRODUCTS_AT_ONCE=1",
				"GO_LISTING="+filepath.Join(directory, "listing"),
				"GO_LISTS="+lists,
				"GO_BROKEN="+testCase.broken,
				"GO_SILENT="+testCase.silent,
				"GO_RUNS="+runs,
			)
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
			// One listing call for the whole round, every package of it named.
			listed := linesOf(lists)
			if len(listed) != 1 || !strings.Contains(listed[0], " -json ") ||
				!strings.HasSuffix(listed[0], " ./app/ ./empty/ ./lib/") {
				test.Errorf("want one go test -json -list naming ./app/ ./empty/ ./lib/, got %q\n%s", listed, said)
			}
		})
	}
}

// sandboxed_products settles product tests wave by wave in the order go/command/steward/policy/product-order.json
// gives, a wave at a time, since one go test over every package ran them at once and a test that reads another's
// product got there first (go/internal/worker's TestProduct_WorkerWasm_005). A wait on a test in a package the union
// doesn't hold brings that test alone, as a package's product tests can wait on its oracles package's. The test sources
// the script in a temporary tree beside a stand-in go that lists each package's product tests from a fixed set, among
// go's own lines, and writes down each run's package and -run expression. app is named, compiler-dependencies.json
// lists lib under it, and oracles is reached only through a wait. A wait on a test lib doesn't list is dropped; a cycle
// refuses before anything runs; a wave that fails stops every wave after it.
//
// Mutants: the closure over waits dropped (`unlisted.add(package)` made `pass`, red on the order: oracles never runs
// and app's tests run with it unsettled); the waves run backwards (`enumerate(waves, 1)` made
// `enumerate(reversed(waves), 1)`, red on the order).
func TestSandboxedProductsSettlesInWaves(test *testing.T) {
	test.Parallel()
	script, absolutePathError := filepath.Abs("sandboxed-job.sh")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	waits := map[string][]string{
		"app TestProduct_App":        {"lib TestProduct_Lib", "oracles TestProduct_Oracle"},
		"app TestProduct_AppLate":    {"app TestProduct_App", "lib TestProduct_Gone"},
		"oracles TestProduct_Oracle": {"lib TestProduct_Lib"},
	}
	for _, testCase := range []struct {
		name string
		// cycle adds a wait that closes a loop; fails names the package whose run exits 1.
		cycle   bool
		fails   string
		runs    []string
		settled bool
		said    string
	}{
		{
			"waits in order",
			false,
			"",
			[]string{"lib ^(TestProduct_Lib)$", "oracles ^(TestProduct_Oracle)$", "app ^(TestProduct_App)$",
				"app ^(TestProduct_AppLate)$"},
			true,
			"products settled for 3 packages in 4 waves, 4 product tests",
		},
		{"a cycle refuses", true, "", nil, false, "waits hold a cycle"},
		{
			"a failing wave stops the waves after it",
			false,
			"oracles",
			[]string{"lib ^(TestProduct_Lib)$", "oracles ^(TestProduct_Oracle)$"},
			false,
			"wave 2 of 4 failed in ./oracles/",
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
				filepath.Join(tree, "oracles"),
				bin,
			} {
				if createDirectoryError := os.MkdirAll(made, 0o755); createDirectoryError != nil {
					test.Fatal(createDirectoryError)
				}
			}
			order := map[string][]string{}
			for name, named := range waits {
				order[name] = named
			}
			if testCase.cycle {
				order["lib TestProduct_Lib"] = []string{"app TestProduct_AppLate"}
			}
			orderData, encodeError := json.Marshal(map[string]any{"version": 1, "waits": order})
			if encodeError != nil {
				test.Fatal(encodeError)
			}
			// oracles lists a test nothing waits on, which never runs: a package reached by a wait brings only the
			// tests waited on.
			listing := "app TestProduct_App\napp TestProduct_AppLate\nlib TestProduct_Lib\noracles TestProduct_Oracle\noracles TestProduct_OracleUnasked\n"
			for _, file := range [][2]string{
				{
					filepath.Join(tree, "go", "command", "steward", "policy", "compiler-dependencies.json"),
					`{"packages":{"app":["lib"]}}` + "\n",
				},
				{filepath.Join(tree, "go", "command", "steward", "policy", "product-order.json"), string(orderData)},
				{filepath.Join(directory, "listing"), listing},
			} {
				if writeError := os.WriteFile(file[0], []byte(file[1]), 0o644); writeError != nil {
					test.Fatal(writeError)
				}
			}
			// A run's package is go test's last argument, ./<path>/; a listing is standInListing's, ending each
			// package with go's own ok line, as go's does. The cache holds no product, so the settle runs no find
			// pass, and one that ran would get no events, so every product test settles either way, as this test's
			// waves read.
			stand := `#!/bin/sh
[ "$ADAMIC_BUILD_CACHE" != find ] || exit 1
` + standInListing + `for argument; do last=$argument; done
package=${last#./}
package=${package%/}
while [ $# -gt 0 ]; do
	[ "$1" != -run ] || expression=$2
	shift
done
echo "$package $expression" >> "$GO_RUNS"
[ "$package" != "$GO_FAILS" ]
`
			if writeError := child_guard.WriteProgram(filepath.Join(bin, "go"), []byte(stand)); writeError != nil {
				test.Fatal(writeError)
			}
			// The TypeScript copy is the image's road, not this test's: it stands in as done.
			command := toolchain.Command("bash", "-c", `. "$SANDBOXED_JOB_SCRIPT" || exit 1
sandboxed_typescript_source() { :; }
if sandboxed_products ./app; then echo "settled=ok"; fi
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
			kept := make([]string, 0, len(environment)+6)
			for _, variable := range environment {
				name, value, _ := strings.Cut(variable, "=")
				switch name {
				case "PATH":
					path = value
				case "TMPDIR", "ADAMIC_BUILD_CACHE_DIR", "LOOM_JOB_SCRATCH":
				default:
					kept = append(kept, variable)
				}
			}
			runs := filepath.Join(directory, "runs")
			command.Env = append(
				kept,
				"PATH="+bin+":"+path,
				"TMPDIR="+filepath.Join(directory, "tmp"),
				"SANDBOXED_JOB_SCRIPT="+script,
				"GO_LISTING="+filepath.Join(directory, "listing"),
				"GO_RUNS="+runs,
				"GO_FAILS="+testCase.fails,
			)
			output, combinedOutputError := command.CombinedOutput()
			said := string(output)
			if combinedOutputError != nil {
				test.Fatalf("bash: %v\n%s", combinedOutputError, said)
			}
			if settled := strings.Contains(said, "settled=ok"); settled != testCase.settled {
				test.Fatalf("want sandboxed_products to return 0 %v, got:\n%s", testCase.settled, said)
			}
			if !strings.Contains(said, testCase.said) {
				test.Errorf("want %q said, got:\n%s", testCase.said, said)
			}
			data, readError := os.ReadFile(runs)
			if readError != nil && !os.IsNotExist(readError) {
				test.Fatal(readError)
			}
			var ran []string
			if text := strings.TrimSpace(string(data)); text != "" {
				ran = strings.Split(text, "\n")
			}
			if strings.Join(ran, "\n") != strings.Join(testCase.runs, "\n") {
				test.Errorf(
					"want the runs\n  %s\ngot\n  %s\n%s",
					strings.Join(testCase.runs, "\n  "),
					strings.Join(ran, "\n  "),
					said,
				)
			}
		})
	}
}

// sandboxed_products runs a wave's packages together, up to `SANDBOXED_PRODUCTS_AT_ONCE` at a time, the longest by
// the recorded settle times first, and the next wave only once all of them have passed. The test sources the script
// in a temporary tree beside a stand-in go whose runs write down their package, whether another run was going as
// they began, and two lines with a pause between. a, b and c are one wave, c with two tests, and d waits on b. Where
// the case names packages together, each of their runs waits up to ten seconds for all of them to have begun, so a
// run left alone says so. A failing package stops the settle with no wave after it begun and is named, every one of
// them when several fail, and a run that fails starts none after it in its wave. The tree's record orders a wave, the
// cache's overlays it where it was measured later, a package neither names starts first, most tests first as with no
// record at all, and the settle writes what it measured to the cache and to the file `SANDBOXED_PRODUCTS_TIMES` names.
// With `ADAMIC_BUILD_OUTPUT_DIR` naming a directory, the cache is only read: its record still orders the wave, and the
// settle's record goes to the output directory, the cache's left as it was. The package a wave starts first, its
// longest, runs at the settle's own priority and every one after it lower, so the longest keeps its cores: each run
// writes down its niceness, and the settle's shell its own.
//
// Mutants: the bound taken out (`[ "$running" -lt "$atOnce" ]` made `true`, red on one at a time: runs overlap); the
// runs waited for one by one (`} &` made `}`, red on together: each run is left alone); a failure that doesn't stop
// the wave (`[ ${#failed[@]} -eq 0 ]` made `true` in the start's test, red on a failure starting no more); the
// packages in name order (the plan's `key=` taken out, red on one at a time's order and every record's); the cache's
// record taken whatever its age (`if cacheMeasured > treeMeasured:` made `if True:`, red on the older cache); a
// recorded package started before one with no record (`(0, ` made `(2, `, red on the unnamed package); the record
// written to the cache with an output directory named (`[kept]` made `[cached]`, red on the output directory); the
// output directory left unmade (the writer's `os.makedirs` taken out, red on the output directory not made yet); nice
// taken off (`yielding=(nice -n 10)` made `yielding=()`, red on every case naming firsts: a later package runs at the
// settle's priority); nice put on the first too (`[ "$next" -eq 0 ] || ` taken out, red on the same cases: the
// first runs lowered).
func TestSandboxedProductsRunsAWavesPackagesTogether(test *testing.T) {
	test.Parallel()
	script, absolutePathError := filepath.Abs("sandboxed-job.sh")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	for _, testCase := range []struct {
		name string
		// atOnce is `SANDBOXED_PRODUCTS_AT_ONCE`; fails names the packages whose runs exit 1; together, the packages
		// whose runs each wait for all of them to have begun.
		atOnce   string
		fails    string
		together string
		// runs are the packages run, in order when ordered and as a set when not.
		runs    []string
		ordered bool
		settled bool
		said    string
		// named are the packages the refusal names.
		named []string
		// treeRecord and cacheRecord are product-times.json in the tree's policy and in the build cache, unwritten when
		// empty; timesAsked names a file in `SANDBOXED_PRODUCTS_TIMES`, which must then hold every package run.
		treeRecord, cacheRecord string
		timesAsked              bool
		// output names a directory in `ADAMIC_BUILD_OUTPUT_DIR`, which must then hold the record of every package run,
		// the cache's record as it was; outputUnmade leaves that directory for the settle to make, over a cache it
		// can't write.
		output       bool
		outputUnmade bool
		// firsts are the packages each wave starts first, which run at the settle's own priority while every other
		// package runs lower; unchecked when empty.
		firsts []string
	}{
		{
			name:    "one at a time",
			atOnce:  "1",
			runs:    []string{"c", "a", "b", "d"},
			ordered: true,
			settled: true,
			said:    "products settled for 4 packages in 2 waves, 5 product tests",
			firsts:  []string{"c", "d"},
		},
		{
			name:     "together",
			atOnce:   "3",
			together: "a b c",
			runs:     []string{"a", "b", "c", "d"},
			settled:  true,
			said:     "products settled for 4 packages in 2 waves, 5 product tests",
			firsts:   []string{"c", "d"},
		},
		{
			name:     "the middle package fails",
			atOnce:   "3",
			fails:    "a",
			together: "a b c",
			runs:     []string{"a", "b", "c"},
			said:     "wave 1 of 2 failed in ./a/, and nothing after it ran",
			named:    []string{"./a/"},
		},
		{
			name:     "every failing package is named",
			atOnce:   "3",
			fails:    "b c",
			together: "a b c",
			runs:     []string{"a", "b", "c"},
			said:     "and nothing after it ran",
			named:    []string{"./b/", "./c/"},
		},
		{
			name:    "a failure starts no more of its wave",
			atOnce:  "1",
			fails:   "c",
			runs:    []string{"c"},
			ordered: true,
			said:    "wave 1 of 2 failed in ./c/, and nothing after it ran (2 of its 3 packages never started)",
			named:   []string{"./c/"},
		},
		{
			name:    "a bound that isn't a count refuses",
			atOnce:  "0",
			ordered: true,
			said:    "SANDBOXED_PRODUCTS_AT_ONCE is 0, not a count of packages from 1",
		},
		{
			name:       "the tree's record starts the longest first",
			atOnce:     "1",
			runs:       []string{"b", "a", "c", "d"},
			ordered:    true,
			settled:    true,
			said:       "products settled",
			treeRecord: `{"version":1,"measured":"2026-12-01T00:00:00Z","seconds":{"a":30,"b":50,"c":10,"d":5}}`,
			firsts:     []string{"b", "d"},
		},
		{
			name:        "a cache record measured later overlays the tree's",
			atOnce:      "1",
			runs:        []string{"c", "b", "a", "d"},
			ordered:     true,
			settled:     true,
			said:        "products settled",
			treeRecord:  `{"version":1,"measured":"2026-12-01T00:00:00Z","seconds":{"a":30,"b":50,"c":10,"d":5}}`,
			cacheRecord: `{"version":1,"measured":"2026-12-02T00:00:00Z","seconds":{"c":99}}`,
		},
		{
			name:        "a cache record measured earlier leaves the tree's",
			atOnce:      "1",
			runs:        []string{"b", "a", "c", "d"},
			ordered:     true,
			settled:     true,
			said:        "products settled",
			treeRecord:  `{"version":1,"measured":"2026-12-01T00:00:00Z","seconds":{"a":30,"b":50,"c":10,"d":5}}`,
			cacheRecord: `{"version":1,"measured":"2026-11-01T00:00:00Z","seconds":{"c":99}}`,
		},
		{
			name:       "a package no record names starts first",
			atOnce:     "1",
			runs:       []string{"c", "b", "a", "d"},
			ordered:    true,
			settled:    true,
			said:       "products settled",
			treeRecord: `{"version":1,"measured":"2026-12-01T00:00:00Z","seconds":{"a":30,"b":50}}`,
		},
		{
			name:       "a record that doesn't read orders by tests",
			atOnce:     "1",
			runs:       []string{"c", "a", "b", "d"},
			ordered:    true,
			settled:    true,
			said:       "products settled",
			treeRecord: `{"seconds":`,
		},
		{
			name:       "the settle writes its times when asked",
			atOnce:     "3",
			together:   "a b c",
			runs:       []string{"a", "b", "c", "d"},
			settled:    true,
			said:       "the settle's times written to ",
			timesAsked: true,
		},
		{
			name:        "an output directory takes the record and the cache's is only read",
			atOnce:      "1",
			runs:        []string{"c", "b", "a", "d"},
			ordered:     true,
			settled:     true,
			said:        "products settled",
			treeRecord:  `{"version":1,"measured":"2026-12-01T00:00:00Z","seconds":{"a":30,"b":50,"c":10,"d":5}}`,
			cacheRecord: `{"version":1,"measured":"2026-12-02T00:00:00Z","seconds":{"c":99}}`,
			output:      true,
		},
		{
			name:         "an output directory not made yet takes the record",
			atOnce:       "1",
			runs:         []string{"c", "b", "a", "d"},
			ordered:      true,
			settled:      true,
			said:         "products settled",
			treeRecord:   `{"version":1,"measured":"2026-12-01T00:00:00Z","seconds":{"a":30,"b":50,"c":10,"d":5}}`,
			cacheRecord:  `{"version":1,"measured":"2026-12-02T00:00:00Z","seconds":{"c":99}}`,
			output:       true,
			outputUnmade: true,
		},
	} {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			directory := test.TempDir()
			tree, bin := filepath.Join(directory, "tree"), filepath.Join(directory, "bin")
			started, running := filepath.Join(directory, "started"), filepath.Join(directory, "running")
			for _, made := range []string{
				filepath.Join(tree, "go", "command", "steward", "policy"),
				filepath.Join(tree, "a"),
				filepath.Join(tree, "b"),
				filepath.Join(tree, "c"),
				filepath.Join(tree, "d"),
				bin,
				started,
				running,
			} {
				if createDirectoryError := os.MkdirAll(made, 0o755); createDirectoryError != nil {
					test.Fatal(createDirectoryError)
				}
			}
			for _, file := range [][2]string{
				{
					filepath.Join(tree, "go", "command", "steward", "policy", "compiler-dependencies.json"),
					`{"packages":{"d":["a","b","c"]}}` + "\n",
				},
				{
					filepath.Join(tree, "go", "command", "steward", "policy", "product-order.json"),
					`{"version":1,"waits":{"d TestProduct_D":["b TestProduct_B"]}}` + "\n",
				},
				{
					filepath.Join(directory, "listing"),
					"a TestProduct_A\nb TestProduct_B\nc TestProduct_C\nc TestProduct_CToo\nd TestProduct_D\n",
				},
			} {
				if writeError := os.WriteFile(file[0], []byte(file[1]), 0o644); writeError != nil {
					test.Fatal(writeError)
				}
			}
			// The preamble puts the build cache at `$TMPDIR/adamic-build` when the runner names no scratch.
			cache := filepath.Join(directory, "tmp", "adamic-build")
			for _, record := range [][2]string{
				{filepath.Join(tree, "go", "command", "steward", "policy", "product-times.json"), testCase.treeRecord},
				{filepath.Join(cache, "product-times.json"), testCase.cacheRecord},
			} {
				if record[1] == "" {
					continue
				}
				if createDirectoryError := os.MkdirAll(filepath.Dir(record[0]), 0o755); createDirectoryError != nil {
					test.Fatal(createDirectoryError)
				}
				if writeError := os.WriteFile(record[0], []byte(record[1]+"\n"), 0o644); writeError != nil {
					test.Fatal(writeError)
				}
			}
			// The cache a settle with an output directory reads may be a shared view it can't write.
			if testCase.outputUnmade {
				if changeModeError := os.Chmod(cache, 0o555); changeModeError != nil {
					test.Fatal(changeModeError)
				}
				test.Cleanup(func() {
					if changeModeError := os.Chmod(cache, 0o755); changeModeError != nil {
						test.Error(changeModeError)
					}
				})
			}
			asked := ""
			if testCase.timesAsked {
				asked = filepath.Join(directory, "times.json")
			}
			outputDirectory := ""
			if testCase.output {
				outputDirectory = filepath.Join(directory, "output")
			}
			if testCase.output && !testCase.outputUnmade {
				if createDirectoryError := os.MkdirAll(outputDirectory, 0o755); createDirectoryError != nil {
					test.Fatal(createDirectoryError)
				}
			}
			// A run's package is go test's last argument, ./<path>/; a listing is standInListing's. Neither the cache
			// nor the output directory holds a product, so the settle runs no find pass, and one that ran would get
			// no events, so every product test settles either way, as this test's waves read.
			stand := `#!/bin/sh
[ "$ADAMIC_BUILD_CACHE" != find ] || exit 1
` + standInListing + `for argument; do last=$argument; done
package=${last#./}
package=${package%/}
echo "$package" >> "$GO_RUNS"
echo "$package $(ps -o nice= -p $$)" >> "$GO_NICENESS"
[ -z "$(ls "$GO_RUNNING")" ] || echo "$package" >> "$GO_OVERLAPS"
: > "$GO_RUNNING/$package"
: > "$GO_STARTED/$package"
echo "first line of $package"
sleep 0.2
waited=0
for together in $GO_TOGETHER; do
	while [ ! -e "$GO_STARTED/$together" ] && [ $waited -lt 100 ]; do
		sleep 0.1
		waited=$((waited + 1))
	done
done
[ $waited -lt 100 ] || echo "$package" >> "$GO_ALONE"
echo "last line of $package"
rm "$GO_RUNNING/$package"
case " $GO_FAILS " in *" $package "*) exit 1 ;; esac
`
			if writeError := child_guard.WriteProgram(filepath.Join(bin, "go"), []byte(stand)); writeError != nil {
				test.Fatal(writeError)
			}
			// The TypeScript copy is the image's road, not this test's: it stands in as done.
			command := toolchain.Command("bash", "-c", `. "$SANDBOXED_JOB_SCRIPT" || exit 1
sandboxed_typescript_source() { :; }
ps -o nice= -p $$ > "$GO_SETTLE_NICENESS" || exit 1
if sandboxed_products ./d; then echo "settled=ok"; fi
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
			kept := make([]string, 0, len(environment)+14)
			for _, variable := range environment {
				name, value, _ := strings.Cut(variable, "=")
				switch name {
				case "PATH":
					path = value
				case "TMPDIR", "ADAMIC_BUILD_CACHE_DIR", "ADAMIC_BUILD_OUTPUT_DIR", "LOOM_JOB_SCRATCH",
					"SANDBOXED_PRODUCTS_AT_ONCE":
				default:
					kept = append(kept, variable)
				}
			}
			runs := filepath.Join(directory, "runs")
			overlaps := filepath.Join(directory, "overlaps")
			alone := filepath.Join(directory, "alone")
			niceness := filepath.Join(directory, "niceness")
			settleNiceness := filepath.Join(directory, "settle-niceness")
			command.Env = append(
				kept,
				"PATH="+bin+":"+path,
				"TMPDIR="+filepath.Join(directory, "tmp"),
				"SANDBOXED_JOB_SCRIPT="+script,
				"SANDBOXED_PRODUCTS_AT_ONCE="+testCase.atOnce,
				"GO_LISTING="+filepath.Join(directory, "listing"),
				"GO_RUNS="+runs,
				"GO_OVERLAPS="+overlaps,
				"GO_ALONE="+alone,
				"GO_NICENESS="+niceness,
				"GO_SETTLE_NICENESS="+settleNiceness,
				"GO_RUNNING="+running,
				"GO_STARTED="+started,
				"GO_TOGETHER="+testCase.together,
				"GO_FAILS="+testCase.fails,
				"SANDBOXED_PRODUCTS_TIMES="+asked,
			)
			if outputDirectory != "" {
				command.Env = append(command.Env, "ADAMIC_BUILD_OUTPUT_DIR="+outputDirectory)
			}
			output, combinedOutputError := command.CombinedOutput()
			said := string(output)
			if combinedOutputError != nil {
				test.Fatalf("bash: %v\n%s", combinedOutputError, said)
			}
			if settled := strings.Contains(said, "settled=ok"); settled != testCase.settled {
				test.Fatalf("want sandboxed_products to return 0 %v, got:\n%s", testCase.settled, said)
			}
			if !strings.Contains(said, testCase.said) {
				test.Errorf("want %q said, got:\n%s", testCase.said, said)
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
			ran := linesOf(runs)
			want := slices.Clone(testCase.runs)
			if !testCase.ordered {
				slices.Sort(ran)
				slices.Sort(want)
			}
			if !slices.Equal(ran, want) {
				test.Errorf("want the runs %q, got %q\n%s", want, ran, said)
			}
			if testCase.atOnce == "1" {
				if overlapped := linesOf(overlaps); len(overlapped) > 0 {
					test.Errorf("with one package at once, %q began while another ran\n%s", overlapped, said)
				}
			}
			if len(testCase.firsts) > 0 {
				settle := linesOf(settleNiceness)
				if len(settle) != 1 {
					test.Fatalf("the settle's shell wrote its niceness as %q\n%s", settle, said)
				}
				settleLevel, settleLevelError := strconv.Atoi(strings.TrimSpace(settle[0]))
				if settleLevelError != nil {
					test.Fatal(settleLevelError)
				}
				for _, line := range linesOf(niceness) {
					fields := strings.Fields(line)
					if len(fields) != 2 {
						test.Fatalf("a run wrote its niceness as %q\n%s", line, said)
					}
					level, levelError := strconv.Atoi(fields[1])
					if levelError != nil {
						test.Fatal(levelError)
					}
					if slices.Contains(testCase.firsts, fields[0]) && level != settleLevel {
						test.Errorf("%s started its wave, so it runs at the settle's niceness %d, got %d\n%s",
							fields[0], settleLevel, level, said)
					}
					if !slices.Contains(testCase.firsts, fields[0]) && level <= settleLevel {
						test.Errorf(
							"%s started after its wave's first, so it runs above the settle's niceness %d, got %d\n%s",
							fields[0], settleLevel, level, said,
						)
					}
				}
			}
			if left := linesOf(alone); len(left) > 0 {
				test.Errorf("%q ran alone, never together with %s\n%s", left, testCase.together, said)
			}
			// Each run's two lines are said together, never parted by another run's.
			for _, run := range ran {
				if !strings.Contains(said, "first line of "+run+"\nlast line of "+run+"\n") {
					test.Errorf("%s's lines were parted by another's:\n%s", run, said)
				}
			}
			refusal := ""
			for line := range strings.Lines(said) {
				if strings.Contains(line, "didn't settle") {
					refusal = line
				}
			}
			for _, named := range testCase.named {
				if !strings.Contains(refusal, named) {
					test.Errorf("want the refusal to name %s, got %q", named, refusal)
				}
			}
			written := []string{}
			if testCase.timesAsked {
				written = append(written, asked, filepath.Join(cache, "product-times.json"))
			}
			if testCase.output {
				written = append(written, filepath.Join(outputDirectory, "product-times.json"))
				data, readError := os.ReadFile(filepath.Join(cache, "product-times.json"))
				if readError != nil || string(data) != testCase.cacheRecord+"\n" {
					test.Errorf("the cache's record reads %q (%v), want it as it was, %q", data, readError,
						testCase.cacheRecord+"\n")
				}
			}
			for _, path := range written {
				data, readError := os.ReadFile(path)
				if readError != nil {
					test.Fatalf("the settle's times weren't written to %s: %v\n%s", path, readError, said)
				}
				var record struct {
					Measured string         `json:"measured"`
					Seconds  map[string]int `json:"seconds"`
				}
				if decodeError := json.Unmarshal(data, &record); decodeError != nil {
					test.Fatalf("%s doesn't read: %v\n%s", path, decodeError, data)
				}
				recorded := slices.Sorted(maps.Keys(record.Seconds))
				if record.Measured == "" || !slices.Equal(recorded, []string{"a", "b", "c", "d"}) {
					test.Errorf("%s holds %s, want a measured time and the packages a, b, c and d", path, data)
				}
			}
		})
	}
}
