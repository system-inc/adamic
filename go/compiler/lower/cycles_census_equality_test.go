// Frozen census reader uses the same pinned records with the full base scanning finder.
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
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"
)

func scanProgramRegionCensus(test *testing.T, indexed bool) []byte {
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
	finder := &scanCycleFinder{lowering: analysis, where: map[*checker.Type]*ast.Node{}}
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

// cycleScanningCensusInputs key the census the scanning finder makes of the corpus.
func cycleScanningCensusInputs(test *testing.T) build_cache.Inputs {
	test.Helper()
	// Reads: adamic/language/source.json
	// Reads: go/tests/oracle/testdata/program_region/parse_manifest.json
	// compiler_inputs.Lowering names go/compiler and go/internal whole, so an edit to any file there moves the product.
	// Reads: go/compiler/*
	// Reads: go/internal/*
	// It names go.work and folders of cohere too, and a folder in a submodule is held by the submodule's commit alone.
	// Reads: go.work
	// Reads: libraries/cohere
	return programRegionHolding(test, build_cache.Inputs{Name: "cycle-scanning-census", Files: append(
		compiler_inputs.Lowering(),
		"go/tests/oracle/testdata/program_region/census.csv",
		"adamic/language/source.json",
		"go/tests/oracle/testdata/program_region/parse_manifest.json",
	),
		Modules: build_cache.DeclaredModules(compiler_inputs.LoweringModules())})
}

func cycleScanningCensusProduct(test *testing.T) string {
	test.Helper()
	return build_cache.Product(test, cycleScanningCensusInputs(test), func(directory string) error {
		return os.WriteFile(filepath.Join(directory, "membership.csv"), scanProgramRegionCensus(test, true), 0o600)
	})
}
func TestProduct_CycleScanningCensus(test *testing.T) {
	test.Parallel()
	cycleScanningCensusProduct(test)
}
func TestCycleFinderCensusEquality(test *testing.T) {
	test.Parallel()
	before, readError := os.ReadFile(filepath.Join(cycleScanningCensusProduct(test), "membership.csv"))
	if readError != nil {
		test.Fatal(readError)
	}
	after, readError := os.ReadFile(filepath.Join(programRegionCensusProduct(test, true), "membership.csv"))
	if readError != nil {
		test.Fatal(readError)
	}
	if !bytes.Equal(before, after) {
		test.Fatalf("pinned 1685-record census differs\nscanning:\n%s\nindexed:\n%s", before, after)
	}
	test.Log("all 1685 pinned census membership and refusal rows match byte for byte")
}
