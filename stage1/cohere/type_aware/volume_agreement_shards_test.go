package type_aware

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"github.com/system-inc/adamic/internal/build_cache"
	"github.com/system-inc/adamic/internal/load"
	"github.com/system-inc/adamic/internal/lower"
	"github.com/system-inc/adamic/internal/native"
	"github.com/system-inc/adamic/internal/native_runtime"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

const volumeAgreementShards = 32

func volumeAgreementChanges() []struct{ name, path, from, to string } {
	return []struct{ name, path, from, to string }{
		{
			"assignable-types",
			"bridge/typescript_go/checker/program.go",
			"out.yes(checker.CheckerIsTypeAssignableTo(typeChecker, selected[0], selected[1]))",
			"out.yes(checker.CheckerIsTypeAssignableTo(typeChecker, selected[1], selected[0]))",
		},
		{
			"widened-shape",
			"bridge/typescript_go/checker/program.go",
			"subjectType = checker.CheckerGetWidenedType(typeChecker, subjectType)",
			"// Mutant keeps the fresh type.",
		},
		{
			"enum-types",
			"bridge/typescript_go/checker/program.go",
			"base = typeChecker.GetTypeAtLocation(symbol.ValueDeclaration().Parent)",
			"base = part",
		},
		{"scope-locals", "bridge/typescript_go/checker/scopes.go", "out.text(name)", "out.text(name + \"wrong\")"},
		{
			"call-returns",
			"bridge/typescript_go/checker/program.go",
			"roots = append(roots, graph.add(typeChecker.GetReturnTypeOfSignature(signature)))",
			"_ = signature; roots = append(roots, graph.add(checker.NumberTypeOfChecker(typeChecker)))",
		},
		{
			"property-shape",
			"bridge/typescript_go/checker/program.go",
			"graph.add(typeChecker.GetTypeOfSymbolAtLocation(property, node))",
			"graph.add(checker.NumberTypeOfChecker(typeChecker))",
		},
		{
			"contextual-shape",
			"bridge/typescript_go/checker/program.go",
			"subjectType := checker.CheckerGetContextualType(typeChecker, node, checker.ContextFlagsNone)",
			"subjectType := typeChecker.GetTypeAtLocation(node)",
		},
		{
			"symbol-origin",
			"bridge/typescript_go/checker/program.go",
			"file = sourceFile.FileName()",
			"file = source.FileName()",
		},
		{
			"type-origin",
			"bridge/typescript_go/checker/metadata.go",
			"out.text(symbol.Name())",
			"out.text(symbol.Name() + \"wrong\")",
		},
		{
			"property-info",
			"bridge/typescript_go/checker/metadata.go",
			"out.text(strings.TrimPrefix(declaration.Kind.String(), \"Kind\"))",
			"out.text(\"PropertySignature\")",
		},
		{
			"call-count",
			"bridge/typescript_go/checker/program.go",
			"out.number(uint64(len(typeChecker.GetSignaturesOfType(subject, checker.SignatureKindCall))))",
			"out.number(0)",
		},
		{
			"call-parameters",
			"bridge/typescript_go/checker/program.go",
			"checker.CheckerGetApparentType(\n\t\t\t\t\t\t\t\t\ttypeChecker,\n\t\t\t\t\t\t\t\t\ttypeChecker.GetTypeOfSymbolAtLocation(parameters[0], node),\n\t\t\t\t\t\t\t\t),",
			"checker.NumberTypeOfChecker(typeChecker),",
		},
		{
			"apparent-shape",
			"bridge/typescript_go/checker/program.go",
			"graph.add(checker.CheckerGetApparentType(typeChecker, subject))",
			"graph.add(checker.NumberTypeOfChecker(typeChecker))",
		},
		{
			"base-shapes",
			"bridge/typescript_go/checker/program.go",
			"roots = append(roots, graph.add(base))",
			"_ = base",
		},
	}
}

const volumeAgreementReleasedSource = `import { programArguments, tsgoProgram, tsgoInspect, tsgoRelease } from 'adamic';
const args=programArguments(); const path=args[1] ?? ''; const program=tsgoProgram(args[0] ?? '',[path]);tsgoRelease(program);
console.log(tsgoInspect(program,path,0,1,'Identifier','call-returns'));
`

