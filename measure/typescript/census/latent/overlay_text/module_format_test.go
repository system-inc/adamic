package overlay_text

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// The sole known build-setting difference: independent units still use the
// conservative nil key. Resolving elementKey is a separate filed task.
var knownLoweringSettingExceptions = []string{"elementKey"}

// Context fields (program, checker, entry, plan, cycleTypes) belong to each
// attempt. This guard checks the declared build settings, rather than equating
// independent-unit context with production's whole-program context.
func loweringSettings(source, function string) (map[string]string, error) {
	file, parseFileError := parser.ParseFile(token.NewFileSet(), "lowering.go", source, 0)
	if parseFileError != nil {
		return nil, parseFileError
	}
	var scope ast.Node = file
	if function != "" {
		scope = nil
		for _, decl := range file.Decls {
			if declared, ok := decl.(*ast.FuncDecl); ok && declared.Name.Name == function {
				scope = declared.Body
			}
		}
		if scope == nil {
			return nil, fmt.Errorf("missing %s", function)
		}
	}
	var literals []*ast.CompositeLit
	ast.Inspect(scope, func(node ast.Node) bool {
		if lit, ok := node.(*ast.CompositeLit); ok {
			if ident, ok := lit.Type.(*ast.Ident); ok && ident.Name == "lowering" {
				literals = append(literals, lit)
			}
		}
		return true
	})
	if len(literals) != 1 {
		return nil, fmt.Errorf("want one lowering literal, got %d", len(literals))
	}
	fields := map[string]ast.Expr{}
	for _, entry := range literals[0].Elts {
		pair, ok := entry.(*ast.KeyValueExpr)
		if !ok {
			return nil, fmt.Errorf("unkeyed lowering field")
		}
		key, ok := pair.Key.(*ast.Ident)
		if !ok {
			return nil, fmt.Errorf("invalid lowering field")
		}
		fields[key.Name] = pair.Value
	}
	// Production sets some fields after its literal. Read every direct field
	// assignment in this function, including those following the deferred hook.
	if function != "" {
		ast.Inspect(scope, func(node ast.Node) bool {
			assignment, ok := node.(*ast.AssignStmt)
			if !ok || assignment.Tok != token.ASSIGN || len(assignment.Lhs) != len(assignment.Rhs) {
				return true
			}
			for index, target := range assignment.Lhs {
				field, ok := target.(*ast.SelectorExpr)
				if !ok {
					continue
				}
				owner, ok := field.X.(*ast.Ident)
				if ok && owner.Name == "lowering" {
					fields[field.Sel.Name] = assignment.Rhs[index]
				}
			}
			return true
		})
	}
	result := map[string]string{}
	for _, key := range []string{"moduleFormat", "elementKey"} {
		value, exists := fields[key]
		if !exists {
			continue
		}
		var text bytes.Buffer
		if nodeError := format.Node(&text, token.NewFileSet(), value); nodeError != nil {
			return nil, nodeError
		}
		setting := text.String()
		if key == "moduleFormat" &&
			setting == "module_format.Resolve(ModuleFormatCommonJsBundle, ModuleFormatEcmaScript)" {
			setting = "moduleFormat"
		}
		result[key] = setting
	}
	return result, nil
}

func moduleFormatGap(production, census string) error {
	if !reflect.DeepEqual(knownLoweringSettingExceptions, []string{"elementKey"}) {
		return fmt.Errorf("known exceptions must remain exactly elementKey")
	}
	productionSettings, loweringSettingsError := loweringSettings(production, "lowerWithElementKey")
	if loweringSettingsError != nil {
		return loweringSettingsError
	}
	censusSettings, loweringSettingsError := loweringSettings(census, "")
	if loweringSettingsError != nil {
		return loweringSettingsError
	}
	if productionSettings["elementKey"] != "key" || censusSettings["elementKey"] != "" {
		return fmt.Errorf("elementKey exception changed; resolve the filed task and remove the exception")
	}
	for _, exception := range knownLoweringSettingExceptions {
		delete(productionSettings, exception)
		delete(censusSettings, exception)
	}
	if productionSettings["moduleFormat"] != "moduleFormat" || !reflect.DeepEqual(productionSettings, censusSettings) {
		return fmt.Errorf(
			"moduleFormat build settings disagree: production %v, latent %v",
			productionSettings,
			censusSettings,
		)
	}
	return nil
}

func TestLatentModuleFormatMatchesProduction(test *testing.T) {
	test.Parallel()
	// Reads: compiler/lower/*.go
	production := readMainLowerDeclaring(test, "", "lowerWithElementKey")
	census, readError := os.ReadFile("../units.go.txt")
	if readError != nil {
		test.Fatal(readError)
	}
	if moduleFormatGapError := moduleFormatGap(production, string(census)); moduleFormatGapError != nil {
		test.Fatal(moduleFormatGapError)
	}
}

