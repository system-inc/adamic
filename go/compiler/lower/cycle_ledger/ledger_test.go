package cycle_ledger

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/bundled"
	"github.com/microsoft/TypeScript/tsc/shim/compiler"
	"github.com/microsoft/TypeScript/tsc/shim/core"
	"github.com/microsoft/TypeScript/tsc/shim/scanner"
	"github.com/microsoft/TypeScript/tsc/shim/tsoptions"
	"github.com/microsoft/TypeScript/tsc/shim/tspath"
	"github.com/microsoft/TypeScript/tsc/shim/vfs/osvfs"

	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/compiler/toolchain"
	"github.com/system-inc/cohere/rule_runner"
)

// TestOriginalCycleLedger measures binding-initialization obligations on the pinned
// original source. It does not claim that unrelated tsc features lower natively.
func TestOriginalCycleLedger(test *testing.T) {
	test.Parallel()
	root := os.Getenv("ADAMIC_CYCLE_LEDGER_ROOT")
	if root == "" {
		test.Skip("set ADAMIC_CYCLE_LEDGER_ROOT to pristine TypeScript 6.0.3 with generated diagnostics")
	}
	pin, outputError := toolchain.GitCommand("-C", root, "rev-parse", "HEAD").Output()
	if outputError != nil || strings.TrimSpace(string(pin)) != "050880ce59e30b356b686bd3144efe24f875ebc8" {
		test.Fatalf("original source pin: %s %v", pin, outputError)
	}
	entry := tspath.RootedFilePathFromAbsolute(filepath.ToSlash(filepath.Join(root, "src/tsc/tsc.ts")))
	fs := bundled.WrapFS(osvfs.FS())
	options := &core.CompilerOptions{
		Module:               core.ModuleKindESNext,
		ModuleResolution:     core.ModuleResolutionKindBundler,
		Target:               core.ScriptTargetESNext,
		VerbatimModuleSyntax: core.TSTrue,
		NoEmit:               core.TSTrue,
	}
	configuration := tsoptions.NewParsedCommandLine(
		options,
		[]tspath.RootedFilePath{entry},
		nil,
		tspath.RootedDirectoryPathFromAbsolute(filepath.ToSlash(root)),
		fs.CaseSensitivity(),
	)
	program, newProgramError := compiler.NewProgram(context.Background(), compiler.ProgramOptions{
		Config:         configuration,
		Host:           compiler.NewCachedFSCompilerHost(fs, bundled.LibPath(), nil, nil, nil),
		SingleThreaded: core.TSTrue,
	})
	if newProgramError != nil {
		test.Fatal(newProgramError)
	}
	source := program.GetSourceFile(entry)
	if source == nil {
		test.Fatal("entry not loaded")
	}
	typeChecker, release := program.GetTypeCheckerForFile(context.Background(), source)
	defer release()
	modules, cyclic := lower.EsmModuleOrder(typeChecker, source)
	if !cyclic {
		test.Fatal("original program lost its import cycle")
	}
	findings, runRuleError := rule_runner.RunRule(
		program,
		typeChecker,
		modules,
		"nexus/correctness-no-import-cycle-load-time-read",
	)
	if runRuleError != nil {
		test.Fatal(runRuleError)
	}
	for index := range findings {
		findings[index].File = strings.TrimPrefix(findings[index].File, filepath.ToSlash(root)+"/")
	}
	if len(findings) == 0 {
		test.Fatal("public rule produced no findings on the pinned firing source")
	}
	provenModuleReads := lower.ProvenModuleReads(typeChecker, modules)
	relative := func(file *ast.SourceFile) string {
		path, relativePathError := filepath.Rel(root, file.FileName().AsString())
		if relativePathError != nil {
			test.Fatal(relativePathError)
		}
		return filepath.ToSlash(path)
	}
	location := func(file *ast.SourceFile, node *ast.Node) string {
		line, column := scanner.GetLineAndCharacterOfPosition(file, scanner.GetTokenPosOfNode(node, file, false))
		return fmt.Sprintf("%s:%d:%d", relative(file), line+1, column+1)
	}
	type site struct{ Decision, Reason, Provider, Declaration string }
	sites := map[string]site{}
	order := []string{}
	for _, file := range modules {
		order = append(order, relative(file))
		var visit func(*ast.Node) bool
		visit = func(node *ast.Node) bool {
			if ast.IsIdentifier(node) {
				symbol := typeChecker.GetSymbolAtLocation(node)
				if node.Parent != nil && ast.IsShorthandPropertyAssignment(node.Parent) {
					symbol = typeChecker.GetShorthandAssignmentValueSymbol(node.Parent)
				}
				if symbol != nil {
					symbol = typeChecker.SkipAlias(symbol)
					if symbol != nil && symbol.ValueDeclaration() != nil {
						declaration := symbol.ValueDeclaration()
						provider := ast.GetSourceFileOfNode(declaration)
						if provider != nil && !provider.IsDeclarationFile {
							decision, reason := "checked", "not proven at this source site; retain runtime TDZ fallback"
							if provenModuleReads[node] {
								decision, reason = "proven", "provider completes before this module's direct read"
							}
							if declaration.Kind == ast.KindFunctionDeclaration &&
								declaration.Parent != nil &&
								declaration.Parent.Kind == ast.KindSourceFile {
								decision, reason = "proven", "module function declaration is hoisted"
							}
							sites[location(file, node)+"|"+node.Text()] = site{
								decision,
								reason,
								relative(provider),
								location(provider, declaration),
							}
						}
					}
				}
			}
			node.ForEachChild(visit)
			return false
		}
		visit(file.AsNode())
	}
	// Reads: go/tests/typescript/fixtures/cycles/ledger.json
	// Reads: go/tests/typescript/fixtures/cycles/order.json
	// Reads: go/tests/typescript/fixtures/cycles/trace.json.gz
	bucket := filepath.Join("..", "..", "..", "tests", "typescript", "fixtures", "cycles")
	input, openError := os.Open(filepath.Join(bucket, "trace.json.gz"))
	if openError != nil {
		test.Fatal(openError)
	}
	defer func() {
		if closeError := input.Close(); closeError != nil {
			test.Error(closeError)
		}
	}()
	compressed, gzipError := gzip.NewReader(input)
	if gzipError != nil {
		test.Fatal(gzipError)
	}
	defer func() {
		if closeError := compressed.Close(); closeError != nil {
			test.Error(closeError)
		}
	}()
	traceData, readError := io.ReadAll(compressed)
	if readError != nil {
		test.Fatal(readError)
	}
	var trace struct {
		Reads []struct{ Location, Binding, Statement, Provider, Declaration string }
	}
	if decodeError := json.Unmarshal(traceData, &trace); decodeError != nil {
		test.Fatal(decodeError)
	}
	var ledger struct {
		Statements []struct {
			Statement string
			Bindings  []struct {
				Binding, Provider, Declaration string
				ReadLocations                  []string
			}
		}
	}
	data, readError := os.ReadFile(filepath.Join(bucket, "ledger.json"))
	if readError != nil {
		test.Fatal(readError)
	}
	if decodeError := json.Unmarshal(data, &ledger); decodeError != nil {
		test.Fatal(decodeError)
	}
	counts := map[string]int{"refused": 0, "checked": 0, "proven": 0}
	statementCounts := map[string]int{"refused": 0, "checked": 0, "proven": 0}
	classified := []map[string]any{}
	rowDecisions := map[string]string{}
	classify := func(loc, binding, provider, declaration string) site {
		result, ok := sites[loc+"|"+binding]
		if !ok {
			test.Fatalf("source read not resolved: %s %s", loc, binding)
		}
		if result.Provider != provider || result.Declaration != declaration {
			test.Fatalf(
				"source identity differs: %s %s: %+v; ledger %s %s",
				loc,
				binding,
				result,
				provider,
				declaration,
			)
		}
		return result
	}
	for _, read := range trace.Reads {
		if !strings.HasPrefix(read.Statement, "src/compiler/") || strings.Contains(read.Statement, ".generated.ts:") {
			continue
		}
		result := classify(read.Location, read.Binding, read.Provider, read.Declaration)
		counts[result.Decision]++
		if rowDecisions[read.Statement] != "checked" {
			rowDecisions[read.Statement] = result.Decision
		}
		classified = append(classified, map[string]any{
			"statement": read.Statement,
			"location":  read.Location,
			"binding":   read.Binding,
			"decision":  result.Decision,
			"reason":    result.Reason,
		})
	}
	for _, row := range ledger.Statements {
		if rowDecisions[row.Statement] == "" {
			for _, binding := range row.Bindings {
				for _, loc := range binding.ReadLocations {
					result := classify(loc, binding.Binding, binding.Provider, binding.Declaration)
					if rowDecisions[row.Statement] != "checked" {
						rowDecisions[row.Statement] = result.Decision
					}
				}
			}
		}
		decision := rowDecisions[row.Statement]
		if decision == "" {
			test.Fatalf("unclassified statement %s", row.Statement)
		}
		statementCounts[decision]++
	}
	if len(classified) != 914 || len(rowDecisions) != 58 {
		test.Fatalf("ledger totals: %d reads %d statements", len(classified), len(rowDecisions))
	}
	referenceData, readError := os.ReadFile(filepath.Join(bucket, "order.json"))
	if readError != nil {
		test.Fatal(readError)
	}
	var reference struct{ Order []string }
	if decodeError := json.Unmarshal(referenceData, &reference); decodeError != nil {
		test.Fatal(decodeError)
	}
	if strings.Join(order, "\n") != strings.Join(reference.Order, "\n") {
		test.Fatal("compiler ESM order differs from independently verified Node order")
	}
	output := map[string]any{
		"sourceCommit":       strings.TrimSpace(string(pin)),
		"entry":              "src/tsc/tsc.ts",
		"moduleOrder":        order,
		"ruleFindings":       findings,
		"readCounts":         counts,
		"statementCounts":    statementCounts,
		"statementDecisions": rowDecisions,
		"reads":              classified,
		"scope":              "Source binding-initialization proof/check obligations, not a full native tsc build. Statement decisions cover bounded ledger reads, not unexecuted branches.",
	}
	encoded, encodeError := json.MarshalIndent(output, "", "  ")
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	destination := os.Getenv("ADAMIC_CYCLE_LEDGER_OUTPUT")
	if destination == "" {
		test.Fatal("set ADAMIC_CYCLE_LEDGER_OUTPUT")
	}
	if writeError := os.WriteFile(destination, append(encoded, '\n'), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	test.Logf("statements=%v reads=%v findings=%d", statementCounts, counts, len(findings))
}