func volumeAgreementKeys() []string {
	keys := []string{"controls", "controls-asan", "released-handle"}
	for _, change := range volumeAgreementChanges() {
		keys = append(keys, change.name)
	}
	return keys
}
func volumeAgreementOwner(key string) int {
	sum := sha256.Sum256([]byte(key))
	return int(sum[0]) % volumeAgreementShards
}
func volumeAgreementIds(shard int) []string {
	var keys []string
	for _, key := range volumeAgreementKeys() {
		if volumeAgreementOwner(key) == shard {
			keys = append(keys, key)
		}
	}
	return keys
}
func volumeAgreementSurvived(got, want result) error {
	if got.runError != nil {
		return fmt.Errorf("mutant execution: %w %s", got.runError, got.stderr)
	}
	if len(got.stderr) != 0 {
		return fmt.Errorf("mutant execution: %s", got.stderr)
	}
	if bytes.Equal(got.stdout, want.stdout) {
		return fmt.Errorf("checker question mutant survived")
	}
	return nil
}
func TestVolumeAgreementAndMutantsUnion(test *testing.T) {
	test.Parallel()
	seen := map[string]int{}
	caught := 0
	for shard := 0; shard < volumeAgreementShards; shard++ {
		for _, key := range volumeAgreementIds(shard) {
			seen[key]++
			if key == "property-shape" &&
				volumeAgreementSurvived(result{stdout: []byte("planted")}, result{stdout: []byte("planted")}) != nil {
				caught++
				test.Logf("planted survivor caught exactly by TestVolumeAgreementAndMutants_%03d", shard)
			}
		}
	}
	for _, key := range volumeAgreementKeys() {
		if seen[key] != 1 {
			test.Fatalf("case %s occurs %d times", key, seen[key])
		}
	}
	if len(seen) != len(volumeAgreementKeys()) || caught != 1 {
		test.Fatalf("union=%d planted catches=%d", len(seen), caught)
	}
	test.Logf("counted union: %d cases over %d shards", len(seen), volumeAgreementShards)
}

// Product declarations and selected shards use this same recipe. Preparation
// has no test-side deadline; the build phase owns cache misses.
func volumeAgreementInputs(name string, sanitize bool) build_cache.Inputs {
	inputs := volumeGuardInputs(context.Background(), "agreement-"+name, sanitize)
	for _, key := range []string{
		"ADAMIC_NATIVE_SPLIT",
		"CPATH",
		"C_INCLUDE_PATH",
		"LIBRARY_PATH",
		"SDKROOT",
		"MACOSX_DEPLOYMENT_TARGET",
		"GOOS",
		"GOARCH",
		"CGO_ENABLED",
	} {
		inputs.Flags = append(inputs.Flags, key+"="+os.Getenv(key))
	}
	return inputs
}

