package lower

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/bundled"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/microsoft/TypeScript/tsc/shim/compiler"
	"github.com/microsoft/TypeScript/tsc/shim/core"
	"github.com/microsoft/TypeScript/tsc/shim/scanner"
	"github.com/microsoft/TypeScript/tsc/shim/tsoptions"
	"github.com/microsoft/TypeScript/tsc/shim/tspath"
	"github.com/microsoft/TypeScript/tsc/shim/vfs/osvfs"
	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/compiler_inputs"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/internal/program_source"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"
)

// Compiler's reading is an independent comparison, never a membership override.
var programCompilerContainerReading = map[string]string{
	"K24": "in region", "K67": "in region", "K85": "in region", "K86": "in region", "K118": "in region",
	"K109": "in region", "K116": "in region", "K117": "in region", "K130": "in region", "K131": "in region",
	"K60": "counted", "K144": "counted", "K90": "counted", "K91": "counted",
}

func programRegionCensus(test *testing.T, indexed bool) []byte {
	test.Helper()
	root := programRegionSource(test)
	input, openError := os.Open("../../tests/oracle/testdata/program_region/census.csv")
	if openError != nil {
		test.Fatal(openError)
	}
	records, readAllError := csv.NewReader(input).ReadAll()
	if closeError := input.Close(); closeError != nil {
		test.Fatal(closeError)
	}
	if readAllError != nil {
		test.Fatal(readAllError)
	}
	if len(records) != 1686 {
		test.Fatalf("inventory records %d", len(records)-1)
	}
	roots := []tspath.RootedFilePath{}
	walkError := filepath.WalkDir(filepath.Join(
		root,
		"src/compiler",
	), func(path string, entry fs.DirEntry, pathError error) error {
		if pathError != nil {
			return pathError
		}
		if !entry.IsDir() && strings.HasSuffix(path, ".ts") {
			roots = append(roots, tspath.RootedFilePathFromAbsolute(filepath.ToSlash(path)))
		}
		return nil
	})
	if walkError != nil {
		test.Fatal(walkError)
	}
	fileSystem := bundled.WrapFS(osvfs.FS())
	options := &core.CompilerOptions{
		Strict:           core.TSTrue,
		Module:           core.ModuleKindESNext,
		ModuleResolution: core.ModuleResolutionKindBundler,
		Target:           core.ScriptTargetESNext,
		NoEmit:           core.TSTrue,
		Types:            []string{},
	}
	configuration := tsoptions.NewParsedCommandLine(
		options,
		roots,
		nil,
		tspath.RootedDirectoryPathFromAbsolute(filepath.ToSlash(root)),
		fileSystem.CaseSensitivity(),
	)
	sourceProgram, newProgramError := compiler.NewProgram(context.Background(), compiler.ProgramOptions{
		Config:         configuration,
		Host:           compiler.NewCachedFSCompilerHost(fileSystem, bundled.LibPath(), nil, nil, nil),
		SingleThreaded: core.TSTrue,
	})
	if newProgramError != nil {
		test.Fatal(newProgramError)
	}
	entry := sourceProgram.GetSourceFile(roots[0])
	if entry == nil {
		test.Fatal("entry missing")
	}
	typeChecker, release := sourceProgram.GetTypeCheckerForFile(context.Background(), entry)
	defer release()
	analysis := &lowering{checker: typeChecker, result: &ir.Program{}, this: -1, functionIndex: -1}
	finder := &cycleFinder{lowering: analysis, where: map[*checker.Type]*ast.Node{}}
	type property struct {
		node         *ast.Node
		holder, slot *checker.Type
	}
	properties := map[string][]property{}
	for _, file := range sourceProgram.GetSourceFiles() {
		relative, relativePathError := filepath.Rel(filepath.Join(root, "src/compiler"), file.FileName().AsString())
		if relativePathError != nil || strings.HasPrefix(relative, "..") {
			continue
		}
		relative = filepath.ToSlash(relative)
		var visit ast.Visitor
		visit = func(node *ast.Node) bool {
			if node.Kind == ast.KindPropertySignature ||
				node.Kind == ast.KindPropertyDeclaration ||
				node.Kind == ast.KindMethodSignature ||
				node.Kind == ast.KindMethodDeclaration ||
				node.Kind == ast.KindGetAccessor {
				name := node.Name()
				if name != nil && (ast.IsIdentifier(name) ||
					name.Kind == ast.KindStringLiteral ||
					name.Kind == ast.KindNumericLiteral) {
					position := scanner.GetTokenPosOfNode(name, file, false)
					line := strings.Count(file.Text()[:position], "\n") + 1
					slot := typeChecker.GetTypeAtLocation(name)
					holder := typeChecker.GetTypeAtLocation(node.Parent)
					if node.Parent.Name() != nil && (node.Parent.Kind == ast.KindInterfaceDeclaration ||
						node.Parent.Kind == ast.KindClassDeclaration) {
						holder = typeChecker.GetDeclaredTypeOfSymbol(
							typeChecker.GetSymbolAtLocation(node.Parent.Name()),
						)
					}
					key := fmt.Sprintf("%s:%d:%s", relative, line, name.Text())
					properties[key] = append(properties[key], property{node, holder, slot})
				}
			}
			return node.ForEachChild(visit)
		}
		file.AsNode().ForEachChild(visit)
	}
	site := regexp.MustCompile(`\[([^\]]+):(\d+)\]`)
	inputs := make([]property, len(records)-1)
	for index, row := range records[1:] {
		if strings.HasPrefix(row[0], "K") {
			continue
		}
		location := site.FindStringSubmatch(row[2])
		if location == nil {
			test.Fatalf("no site for %s", row[0])
		}
		name := strings.Trim(row[1][strings.LastIndex(row[1], ".")+1:], "\"'")
		candidates := properties[location[1]+":"+location[2]+":"+name]
		if len(candidates) == 0 {
			test.Fatalf("pinned declared slot missing: %s %s", row[0], row[1])
		}
		chosen := candidates[0]
		// A shared physical line can carry anonymous refinements. Their source holder
		// is used directly; we do not replace it with a named broad view from the witness.
		inputs[index] = chosen
		finder.use(chosen.holder, chosen.node)
		finder.use(chosen.slot, chosen.node)
	}
	// Resolve instantiated container schemas at actual source declaration/allocation
	// sites as well as through fields. Private/local types need not be exported.
	wanted := map[string]bool{}
	resolvedContainers := map[string]*checker.Type{}
	for _, row := range records[1:] {
		if strings.HasPrefix(row[0], "K") {
			wanted[programCensusTypeLabel(strings.ReplaceAll(row[1], "&#124;", "|"))] = true
		}
	}
	for _, file := range sourceProgram.GetSourceFiles() {
		relative, relativePathError := filepath.Rel(filepath.Join(root, "src/compiler"), file.FileName().AsString())
		if relativePathError != nil || strings.HasPrefix(relative, "..") {
			continue
		}
		var visit ast.Visitor
		visit = func(node *ast.Node) bool {
			var proven *checker.Type
			if node.Kind == ast.KindVariableDeclaration ||
				node.Kind == ast.KindParameter ||
				node.Kind == ast.KindTypeAliasDeclaration {
				if node.Name() != nil && ast.IsIdentifier(node.Name()) {
					proven = typeChecker.GetTypeAtLocation(node.Name())
				}
			} else if ast.IsTypeNode(node) ||
				node.Kind == ast.KindNewExpression ||
				node.Kind == ast.KindArrayLiteralExpression {
				proven = typeChecker.GetTypeAtLocation(node)
			}
			if proven != nil {
				label := typeChecker.TypeToStringEx(proven, nil, checker.TypeFormatFlagsNoTruncation, nil)
				if wanted[programCensusTypeLabel(label)] {
					resolvedContainers[programCensusTypeLabel(label)] = proven
					finder.use(proven, node)
				}
			}
			return node.ForEachChild(visit)
		}
		file.AsNode().ForEachChild(visit)
	}
	started := time.Now()
	selected := finder.programRegionSelectionMode(indexed)
	test.Logf("selection indexed=%t: %.6f seconds", indexed, time.Since(started).Seconds())
	labels := map[string]*checker.Type{}
	format := func(proven *checker.Type) string {
		return typeChecker.TypeToStringEx(proven, nil, checker.TypeFormatFlagsNoTruncation, nil)
	}
	candidates := []*checker.Type{}
	for proven := range finder.where {
		candidates = append(candidates, proven)
	}
	sort.Slice(candidates, func(left, right int) bool { return candidates[left].Id() < candidates[right].Id() })
	for _, proven := range candidates {
		labels[programCensusTypeLabel(format(proven))] = proven
		expanded := typeChecker.TypeToStringEx(
			proven,
			nil,
			checker.TypeFormatFlagsNoTruncation|checker.TypeFormatFlagsInTypeAlias,
			nil,
		)
		labels[programCensusTypeLabel(expanded)] = proven
	}
	for label, proven := range resolvedContainers {
		labels[label] = proven
	}
	var output bytes.Buffer
	writer := csv.NewWriter(&output)
	if writeError := writer.Write(
		[]string{"record_id", "declared_type", "in_region_or_counted", "why", "slot_type"},
	); writeError != nil {
		test.Fatal(writeError)
	}
	seen := map[string]bool{}
	in, unresolved, waiting := 0, 0, 0
	for index, row := range records[1:] {
		if seen[row[0]] {
			test.Fatalf("duplicate %s", row[0])
		}
		seen[row[0]] = true
		candidate := inputs[index].holder
		slotType := ""
		var declared string
		why := "outside the owning-field SCC of the provisional declaration graph"
		if candidate != nil {
			declared = format(candidate)
			slotType = format(inputs[index].slot)
		} else {
			declared = strings.ReplaceAll(row[1], "&#124;", "|")
			candidate = labels[programCensusTypeLabel(declared)]
			// Census K131 alpha-renames PrivateEnvironment's TEntry while
			// substituting it through LexicalEnvironment<TPrivateEntry>. Both
			// identities have the same concrete Node key and unknown value;
			// use that checker schema without inventing a concrete value type.
			if candidate == nil && regexp.MustCompile(`^Map<Node, T[A-Za-z0-9_]+>$`).MatchString(declared) {
				for _, actual := range resolvedContainers {
					arguments := typeChecker.GetTypeArguments(actual)
					if analysis.isLibraryType(actual, "Map") &&
						len(arguments) == 2 &&
						format(arguments[0]) == "Node" &&
						arguments[1].Flags()&checker.TypeFlagsTypeParameter != 0 {
						candidate = actual
						break
					}
				}
			}
			if candidate == nil {
				unresolved++
				why = "no concrete identity in declaration-only graph; keep counted pending lowered generic/capture/container identity"
			}
		}
		membership := "counted"
		if candidate != nil {
			switch {
			case finder.programContainer(candidate):
				why = "allocation-site container rule; no selected element/key/value; stays counted"
				if finder.template(candidate) {
					why += "; waiting for concrete allocation-site type"
				}
				if finder.programContainerMember(candidate, selected) {
					membership = "in region"
					in++
					why = "allocation-site container rule; selected element/key/value; region member"
				}
			case finder.template(candidate):
				waiting++
				why = "uninstantiated generic/any declaration; keep counted pending concrete allocation-site type"
			case finder.programScalarStorage(candidate):
				why = "scalar scratch storage; no owned graph elements"
			case selected[cycleNode{proven: candidate}] &&
				!finder.weak(candidate) &&
				!analysis.isLibraryType(candidate, "Promise"):
				membership = "in region"
				in++
				why = "owning-field SCC selected by programRegionSelection; declaration audit has no lowered capture cells"
			}
		}
		if expected, reviewed := programCompilerContainerReading[row[0]]; reviewed {
			if candidate == nil {
				test.Fatalf("reviewed container %s still unresolved", row[0])
			}
			if membership != expected {
				why += "; differs from compiler reading (" + expected + "); provisional structural SCC selection"
				test.Logf("compiler reading differs: %s got %s want %s (%s)", row[0], membership, expected, declared)
				if row[0] == "K60" || row[0] == "K144" {
					test.Fatal("ruled scalar container became a member")
				}
			}
		}
		if writeError := writer.Write([]string{row[0], declared, membership, why, slotType}); writeError != nil {
			test.Fatal(writeError)
		}
	}
	if waiting != 77 {
		test.Fatalf("uninstantiated declarations waiting: %d, want 77", waiting)
	}
	writer.Flush()
	if writerError := writer.Error(); writerError != nil {
		test.Fatal(writerError)
	}
	if len(seen) != 1685 {
		test.Fatal("record omitted")
	}
	// Independent anchors make missing/changed input records visible.
	required := []string{"D11", "D633", "D634", "D708", "D938", "K15", "K69"}
	sort.Strings(required)
	for _, id := range required {
		if !seen[id] {
			test.Fatalf("required census record missing: %s", id)
		}
	}
	return output.Bytes()
}