func TestLatentModuleFormatOmissionMutant(test *testing.T) {
	test.Parallel()
	// Reads: compiler/lower/*.go
	production := readMainLowerDeclaring(test, "", "lowerWithElementKey")
	census, readError := os.ReadFile("../units.go.txt")
	if readError != nil {
		test.Fatal(readError)
	}
	mutant := strings.Replace(
		string(census),
		"moduleFormat: module_format.Resolve(ModuleFormatCommonJsBundle, ModuleFormatEcmaScript), ",
		"",
		1,
	)
	if mutant == string(census) {
		test.Fatal("mutant did not change literal")
	}
	if moduleFormatGapError := moduleFormatGap(
		production,
		mutant,
	); moduleFormatGapError == nil || !strings.Contains(moduleFormatGapError.Error(), "moduleFormat") {
		test.Fatalf("omission mutant survived: %v", moduleFormatGapError)
	}
}

func TestProductionModuleFormatAssignmentOmissionMutant(test *testing.T) {
	test.Parallel()
	// Reads: compiler/lower/*.go
	production := readMainLowerDeclaring(test, "", "lowerWithElementKey")
	census, readError := os.ReadFile("../units.go.txt")
	if readError != nil {
		test.Fatal(readError)
	}
	mutant := strings.Replace(production, "\tlowering.moduleFormat = moduleFormat\n", "", 1)
	if mutant == production {
		test.Fatal("mutant did not delete production assignment")
	}
	if moduleFormatGapError := moduleFormatGap(
		mutant,
		string(census),
	); moduleFormatGapError == nil || !strings.Contains(moduleFormatGapError.Error(), "moduleFormat") {
		test.Fatalf("production assignment omission mutant survived: %v", moduleFormatGapError)
	}
}

// moduleFormatCheckGap returns why a main template's source reads the module format before checking it, or nil. A
// template whose main reads the format must call module_format.Check inside main before any other use, so an unknown
// CENSUS_MODULE_FORMAT exits with its error before Name or Resolve could panic on it. Source without a main, or one
// that never reads the format, has nothing to check.
func moduleFormatCheckGap(source string) error {
	mainDeclaration := strings.Index(source, "func main(")
	firstUse := strings.Index(source, "module_format.")
	if mainDeclaration < 0 || firstUse < 0 {
		return nil
	}
	if !strings.HasPrefix(source[firstUse:], "module_format.Check()") || firstUse < mainDeclaration {
		return fmt.Errorf("main reads the module format before calling module_format.Check() at its start")
	}
	return nil
}

func TestMainTemplatesCheckModuleFormatFirst(test *testing.T) {
	test.Parallel()
	templates := 0
	// Every .go.txt template under stage3 and measure/typescript, where stage3's census moved (#kg1rhd6), in any
	// directory.
	// Reads: stage3/*.go.txt
	// Reads: measure/typescript/*.go.txt
	for _, top := range []string{"../../../../../stage3", "../../../../../measure/typescript"} {
		walkError := filepath.WalkDir(top, func(path string, entry os.DirEntry, pathError error) error {
			if pathError != nil || entry.IsDir() || !strings.HasSuffix(path, ".go.txt") {
				return pathError
			}
			source, readError := os.ReadFile(path)
			if readError != nil {
				return readError
			}
			if strings.Contains(string(source), "func main(") && strings.Contains(string(source), "module_format.") {
				templates++
			}
			if moduleFormatCheckGapError := moduleFormatCheckGap(string(source)); moduleFormatCheckGapError != nil {
				test.Errorf("%s: %v", path, moduleFormatCheckGapError)
			}
			return nil
		})
		if walkError != nil {
			test.Fatal(walkError)
		}
	}
	if templates == 0 {
		test.Fatal("found no main template that reads the module format under stage3 or measure/typescript")
	}
}

func TestMainTemplateCheckOmissionMutant(test *testing.T) {
	test.Parallel()
	census, readError := os.ReadFile("../main.go.txt")
	if readError != nil {
		test.Fatal(readError)
	}
	if moduleFormatCheckGapError := moduleFormatCheckGap(string(census)); moduleFormatCheckGapError != nil {
		test.Fatal(moduleFormatCheckGapError)
	}
	mutant := strings.Replace(
		string(census),
		"\tif formatError := module_format.Check(); formatError != nil {\n\t\tfmt.Fprintln(os.Stderr, formatError)\n"+
			"\t\tos.Exit(1)\n\t}\n",
		"",
		1,
	)
	if mutant == string(census) {
		test.Fatal("mutant did not delete the check")
	}
	if moduleFormatCheckGap(mutant) == nil {
		test.Fatal("check omission mutant survived")
	}
}