// The oracle retains every original program root while its walk visits only
// the shard manifest. Its unchanged production rules still decide the findings.
// The adapter is a Mutation of oracle_volume.go, so the oracle is a GoBuildIn
// product as the package's other oracles are (typeAwareOverlayOracle).
func volumeAgreementOracle(harness *volumeGuardHarness) string {
	from := "options := compiler.ProgramOptions{Config: config.WithFileNames(roots), Host: host, SingleThreaded: core.TSTrue}"
	to := `programRoots := roots
 if len(args)>3 {
  all,err:=os.ReadFile(args[3]); if err!=nil { panic(err) }
  programRoots=nil
  for _,path:=range strings.Split(string(all),"\n") { if path!="" { programRoots=append(programRoots,tspath.RootedFilePathFromAbsolute(filepath.ToSlash(path))) } }
  for _,path:=range config.FileNames() { if strings.HasSuffix(path.AsString(),".d.ts") && !slices.Contains(programRoots,path) { programRoots=append(programRoots,path) } }
 }
 options := compiler.ProgramOptions{Config: config.WithFileNames(programRoots), Host: host, SingleThreaded: core.TSTrue}`
	return typeAwareOverlayOracle(
		harness.harness,
		"oracle",
		"adamic_volume_shard_oracle.go",
		"oracle_volume.go",
		build_cache.Mutation{File: "stage1/cohere/type_aware/testdata/oracle_volume.go", Before: from, After: to},
	)
}
func volumeAgreementSource(harness *volumeGuardHarness, name string) string {
	entry := filepath.Join(harness.repository, "stage1/cohere/type_aware/volume_suite.ts")
	if name == "volume-source" {
		data, readError := os.ReadFile(entry)
		if readError != nil {
			harness.test.Fatal(readError)
		}
		text := string(data)
		from := "const program = tsgoProgram(config, paths);"
		to := `const rootsManifest = args[3] ? readTextFile(args[3]) : manifest;
if(rootsManifest.kind === 'Error') { panic(rootsManifest.message); }
const program = tsgoProgram(config, rootsManifest.text.split('\n').filter((path) => path !== ''));`
		if strings.Count(text, from) != 1 {
			harness.test.Fatal("nonunique volume program-root adapter")
		}
		text = strings.Replace(text, from, to, 1)
		for _, line := range strings.Split(text, "\n") {
			if !strings.Contains(line, "from './") && !strings.Contains(line, "from '../") {
				continue
			}
			pieces := strings.Split(line, "from '")
			path := strings.Split(pieces[1], "'")[0]
			absolute := filepath.ToSlash(filepath.Join(filepath.Dir(entry), path))
			text = strings.Replace(text, "from '"+path+"'", "from '"+absolute+"'", 1)
		}
		entry = harness.write("volume-suite-with-program-roots.ts", text)
	}

	if name == "released-source" {
		entry = harness.write("released-inspect.ts", volumeAgreementReleasedSource)
	}
	inputs := volumeAgreementInputs(name, false)
	inputs.Flags = append(inputs.Flags, name)
	dir := build_cache.Product(harness.test, inputs, func(dir string) error {
		loaded, loadError := load.Load([]string{entry})
		if loadError != nil {
			return loadError
		}
		loaded.EnableTsGo()
		program, lowerError := lower.Lower(context.Background(), loaded)
		if lowerError != nil {
			return lowerError
		}
		source, tsGoCError := native.TsGoC(program)
		if tsGoCError != nil {
			return tsGoCError
		}
		return os.WriteFile(filepath.Join(dir, "source.c"), []byte(source), 0o444)
	})
	return filepath.Join(dir, "source.c")
}
func volumeAgreementNative(harness *volumeGuardHarness, name, archive, source string, sanitize bool) string {
	inputs := volumeAgreementInputs(name, sanitize)
	inputs.Flags = append(inputs.Flags, "BuildSplitTSGo Jobs=4")
	for _, path := range []string{archive, source} {
		sum, typeSymbolFileHashError := typeSymbolFileHash(path)
		if typeSymbolFileHashError != nil {
			harness.test.Fatal(typeSymbolFileHashError)
		}
		inputs.Flags = append(inputs.Flags, sum)
	}
	dir := build_cache.Product(harness.test, inputs, func(dir string) error {
		data, readError := os.ReadFile(source)
		if readError != nil {
			return readError
		}
		return native.BuildSplitTsGo(
			string(data),
			filepath.Join(dir, "native"),
			archive,
			native_runtime.Options{Sanitize: sanitize, Split: true, Jobs: 4},
		)
	})
	return filepath.Join(dir, "native")
}
func volumeAgreementProduct(harness *volumeGuardHarness, name string) string {
	switch name {
	case "oracle":
		return volumeAgreementOracle(harness)
	case "archive-checker", "archive-checker-asan":
		return volumeGuardProduct(harness, name)
	case "volume-source", "released-source":
		return volumeAgreementSource(harness, name)
	case "volume", "volume-asan":
		archiveName := "archive-checker"
		if name == "volume-asan" {
			archiveName += "-asan"
		}
		return volumeAgreementNative(
			harness,
			name,
			volumeAgreementFetch(harness.test, archiveName),
			volumeAgreementFetch(harness.test, "volume-source"),
			name == "volume-asan",
		)
	}
	archiveName := strings.TrimSuffix(name, "-native")
	var mutation *build_cache.Mutation
	if archiveName == "released-registry" {
		mutation = &build_cache.Mutation{
			File:   checkerArchive,
			Before: "delete(programs.live, uint64(handle))",
			After:  "// Mutant keeps released program live.",
		}
	} else if archiveName != "released-handle" {
		for _, change := range volumeAgreementChanges() {
			if change.name == archiveName {
				mutation = &build_cache.Mutation{File: change.path, Before: change.from, After: change.to}
			}
		}
		if mutation == nil {
			harness.test.Fatalf("unknown product %s", name)
		}
	}
	archive := ""
	if mutation == nil {
		archive = volumeAgreementFetch(harness.test, "archive-checker")
	} else if strings.HasSuffix(name, "-native") {
		archive = volumeAgreementFetch(harness.test, archiveName)
	} else {
		archive = plantedCheckerArchive(harness.test, "agreement-"+archiveName+"-checker.a", *mutation)
	}
	if !strings.HasSuffix(name, "-native") {
		return archive
	}
	sourceName := "volume-source"
	if archiveName == "released-handle" || archiveName == "released-registry" {
		sourceName = "released-source"
	}
	return volumeAgreementNative(harness, name, archive, volumeAgreementFetch(harness.test, sourceName), false)
}