// Checker output orders union constituents and spells readonly arrays differently
// from the stock census. Canonicalize display only; retain checker identities for
// selection, and do not synthesize missing types or substitute record-specific flags.
func programCensusTypeLabel(label string) string {
	display := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(label), "readonly "))
	if strings.HasSuffix(display, "[]") {
		return "(" + programCensusTypeLabel(strings.TrimSuffix(display, "[]")) + ")[]"
	}
	if strings.HasPrefix(display, "(") && strings.HasSuffix(display, ")") {
		display = display[1 : len(display)-1]
	}
	depth, start := 0, 0
	parts := []string{}
	for index, character := range display {
		switch character {
		case '(', '[', '{', '<':
			depth++
		case ')', ']', '}', '>':
			if depth > 0 {
				depth--
			}
		case '|':
			if depth == 0 {
				parts = append(parts, programCensusTypeLabel(display[start:index]))
				start = index + 1
			}
		}
	}
	if len(parts) != 0 {
		parts = append(parts, programCensusTypeLabel(display[start:]))
		sort.Strings(parts)
		return strings.Join(parts, "|")
	}
	// Normalize unions within generic arguments too (e.g. SourceFile | Bundle).
	for start := 0; start < len(display); start++ {
		if display[start] != '<' {
			continue
		}
		depth, end := 1, start+1
		for ; end < len(display) && depth != 0; end++ {
			if display[end] == '<' {
				depth++
			}
			if display[end] == '>' {
				depth--
			}
		}
		if depth != 0 {
			break
		}
		inside := display[start+1 : end-1]
		// Normalize each argument; commas in nested generics must stay nested.
		arguments, begin, nesting := []string{}, 0, 0
		for index, character := range inside {
			switch character {
			case '<', '(', '[', '{':
				nesting++
			case '>', ')', ']', '}':
				if nesting > 0 {
					nesting--
				}
			case ',':
				if nesting == 0 {
					arguments = append(arguments, programCensusTypeLabel(inside[begin:index]))
					begin = index + 1
				}
			}
		}
		arguments = append(arguments, programCensusTypeLabel(inside[begin:]))
		replacement := "<" + strings.Join(arguments, ",") + ">"
		display = display[:start] + replacement + display[end:]
		start += len(replacement) - 1
	}
	return strings.Join(strings.Fields(display), "")
}
func programRegionSource(test *testing.T) string {
	test.Helper()
	inputs, build := program_source.Request(test, "../../..")
	return build_cache.BuiltElsewhere(
		test,
		"the pinned tsc corpus",
		inputs,
		"go/tests/oracle.TestProduct_ProgramTscSource",
		build,
	)
}