type volumeAgreementSlot struct {
	once sync.Once
	path string
}

var volumeAgreementSlots sync.Map

func volumeAgreementFetch(test *testing.T, name string) string {
	value, _ := volumeAgreementSlots.LoadOrStore(name, &volumeAgreementSlot{})
	slot, isSlot := value.(*volumeAgreementSlot)
	if !isSlot {
		// Invariant: volumeAgreementFetch is the only writer of volumeAgreementSlots, and it stores only
		// *volumeAgreementSlot.
		test.Fatalf("preparation of %s: volumeAgreementSlots holds a %T, not a slot", name, value)
	}
	slot.once.Do(func() { slot.path = volumeAgreementProduct(volumeGuardPreparationHarness(test), name) })
	if slot.path == "" {
		test.Fatalf("preparation failed: %s", name)
	}
	return slot.path
}
func volumeAgreementManifest(harness *volumeGuardHarness) string {
	var paths []string
	cases := typeSymbolCases()
	for index, source := range cases {
		name := fmt.Sprintf("control-%03d.ts", index)
		if index == len(cases)-2 {
			name = "native-globals.d.ts"
		}
		if index == len(cases)-1 {
			name = "native-console.ts"
		}
		paths = append(paths, harness.write(name, source))
	}
	return harness.write("controls.manifest", strings.Join(paths, "\n")+"\n")
}
func runVolumeAgreementShard(test *testing.T, shard int) {
	keys := volumeAgreementIds(shard)
	if len(keys) == 0 {
		test.Log("own work=0s (empty hash bucket)")
		return
	}
	products := map[string]string{}
	for _, key := range keys {
		needs := []string{"oracle"}
		switch key {
		case "controls":
			needs = append(needs, "volume")
		case "controls-asan":
			needs = append(needs, "volume-asan")
		case "released-handle":
			needs = []string{"released-handle-native", "released-registry-native"}
		default:
			needs = append(needs, key+"-native")
		}
		for _, name := range needs {
			if products[name] == "" {
				products[name] = volumeAgreementFetch(test, name)
			}
		}
	}
	timeoutContext, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	started := time.Now()
	defer func() {
		test.Logf("own work=%.6fs", time.Since(started).Seconds())
		if timeoutContext.Err() != nil {
			test.Error("shard own work exceeded 60s")
		}
	}()
	harness := volumeGuardPreparationHarness(test)
	harness.deadlineContext = timeoutContext
	configuration := filepath.Join(harness.repository, "stage1/cohere/type_aware/testdata/tsconfig.json")
	manifest := volumeAgreementManifest(harness)
	sort.Strings(keys)
	for _, key := range keys {
		switch key {
		case "controls", "controls-asan":
			name := "volume"
			if key == "controls-asan" {
				name = "volume-asan"
			}
			truth := volumeGuardCompare(harness, key, products["oracle"], products[name], configuration, manifest)
			if key == "controls" {
				for _, rule := range volumeRules {
					if !bytes.Contains(truth.stdout, []byte("@typescript-eslint/"+strings.ReplaceAll(rule, "_", "-"))) {
						test.Fatalf("rule %s lacks a positive control", rule)
					}
				}
			}
		case "released-handle":
			probe := harness.write("probe.ts", "x;\n")
			got := volumeGuardRun(
				harness,
				"released-handle",
				exec.Command(products["released-handle-native"], configuration, probe),
			)
			if exit, ok := got.runError.(*exec.ExitError); !ok ||
				exit.ExitCode() != 70 ||
				string(got.stderr) != "adamic: panic: invalid or released checker handle\n" {
				test.Fatalf("released program escaped: %v %s", got.runError, got.stderr)
			}
			volumeGuardMust(
				harness,
				"released-registry",
				exec.Command(products["released-registry-native"], configuration, probe),
			)
		default:
			truth := volumeGuardMust(harness, key+"-truth", exec.Command(products["oracle"], configuration, manifest))
			got := volumeGuardMust(harness, key+"-run", exec.Command(products[key+"-native"], configuration, manifest))
			if volumeAgreementSurvivedError := volumeAgreementSurvived(
				got,
				truth,
			); volumeAgreementSurvivedError != nil {
				test.Fatalf("%s: %v", key, volumeAgreementSurvivedError)
			}
			test.Logf("%s caught at byte %d", key, firstDifference(got.stdout, truth.stdout))
		}
	}
}