// programRegionHolding is inputs holding the corpus's key, for a census: its build reads the corpus programRegionSource
// finds, whose pin and generator nothing else in a census's key names.
func programRegionHolding(test *testing.T, inputs build_cache.Inputs) build_cache.Inputs {
	test.Helper()
	held, holdingError := build_cache.HoldingProducts(
		build_cache.Absolute("<repository>"),
		inputs,
		program_source.Inputs(test, "../../.."),
	)
	if holdingError != nil {
		test.Fatal(holdingError)
	}
	return held
}

// Mutant: the corpus not held, and no flag of either census names its key.
func TestEachCensusHoldsTheKeyOfTheCorpusItReads(test *testing.T) {
	test.Parallel()
	corpus := program_source.Inputs(test, "../../..")
	key, keyError := build_cache.Key(build_cache.Absolute("<repository>"), corpus)
	if keyError != nil {
		test.Fatal(keyError)
	}
	for _, inputs := range []build_cache.Inputs{
		cycleScanningCensusInputs(test),
		programRegionCensusInputs(test, true),
	} {
		if !slices.Contains(inputs.Flags, "product "+corpus.Name+" "+key) {
			test.Errorf("%s doesn't hold the key of %s, which its build reads", inputs.Name, corpus.Name)
		}
	}
}