func TestVolumeAgreementAndMutants_000(test *testing.T) {
	test.Parallel()
	runVolumeAgreementShard(test, 0)
}
func TestVolumeAgreementAndMutants_001(test *testing.T) {
	test.Parallel()
	runVolumeAgreementShard(test, 1)
}
func TestVolumeAgreementAndMutants_002(test *testing.T) {
	test.Parallel()
	runVolumeAgreementShard(test, 2)
}
func TestVolumeAgreementAndMutants_003(test *testing.T) {
	test.Parallel()
	runVolumeAgreementShard(test, 3)
}
func TestVolumeAgreementAndMutants_004(test *testing.T) {
	test.Parallel()
	runVolumeAgreementShard(test, 4)
}
func TestVolumeAgreementAndMutants_005(test *testing.T) {
	test.Parallel()
	runVolumeAgreementShard(test, 5)
}
func TestVolumeAgreementAndMutants_006(test *testing.T) {
	test.Parallel()
	runVolumeAgreementShard(test, 6)
}
func TestVolumeAgreementAndMutants_007(test *testing.T) {
	test.Parallel()
	runVolumeAgreementShard(test, 7)
}
func TestVolumeAgreementAndMutants_008(test *testing.T) {
	test.Parallel()
	runVolumeAgreementShard(test, 8)
}
func TestVolumeAgreementAndMutants_009(test *testing.T) {
	test.Parallel()
	runVolumeAgreementShard(test, 9)
}
func TestVolumeAgreementAndMutants_010(test *testing.T) {
	test.Parallel()
	runVolumeAgreementShard(test, 10)
}
func TestVolumeAgreementAndMutants_011(test *testing.T) {
	test.Parallel()
	runVolumeAgreementShard(test, 11)
}
func TestVolumeAgreementAndMutants_012(test *testing.T) {
	test.Parallel()
	runVolumeAgreementShard(test, 12)
}
func TestVolumeAgreementAndMutants_013(test *testing.T) {
	test.Parallel()
	runVolumeAgreementShard(test, 13)
}
func TestVolumeAgreementAndMutants_014(test *testing.T) {
	test.Parallel()
	runVolumeAgreementShard(test, 14)
}
func TestVolumeAgreementAndMutants_015(test *testing.T) {
	test.Parallel()
	runVolumeAgreementShard(test, 15)
}
func TestVolumeAgreementAndMutants_016(test *testing.T) {
	test.Parallel()
	runVolumeAgreementShard(test, 16)
}
func TestVolumeAgreementAndMutants_017(test *testing.T) {
	test.Parallel()
	runVolumeAgreementShard(test, 17)
}
func TestVolumeAgreementAndMutants_018(test *testing.T) {
	test.Parallel()
	runVolumeAgreementShard(test, 18)
}
func TestVolumeAgreementAndMutants_019(test *testing.T) {
	test.Parallel()
	runVolumeAgreementShard(test, 19)
}
func TestVolumeAgreementAndMutants_020(test *testing.T) {
	test.Parallel()
	runVolumeAgreementShard(test, 20)
}
func TestVolumeAgreementAndMutants_021(test *testing.T) {
	test.Parallel()
	runVolumeAgreementShard(test, 21)
}
func TestVolumeAgreementAndMutants_022(test *testing.T) {
	test.Parallel()
	runVolumeAgreementShard(test, 22)
}
func TestVolumeAgreementAndMutants_023(test *testing.T) {
	test.Parallel()
	runVolumeAgreementShard(test, 23)
}
func TestVolumeAgreementAndMutants_024(test *testing.T) {
	test.Parallel()
	runVolumeAgreementShard(test, 24)
}
func TestVolumeAgreementAndMutants_025(test *testing.T) {
	test.Parallel()
	runVolumeAgreementShard(test, 25)
}
func TestVolumeAgreementAndMutants_026(test *testing.T) {
	test.Parallel()
	runVolumeAgreementShard(test, 26)
}
func TestVolumeAgreementAndMutants_027(test *testing.T) {
	test.Parallel()
	runVolumeAgreementShard(test, 27)
}
func TestVolumeAgreementAndMutants_028(test *testing.T) {
	test.Parallel()
	runVolumeAgreementShard(test, 28)
}
func TestVolumeAgreementAndMutants_029(test *testing.T) {
	test.Parallel()
	runVolumeAgreementShard(test, 29)
}
func TestVolumeAgreementAndMutants_030(test *testing.T) {
	test.Parallel()
	runVolumeAgreementShard(test, 30)
}
func TestVolumeAgreementAndMutants_031(test *testing.T) {
	test.Parallel()
	runVolumeAgreementShard(test, 31)
}