// programRegionCensusInputs key a census of the corpus, its regions found by index or pairwise.
func programRegionCensusInputs(test *testing.T, indexed bool) build_cache.Inputs {
	test.Helper()
	// compiler_inputs.Lowering names go/compiler and go/internal whole, so an edit to any file there moves the product.
	// Reads: go/compiler/*
	// Reads: go/internal/*
	// It names go.work and folders of cohere too, and a folder in a submodule is held by the submodule's commit alone.
	// Reads: go.work
	// Reads: libraries/cohere
	return programRegionHolding(test, build_cache.Inputs{
		Name: fmt.Sprint("program-region-census-", indexed),
		Files: append(
			compiler_inputs.Lowering(),
			"go/tests/oracle/testdata/program_region/census.csv",
			"adamic/language/source.json",
			"go/tests/oracle/testdata/program_region/parse_manifest.json",
		),
		Modules: build_cache.DeclaredModules(compiler_inputs.LoweringModules()),
	})
}

func programRegionCensusProduct(test *testing.T, indexed bool) string {
	test.Helper()
	return build_cache.Product(test, programRegionCensusInputs(test, indexed), func(directory string) error {
		return os.WriteFile(path.Join(directory, "membership.csv"), programRegionCensus(test, indexed), 0o600)
	})
}
func TestProduct_ProgramRegionCensusIndexed(test *testing.T) {
	test.Parallel()
	programRegionCensusProduct(test, true)
}
func TestProduct_ProgramRegionCensusPairwise(test *testing.T) {
	test.Parallel()
	programRegionCensusProduct(test, false)
}
func TestProgramRegionCensusMembership(test *testing.T) {
	test.Parallel()
	indexed, readError := os.ReadFile(path.Join(programRegionCensusProduct(test, true), "membership.csv"))
	if readError != nil {
		test.Fatal(readError)
	}
	pairwise, readError := os.ReadFile(path.Join(programRegionCensusProduct(test, false), "membership.csv"))
	if readError != nil {
		test.Fatal(readError)
	}
	if !bytes.Equal(indexed, pairwise) {
		test.Fatal("indexed and pairwise membership differ")
	}
}
