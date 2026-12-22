package main

import (
	"fmt"
	"go/ast"
	"go/build"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/progress/census/latent/declared"
)

func TestLatentStatecopySortedMapProgramMembership(test *testing.T) {
	test.Parallel()
	root := test.TempDir()
	for name, source := range map[string]string{
		"go/compiler/ir/map.go":               "package ir; type SortedMap[K comparable,V any] map[K]V",
		"go/compiler/lower/lower.go":          "package lower; type lowering struct {plan *programMembership}",
		"go/compiler/lower/program_region.go": "package lower; type programMembership struct {types ir.SortedMap[int, []bool]}",
	} {
		path := filepath.Join(root, name)
		if createDirectoryError := os.MkdirAll(filepath.Dir(path), 0o700); createDirectoryError != nil {
			test.Fatal(createDirectoryError)
		}
		if writeError := os.WriteFile(path, []byte(source), 0o600); writeError != nil {
			test.Fatal(writeError)
		}
	}
	generated, generateError := generate(root, filepath.Join(root, "go/compiler/lower/lower.go"))
	if generateError != nil {
		test.Fatalf("program_region.go: programMembership.types: %v", generateError)
	}
	result := string(generated)
	if !strings.Contains(result, "make(ir.SortedMap[int, []bool]") || !strings.Contains(result, "make([]bool") {
		test.Fatal(result)
	}
}

// The overlay adds only maps of checker-owned nodes and bools to lowering.
// All production state follows the same root and recursive struct decisions as generation.
func TestLatentStatecopyCoversEveryLoweringStateField(test *testing.T) {
	test.Parallel()
	// Reads: go/compiler/lower/*.go
	// Reads: go/compiler/ir/*.go
	root, absolutePathError := filepath.Abs("../../../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	generator := loadedGenerator(test, root, mainLoweringFile(test, root))
	done := map[string]bool{}
	for {
		progressed := false
		for name := range generator.needed {
			if done[name] {
				continue
			}
			done[name] = true
			progressed = true
			structure, isStruct := generator.types[name].(*ast.StructType)
			if !isStruct {
				test.Fatalf("%s is needed but isn't a struct", name)
			}
			for _, field := range structure.Fields.List {
				for _, id := range field.Names {
					if name == "lowering" &&
						id.Name == "impliedTargetQuery" &&
						printed(field.Type) == "func(*ast.Node) *checker.Type" {
						continue
					}
					if name == "lowering" &&
						id.Name == "firstLinkOverflowCheck" &&
						printed(field.Type) == "func() string" {
						continue
					}
					if name == "lowering" &&
						id.Name == "sourceIdentities" &&
						printed(field.Type) == "map[*ast.Node]ir.SourceIdentity" {
						continue
					}
					if _, copyError := generator.copy(field.Type, "value."+id.Name); copyError != nil {
						test.Errorf("%s.%s (%s): %v", name, id.Name, fieldSource(root, name), copyError)
					}
				}
			}
		}
		if !progressed {
			break
		}
	}
}

func fieldSource(root, name string) string {
	paths, globError := filepath.Glob(filepath.Join(root, "go/compiler/lower/*.go"))
	if globError != nil {
		// Invariant: the pattern is a directory and *.go, which filepath.Match accepts, and Glob fails for nothing
		// but a malformed pattern.
		panic(globError)
	}
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		positions := token.NewFileSet()
		file, parseFileError := parser.ParseFile(positions, path, nil, 0)
		if parseFileError != nil {
			continue
		}
		for _, decl := range file.Decls {
			if group, ok := decl.(*ast.GenDecl); ok {
				for _, spec := range group.Specs {
					if spec, ok := spec.(*ast.TypeSpec); ok && spec.Name.Name == name {
						return positions.Position(spec.Pos()).String()
					}
				}
			}
		}
	}
	return name
}

// mainLoweringFile is the file of main's go/compiler/lower that declares the lowering struct, wherever it's kept.
func mainLoweringFile(test testing.TB, root string) string {
	test.Helper()
	path, findError := declared.Type(filepath.Join(root, "go/compiler/lower"), "lowering")
	if findError != nil {
		test.Fatal(findError)
	}
	return path
}

// loadedGenerator is loadGenerator for a test, which fails the test on a refusal.
func loadedGenerator(test testing.TB, root, lowerInput string) *generator {
	test.Helper()
	generator, loadError := loadGenerator(root, lowerInput)
	if loadError != nil {
		test.Fatal(loadError)
	}
	return generator
}

// generatedCopier is generate's copier source for a test, which fails the test on a refusal.
func generatedCopier(test testing.TB, root, lowerInput string) string {
	test.Helper()
	generated, generateError := generate(root, lowerInput)
	if generateError != nil {
		test.Fatal(generateError)
	}
	return string(generated)
}

// The shared identity map is passed through, never deep-copied: a lowering's copy reads and fills the one map every
// lowering of a latent run shares (#pv935yw). Mutant: the generator's sourceIdentities case dropped, so the copy gets
// result.sourceIdentities from a fresh map.
func TestLatentStatecopySharesSourceIdentities(test *testing.T) {
	test.Parallel()
	// Reads: go/compiler/lower/*.go
	// Reads: go/compiler/ir/*.go
	root, absolutePathError := filepath.Abs("../../../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	result := generatedCopier(test, root, mainLoweringFile(test, root))
	if !strings.Contains(result, "func latentCopy_lowering(") {
		test.Fatal("no lowering copier was generated")
	}
	if strings.Contains(result, "result.sourceIdentities=") || strings.Contains(result, "result.sourceIdentities =") {
		test.Fatal("the lowering copier deep-copies sourceIdentities, which every lowering of a latent run shares")
	}
}

// An unexported field added to an exported IR struct is refused by name when the copier is generated, so the
// census refuses once, at its build, instead of panicking in every unit that copies the struct (#fwbnwn3: on
// Oct 20 Program.methodTables did that to 9,818 of the tsc entry's 10,705 full-mode units). Mutant: the
// refusal in loadGenerator dropped, so this program generates and the field goes uncopied.
func TestLatentStatecopyRefusesAnUnnamedPrivateIrField(test *testing.T) {
	test.Parallel()
	root := test.TempDir()
	for name, source := range map[string]string{
		"go/compiler/ir/ir.go":       "package ir; type Program struct {Functions []int; methodTables *int; addedLater map[string]int}",
		"go/compiler/lower/lower.go": "package lower; type lowering struct {result *ir.Program}",
	} {
		path := filepath.Join(root, name)
		if createDirectoryError := os.MkdirAll(filepath.Dir(path), 0o700); createDirectoryError != nil {
			test.Fatal(createDirectoryError)
		}
		if writeError := os.WriteFile(path, []byte(source), 0o600); writeError != nil {
			test.Fatal(writeError)
		}
	}
	_, generateError := generate(root, filepath.Join(root, "go/compiler/lower/lower.go"))
	if generateError == nil {
		test.Fatal("an unexported IR field missing from irPrivateFields was not refused")
	}
	if !strings.Contains(generateError.Error(), "Program.addedLater") ||
		!strings.Contains(generateError.Error(), "ir.go:1") {
		test.Fatalf("the refusal must name the field and where it's declared: %v", generateError)
	}
}

// irPrivateFields names exactly the unexported fields of exported IR structs on this tree: none missing, which
// loadGenerator refuses, and none stale, so the table can't keep a policy for a field the IR dropped. Mutant: an
// entry for a field go/compiler/ir doesn't declare.
func TestLatentStatecopyNamesEveryPrivateIrField(test *testing.T) {
	test.Parallel()
	// Reads: go/compiler/lower/*.go
	// Reads: go/compiler/ir/*.go
	root, absolutePathError := filepath.Abs("../../../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	generator := loadedGenerator(test, root, mainLoweringFile(test, root))
	declared := map[string]bool{}
	for _, key := range generator.privateIrFields {
		declared[key] = true
	}
	for key := range irPrivateFields {
		if !declared[key] {
			test.Errorf("irPrivateFields names %s, which go/compiler/ir no longer declares", key)
		}
	}
	generated := generatedCopier(test, root, mainLoweringFile(test, root))
	for _, want := range []string{
		"func latentPrivateIRField(",
		"func latentSharedIRPointer(",
		"reflect.TypeFor[*ir.GeneratedType]()",
		`field == "methodTables"`,
	} {
		if !strings.Contains(generated, want) {
			test.Errorf("the generated copier lacks %s", want)
		}
	}
}

// The independent audited contract prevents accidentally dropping a carried memo
// from the generator's table. Unrelated lowering fields are intentionally ignored.
func carryFactGuardGaps(root, lowerInput string) []string {
	audited := map[string]string{
		"inspectorRequireKnown":      "bool",
		"inspectorRequirePresent":    "bool",
		"omittedOptionals":           "map[string]bool",
		"entriesRecords":             "map[*ast.Node]bool",
		"entriesProgramRecords":      "bool",
		"entriesProgramRecordsKnown": "bool",
	}
	generator, loadError := loadGenerator(root, lowerInput)
	if loadError != nil {
		return []string{"the generator can't load " + lowerInput + ": " + loadError.Error()}
	}
	declared := map[string]string{}
	lowering, isLowering := generator.types["lowering"].(*ast.StructType)
	if !isLowering {
		return []string{"lowering in " + lowerInput + " isn't a struct"}
	}
	for _, field := range lowering.Fields.List {
		for _, id := range field.Names {
			declared[id.Name] = printed(field.Type)
		}
	}
	gaps := []string{}
	for name, want := range audited {
		if policy, ok := loweringFieldPolicies[name]; !ok || policy != programFact {
			gaps = append(gaps, "carried lowering."+name+" is missing from the programFact table")
		}
		if got, ok := declared[name]; !ok {
			gaps = append(gaps, "carried lowering."+name+" no longer exists")
		} else if got != want {
			gaps = append(gaps, "carried lowering."+name+" type changed: got "+got+", audited "+want)
		}
	}
	for name, policy := range loweringFieldPolicies {
		if _, ok := audited[name]; policy == programFact && !ok {
			gaps = append(gaps, "unaudited carried lowering."+name)
		}
	}
	// A type mutant must report its field, rather than panic in generation.
	if len(gaps) > 0 {
		return gaps
	}
	copier, generateError := generate(root, lowerInput)
	if generateError != nil {
		return []string{"the generator refused " + lowerInput + ": " + generateError.Error()}
	}
	generated := string(copier)
	for name, ty := range audited {
		if strings.HasPrefix(ty, "map[") && !strings.Contains(generated, "result."+name+" = func(value "+ty+")") {
			gaps = append(gaps, "carried lowering."+name+" lost its owned snapshot map copy")
		}
		for _, assignment := range []string{name + ": value." + name, "value." + name + " = facts." + name} {
			if !strings.Contains(generated, assignment) {
				gaps = append(gaps, "carried lowering."+name+" is dropped from capture/install: "+assignment)
			}
		}
	}
	// Fresh first-error units do not take a unit snapshot. Their shared helper
	// must own the installed map too, not merely rely on the generated copier.
	helper, readError := os.ReadFile(filepath.Join(root, "go/progress/census/latent/full.go.txt"))
	if readError != nil ||
		!strings.Contains(string(helper), "local.entriesRecords = maps.Clone(local.entriesRecords)") {
		gaps = append(gaps, "carried lowering.entriesRecords lost its owned installation map copy")
	}
	if readError != nil ||
		!strings.Contains(string(helper), "local.omittedOptionals = maps.Clone(local.omittedOptionals)") {
		gaps = append(gaps, "carried lowering.omittedOptionals lost its owned installation map copy")
	}
	return gaps
}

func TestLatentCarryFactsAuditedFields(test *testing.T) {
	test.Parallel()
	// Reads: go/compiler/lower/*.go
	// Reads: go/compiler/ir/*.go
	root, absolutePathError := filepath.Abs("../../../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	for _, gap := range carryFactGuardGaps(root, mainLoweringFile(test, root)) {
		test.Error(gap)
	}
}

// A lowering field no carried fact names keeps the default unit snapshot: with futureMemo added to main's lowering
// struct, in a copy of the file that declares it, the generator reads the struct with futureMemo and every audited
// carried fact still has its table entry, its type and its copies.
func TestLatentCarryFactsIgnoresUncarriedFields(test *testing.T) {
	test.Parallel()
	// Reads: go/compiler/lower/*.go
	// Reads: go/compiler/ir/*.go
	root, absolutePathError := filepath.Abs("../../../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	loweringFile := mainLoweringFile(test, root)
	input, readError := os.ReadFile(loweringFile)
	if readError != nil {
		test.Fatal(readError)
	}
	if count := strings.Count(string(input), "type lowering struct {"); count != 1 {
		test.Fatalf("%s declares the lowering struct %d times as type lowering struct {, want 1", loweringFile, count)
	}
	path := filepath.Join(test.TempDir(), filepath.Base(loweringFile))
	source := strings.Replace(string(input), "type lowering struct {", "type lowering struct {\n futureMemo bool", 1)
	if writeError := os.WriteFile(path, []byte(source), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	// The added field reaches the generator, so the gaps below are judged on a lowering that holds it.
	lowering, isLowering := loadedGenerator(test, root, path).types["lowering"].(*ast.StructType)
	if !isLowering || !slices.ContainsFunc(lowering.Fields.List, func(field *ast.Field) bool {
		return len(field.Names) == 1 && field.Names[0].Name == "futureMemo"
	}) {
		test.Fatal("the generator's lowering struct lacks the added futureMemo field")
	}
	if gaps := carryFactGuardGaps(root, path); len(gaps) > 0 {
		test.Fatalf("an unrelated lowering field must retain the default unit snapshot: %v", gaps)
	}
}

// Type-check the actual copier and generated policies from source, then prove
// the private-field copy decisions from their ASTs. This test builds nothing.
// LATENT_STATECOPY_MUTANT selects an old full.go.txt saved under a mutant filename.
var latentStatecopyMutant = os.Getenv("LATENT_STATECOPY_MUTANT")

// Trimmed test binaries do not embed `GOROOT`. The standard source importer uses
// build.Default and offers no custom Context. Resolve its read-only source root
// once during package initialization, before any tests run in parallel.
var latentProbeSourceRootError = func() error {
	if build.Default.GOROOT != "" {
		return nil
	}
	for _, directory := range filepath.SplitList(os.Getenv("PATH")) {
		executable, resolveSymlinksError := filepath.EvalSymlinks(filepath.Join(directory, "go"))
		if resolveSymlinksError != nil {
			continue
		}
		root := filepath.Dir(filepath.Dir(executable))
		if info, statError := os.Stat(
			filepath.Join(root, "src", "reflect", "type.go"),
		); statError == nil && !info.IsDir() {
			build.Default.GOROOT = root
			return nil
		}
	}
	return fmt.Errorf("source importer needs an installed Go source tree on PATH or GOROOT")
}()

func TestLatentSpeculativePrivateIrFields(test *testing.T) {
	test.Parallel()
	if latentProbeSourceRootError != nil {
		test.Fatal(latentProbeSourceRootError)
	}
	// Reads: go/compiler/lower/*.go
	// Reads: go/compiler/ir/*.go
	// Reads: go/progress/census/latent/full.go.txt
	// Reads: go/progress/census/latent/speculative.go.txt
	root, absolutePathError := filepath.Abs("../../../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	generated, generateError := generate(root, mainLoweringFile(test, root))
	if generateError != nil {
		test.Fatal(generateError)
	}
	full := filepath.Join(root, "go/progress/census/latent/full.go.txt")
	if latentStatecopyMutant != "" {
		full = latentStatecopyMutant
	}
	read := func(path string) []byte {
		data, readError := os.ReadFile(path)
		if readError != nil {
			test.Fatal(readError)
		}
		return data
	}
	extract := func(path string, source []byte, names map[string]bool) string {
		fs := token.NewFileSet()
		file, parseFileError := parser.ParseFile(fs, path, source, 0)
		if parseFileError != nil {
			test.Fatal(parseFileError)
		}
		result := ""
		for _, decl := range file.Decls {
			if function, ok := decl.(*ast.FuncDecl); ok && names[function.Name.Name] {
				result += printed(function) + "\n"
			}
			if group, ok := decl.(*ast.GenDecl); ok && group.Tok == token.VAR {
				for _, spec := range group.Specs {
					if valueSpec, ok := spec.(*ast.ValueSpec); ok && names[valueSpec.Names[0].Name] {
						result += printed(group) + "\n"
					}
				}
			}
		}
		return result
	}
	source := "package probe\nimport (\"reflect\"; \"os\"; \"github.com/system-inc/adamic/go/compiler/ir\")\n"
	source += extract("generated.go", generated, map[string]bool{
		"latentPrivateIRField":      true,
		"latentSharedIRPointer":     true,
		"latentSpecCopyFunction":    true,
		"latentSpecIRMutableFields": true,
	})
	source += extract(full, read(full), map[string]bool{"latentCopyIR": true, "latentEmptyArgumentCache": true})
	speculative := filepath.Join(root, "go/progress/census/latent/speculative.go.txt")
	source += extract(speculative, read(speculative), map[string]bool{
		"latentSpeculativeEnabled":    true,
		"latentSpecImmutable":         true,
		"latentSpecImmutableTypes":    true,
		"latentSpecMutableFields":     true,
		"latentSpecMutableFieldCache": true,
	})

	// Check the static ownership assertion before type checking so the historical
	// mutant is rejected for sharing private fields, even if its old helpers drift.
	fullAst, parseFileError := parser.ParseFile(token.NewFileSet(), full, nil, 0)
	if parseFileError != nil {
		test.Fatal(parseFileError)
	}
	generatedAst, parseFileError := parser.ParseFile(token.NewFileSet(), "generated.go", generated, 0)
	if parseFileError != nil {
		test.Fatal(parseFileError)
	}
	if latentPrivateCopyProofError := latentPrivateCopyProof(
		fullAst,
		generatedAst,
	); latentPrivateCopyProofError != nil {
		test.Fatal(latentPrivateCopyProofError)
	}
	fs := token.NewFileSet()
	probe, parseFileError := parser.ParseFile(fs, "probe.go", source, 0)
	if parseFileError != nil {
		test.Fatal(parseFileError)
	}
	configuration := types.Config{
		Importer: latentProbeSourceImporter{Importer: importer.ForCompiler(fs, "source", nil), root: root},
	}
	if _, checkError := configuration.Check(
		"github.com/system-inc/adamic/latentprobe",
		fs,
		[]*ast.File{probe},
		nil,
	); checkError != nil {
		test.Fatalf("assembled speculative copier does not type-check against real IR source: %v", checkError)
	}
}

func TestLatentSpeculativeRefusesUnnamedExportedIrField(test *testing.T) {
	test.Parallel()
	root := test.TempDir()
	path := filepath.Join(root, "go/compiler/ir/ir.go")
	if createDirectoryError := os.MkdirAll(filepath.Dir(path), 0o700); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	if writeError := os.WriteFile(
		path,
		[]byte("package ir; type Function struct { AddedLater []int }"),
		0o600,
	); writeError != nil {
		test.Fatal(writeError)
	}
	_, generateError := generate(root, filepath.Join(root, "go/compiler/lower/lower.go"))
	if generateError == nil ||
		!strings.Contains(generateError.Error(), "Function.AddedLater") ||
		!strings.Contains(generateError.Error(), "ir.go:1") {
		test.Fatalf("build refusal must name exported field and declaration: %v", generateError)
	}
}

func TestLatentSpeculativeBoundaryPolicyRequiredAtBuild(test *testing.T) {
	test.Parallel()
	// Reads: go/compiler/lower/*.go
	// Reads: go/compiler/ir/*.go
	root, absolutePathError := filepath.Abs("../../../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	generator := loadedGenerator(test, root, mainLoweringFile(test, root))
	policies := map[string]irFieldPolicy{}
	for key, value := range irSpecFields {
		policies[key] = value
	}
	delete(policies, "Function.Boundary")
	checkError := generator.checkIrFields(token.NewFileSet(), policies)
	if checkError == nil ||
		!strings.Contains(checkError.Error(), "Function.Boundary") ||
		!strings.Contains(checkError.Error(), "isn't named") {
		test.Fatalf("missing Boundary must fail at generation, naming it: %v", checkError)
	}
}

func TestLatentSpeculativeEveryIrFieldPolicyIsCurrent(test *testing.T) {
	test.Parallel()
	// Reads: go/compiler/lower/*.go
	// Reads: go/compiler/ir/*.go
	root, absolutePathError := filepath.Abs("../../../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	generator := loadedGenerator(test, root, mainLoweringFile(test, root))
	declared := map[string]bool{}
	for name, expression := range generator.irTypes {
		if structure, ok := expression.(*ast.StructType); ok && ast.IsExported(name) {
			for _, field := range structure.Fields.List {
				for _, id := range field.Names {
					if id.IsExported() {
						declared[name+"."+id.Name] = true
					}
				}
			}
		}
	}
	for key := range irSpecFields {
		if !declared[key] {
			test.Errorf("stale speculative field policy %s", key)
		}
	}
	generated := generatedCopier(test, root, mainLoweringFile(test, root))
	for _, want := range []string{
		"result.Boundary = latentCopyIR(value.Boundary, seen)",
		"result.Source = latentCopyIR(value.Source, seen)",
	} {
		if !strings.Contains(generated, want) {
			test.Errorf("generated function copier lacks %s", want)
		}
	}
}

// The source importer reads IR at its real location without a temporary module,
// changing the process directory or running a build. Its source root is frozen at
// package initialization; parallel tests only read that configuration.
type latentProbeSourceImporter struct {
	types.Importer
	root string
}

func (sourceImporter latentProbeSourceImporter) Import(name string) (*types.Package, error) {
	if name == "github.com/system-inc/adamic/go/compiler/ir" {
		importerFrom, isImporterFrom := sourceImporter.Importer.(types.ImporterFrom)
		if !isImporterFrom {
			return nil, fmt.Errorf(
				"the source importer, a %T, can't import %s from the source root",
				sourceImporter.Importer,
				name,
			)
		}
		// This lists the whole folder, so a file added or removed there moves the key.
		// Reads paths: go/compiler/ir/*
		return importerFrom.ImportFrom("./go/compiler/ir", sourceImporter.root, 0)
	}
	return sourceImporter.Importer.Import(name)
}

func latentProbeFunction(file *ast.File, name string) *ast.FuncDecl {
	for _, declaration := range file.Decls {
		if function, ok := declaration.(*ast.FuncDecl); ok && function.Name.Name == name {
			return function
		}
	}
	return nil
}

// Accept only the ownership-preserving control flow: a zero struct, and a
// dominating private-policy/continue guard before each indexed field write.
// This deliberately rejects new write shapes until their ownership is proved.
func latentPrivateCopyProof(full, generated *ast.File) error {
	fail := func(reason string) error { return fmt.Errorf("speculative private-field AST proof: %s", reason) }
	copyIr := latentProbeFunction(full, "latentCopyIR")
	if copyIr == nil {
		return fail("missing IR copier")
	}
	var structure *ast.CaseClause
	var pointer *ast.CaseClause
	ast.Inspect(copyIr, func(node ast.Node) bool {
		clause, ok := node.(*ast.CaseClause)
		if ok && len(clause.List) == 1 {
			switch printed(clause.List[0]) {
			case "reflect.Struct":
				structure = clause
			case "reflect.Pointer":
				pointer = clause
			}
		}
		return true
	})
	if structure == nil ||
		len(structure.Body) != 4 ||
		printed(structure.Body[0]) != "result := reflect.New(v.Type()).Elem()" {
		return fail("struct copy must start empty, never from the source")
	}
	branch, ok := structure.Body[1].(*ast.IfStmt)
	if !ok ||
		printed(branch.Cond) != "speculative" ||
		branch.Init != nil ||
		branch.Else != nil ||
		len(branch.Body.List) != 3 {
		return fail("missing isolated speculative struct path")
	}
	first, ok := branch.Body.List[0].(*ast.ForStmt)
	if !ok ||
		printed(first.Init) != "index := 0" ||
		printed(first.Cond) != "index < v.NumField()" ||
		printed(first.Post) != "index++" {
		return fail("private policies must be consulted for every field")
	}
	second, ok := branch.Body.List[1].(*ast.RangeStmt)
	if !ok ||
		second.Tok != token.DEFINE ||
		printed(second.Key) != "_" ||
		printed(second.Value) != "index" ||
		printed(second.X) != "latentSpecMutableFields(v.Type())" {
		return fail("mutable fields must use the checked field inventory")
	}
	checkWrites := func(body *ast.BlockStmt, argument string) bool {
		if len(body.List) != 3 {
			return false
		}
		guard, ok := body.List[0].(*ast.IfStmt)
		if !ok ||
			guard.Init != nil ||
			guard.Else != nil ||
			printed(guard.Cond) != "latentPrivateIRField(v, index)" ||
			len(guard.Body.List) != 1 {
			return false
		}
		skip, ok := guard.Body.List[0].(*ast.BranchStmt)
		if !ok || skip.Tok != token.CONTINUE || skip.Label != nil {
			return false
		}
		// A private field cannot reach either assignment below that continue.
		writable, ok := body.List[1].(*ast.IfStmt)
		if !ok ||
			writable.Init != nil ||
			writable.Else != nil ||
			printed(writable.Cond) != "!result.Field(index).CanSet()" ||
			len(writable.Body.List) != 1 {
			return false
		}
		expression, ok := writable.Body.List[0].(*ast.ExprStmt)
		if !ok {
			return false
		}
		panicCall, ok := expression.X.(*ast.CallExpr)
		if !ok || printed(panicCall.Fun) != "panic" {
			return false
		}
		write, ok := body.List[2].(*ast.ExprStmt)
		if !ok {
			return false
		}
		call, ok := write.X.(*ast.CallExpr)
		return ok &&
			printed(call.Fun) == "result.Field(index).Set" &&
			len(call.Args) == 1 &&
			printed(call.Args[0]) == argument
	}
	if !checkWrites(first.Body, "v.Field(index)") ||
		!checkWrites(second.Body, "copyValue(v.Field(index))") ||
		printed(branch.Body.List[2]) != "return result" {
		return fail(
			"private fields must pass latentPrivateIRField before any source assignment; privateEmpty fields stay empty",
		)
	}
	// The struct case has no preceding source copy and returns its result. Shared
	// identities must return their original pointer before entering struct copying.
	if printed(structure.Body[3]) != "return result" || pointer == nil || len(pointer.Body) < 2 {
		return fail("missing copy result or pointer policy")
	}
	shared, ok := pointer.Body[1].(*ast.IfStmt)
	if !ok ||
		shared.Init != nil ||
		shared.Else != nil ||
		printed(shared.Cond) != "latentSharedIRPointer(v.Type())" ||
		len(shared.Body.List) != 1 ||
		printed(shared.Body.List[0]) != "return v" {
		return fail("shared private identities must use latentSharedIRPointer in speculative mode too")
	}
	if irPrivateFields["Program.methodTables"] != privateEmpty {
		return fail("methodTables must be a privateEmpty cache")
	}
	privateHelper := latentProbeFunction(generated, "latentPrivateIRField")
	if privateHelper == nil ||
		len(privateHelper.Body.List) == 0 ||
		printed(privateHelper.Body.List[0]) != "field := v.Type().Field(index).Name" {
		return fail("private policies must inspect the actual source field name")
	}
	for key, policy := range irPrivateFields {
		owner, field, _ := strings.Cut(key, ".")
		helper := latentProbeFunction(generated, "latentPrivateIRField")
		condition := fmt.Sprintf("v.Type() == reflect.TypeFor[ir.%s]() && field == %q", owner, field)
		if policy == privateShared {
			helper = latentProbeFunction(generated, "latentSharedIRPointer")
			condition = fmt.Sprintf("t == reflect.TypeFor[*ir.%s]()", owner)
		}
		if helper == nil {
			return fail("missing generated policy for " + key)
		}
		found := false
		for _, statement := range helper.Body.List {
			guard, ok := statement.(*ast.IfStmt)
			if !ok || printed(guard.Cond) != condition {
				continue
			}
			body := guard.Body.List
			if guard.Init == nil && guard.Else == nil && len(body) > 0 && printed(body[len(body)-1]) == "return true" {
				// An empty cache policy does exactly one thing: skip its zero-initialized
				// destination field. It must neither assign nor read the private source.
				found = policy != privateEmpty || len(body) == 1
			}
		}
		if !found {
			return fail("generated private policy does not preserve ownership for " + key)
		}
	}
	return nil
}

func TestLatentStatecopyFixedArrayByValue(test *testing.T) {
	test.Parallel()
	pair, parseExpressionError := parser.ParseExpr("[2]*checker.Type")
	if parseExpressionError != nil {
		test.Fatal(parseExpressionError)
	}
	generator := generator{types: map[string]ast.Expr{"containerFitPair": pair}, needed: map[string]bool{}}
	for _, source := range []string{"containerFitPair", "[2]*checker.Type", "[2]*ast.Node", "[2][2]*checker.Type"} {
		ty, parseExpressionError := parser.ParseExpr(source)
		if parseExpressionError != nil {
			test.Fatal(parseExpressionError)
		}
		if got, copyError := generator.copy(ty, "value"); copyError != nil || got != "value" {
			test.Errorf("%s: got %s, %v, want value copy", source, got, copyError)
		}
	}
	for _, source := range []string{"[]containerFitPair", "map[containerFitPair]string"} {
		ty, parseExpressionError := parser.ParseExpr(source)
		if parseExpressionError != nil {
			test.Fatal(parseExpressionError)
		}
		got, copyError := generator.copy(ty, "value")
		if copyError != nil || got == "value" || !strings.Contains(got, "make(") {
			test.Errorf("%s must retain an owned container copy: %s, %v", source, got, copyError)
		}
	}
	if _, ok := loweringFieldPolicies["containerFits"]; ok {
		test.Fatal("containerFits must remain an ordinary owned snapshot map")
	}
}

func TestLatentStatecopyRefusesFixedArrayNeedingCopy(test *testing.T) {
	test.Parallel()
	for _, element := range []string{"entry", "map[int]int", "[]int", "ir.Value"} {
		for _, named := range []bool{false, true} {
			test.Run(element+fmt.Sprint(named), func(test *testing.T) {
				test.Parallel()
				array, parseExpressionError := parser.ParseExpr("[2]" + element)
				if parseExpressionError != nil {
					test.Fatal(parseExpressionError)
				}
				structure, parseExpressionError := parser.ParseExpr("struct { values []int }")
				if parseExpressionError != nil {
					test.Fatal(parseExpressionError)
				}
				generator := generator{
					types:  map[string]ast.Expr{"entry": structure, "entries": array},
					needed: map[string]bool{},
				}
				ty := array
				want := "state copy: fixed array [2]" + element + " requires an explicit copier"
				if named {
					ty = ast.NewIdent("entries")
					want = "state copy: mutable named container entries requires an explicit copier"
				}
				if _, copyError := generator.copy(ty, "value"); copyError == nil || copyError.Error() != want {
					test.Errorf("got %v, want refusal %s", copyError, want)
				}
			})
		}
	}
}

func TestLatentScopedOptionalReceiverCallCopyPolicy(test *testing.T) {
	test.Parallel()
	// Reads: go/compiler/lower/*.go
	// Reads: go/compiler/ir/*.go
	root, absolutePathError := filepath.Abs("../../../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	if loweringFieldPolicies["optionalReceiverCall"] != scopedAstIdentity {
		test.Fatal("optionalReceiverCall must preserve scoped AST identity, not carry a program fact")
	}
	input := mainLoweringFile(test, root)
	generator := loadedGenerator(test, root, input)
	found := false
	lowering, isLowering := generator.types["lowering"].(*ast.StructType)
	if !isLowering {
		test.Fatal("lowering isn't a struct")
	}
	for _, field := range lowering.Fields.List {
		for _, id := range field.Names {
			if id.Name == "optionalReceiverCall" {
				found = true
				copied, copyError := generator.copyField("lowering", id, field)
				if printed(field.Type) != "*ast.Node" || copyError != nil || copied != "value.optionalReceiverCall" {
					test.Fatalf("scoped optional receiver must preserve the checker-owned AST node: %v", copyError)
				}
			}
		}
	}
	if !found {
		test.Fatal("optionalReceiverCall field missing")
	}
	generated := generatedCopier(test, root, input)
	if strings.Contains(generated, "result.optionalReceiverCall =") ||
		strings.Contains(generated, "result.optionalReceiverCall=") {
		test.Fatal("snapshot must retain scoped AST identity from its initial struct copy")
	}
}

// Inspector contract markers refer to the paired IR's string slots. Snapshot
// ownership is required; carrying them into another program would attest a
// different Panic with a coincidentally equal slot number.
func TestInspectorDoomedMarkersStaySnapshotOwned(test *testing.T) {
	test.Parallel()
	// Reads: go/compiler/lower/*.go
	// Reads: go/compiler/ir/*.go
	root, absolutePathError := filepath.Abs("../../../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	if loweringFieldPolicies["inspectorSkippedContracts"] != speculativeState {
		test.Fatal("inspector marker policy must stay snapshot-only")
	}
	text := generatedCopier(test, root, mainLoweringFile(test, root))
	if !strings.Contains(text, "result.inspectorSkippedContracts = func(value map[*ast.Node]int)") {
		test.Fatal("inspector markers lost their owned map snapshot")
	}
	if strings.Contains(text, "inspectorSkippedContracts: value.inspectorSkippedContracts") {
		test.Fatal("inspector markers must not be carried as program facts")
	}
}

// A relation view's entry and its taken mark (Adamic.md#shapes.optional-widening-end-state, #0b9xqhh) are
// snapshot-owned maps: a rollback that discards the IR a lowering viewed a value in discards its taken mark with it, so
// the post-pass refuses the entry unless a surviving lowering views it again. Carrying either into another
// program's lowering would mark a view taken that its IR never made.
func TestRelationViewsStaySnapshotOwned(test *testing.T) {
	test.Parallel()
	// Reads: go/compiler/lower/*.go
	// Reads: go/compiler/ir/*.go
	root, absolutePathError := filepath.Abs("../../../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	for _, name := range []string{"relationViews", "relationViewsTaken"} {
		if loweringFieldPolicies[name] != speculativeState {
			test.Fatalf("%s's policy must stay snapshot-only", name)
		}
	}
	text := generatedCopier(test, root, mainLoweringFile(test, root))
	for _, want := range []string{
		"result.relationViews = func(value map[*ast.Node]relationView)",
		"result.relationViewsTaken = func(value map[*ast.Node]bool)",
	} {
		if !strings.Contains(text, want) {
			test.Fatalf("a relation view field lost its owned map snapshot: %s", want)
		}
	}
	for _, carried := range []string{
		"relationViews: value.relationViews",
		"relationViewsTaken: value.relationViewsTaken",
	} {
		if strings.Contains(text, carried) {
			test.Fatalf("a relation view field must not be carried as a program fact: %s", carried)
		}
	}
}

// Rule C's held writes and the statements lowering lowered (#5qx6qv4) are snapshot-owned: a rollback that
// discards a statement's IR discards its mark with it, and a held write goes with the view that met it.
// Carrying either into another program's lowering would stop it at a write its own IR never made.
func TestSourceSlotPendingStaysSnapshotOwned(test *testing.T) {
	test.Parallel()
	// Reads: go/compiler/lower/*.go
	// Reads: go/compiler/ir/*.go
	root, absolutePathError := filepath.Abs("../../../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	for _, name := range []string{"sourceSlotPending", "loweredStatements"} {
		if loweringFieldPolicies[name] != speculativeState {
			test.Fatalf("%s's policy must stay snapshot-only", name)
		}
	}
	text := generatedCopier(test, root, mainLoweringFile(test, root))
	for _, want := range []string{
		"result.sourceSlotPending = func(value []sourceSlotPendingStop)",
		"result.loweredStatements = func(value map[*ast.Node]bool)",
	} {
		if !strings.Contains(text, want) {
			test.Fatalf("a held write field lost its owned snapshot: %s", want)
		}
	}
	for _, carried := range []string{
		"sourceSlotPending: value.sourceSlotPending",
		"loweredStatements: value.loweredStatements",
	} {
		if strings.Contains(text, carried) {
			test.Fatalf("a held write field must not be carried as a program fact: %s", carried)
		}
	}
}

// The census's overload verdicts and the calls the gate let through (#4czdn4q) are snapshot-owned: each copy
// owns its map of nodes, and the verdicts' errors are shared values nothing writes. Mutant: either row dropped
// from loweringFieldPolicies, and this fails on its policy.
func TestOverloadVerdictsStaySnapshotOwned(test *testing.T) {
	test.Parallel()
	// Reads: go/compiler/lower/*.go
	// Reads: go/compiler/ir/*.go
	root, absolutePathError := filepath.Abs("../../../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	text := generatedCopier(test, root, mainLoweringFile(test, root))
	for name, of := range map[string]string{
		"overloadVerdicts":     "map[*ast.Node]error",
		"overloadVerdictCalls": "map[*ast.Node]bool",
	} {
		if loweringFieldPolicies[name] != speculativeState {
			test.Fatalf("%s's policy must stay snapshot-only", name)
		}
		if want := "result." + name + " = func(value " + of + ")"; !strings.Contains(text, want) {
			test.Fatalf("%s lost its owned map snapshot: %s", name, want)
		}
		if carried := name + ": value." + name; strings.Contains(text, carried) {
			test.Fatalf("%s must not be carried as a program fact: %s", name, carried)
		}
	}
}

// The enumerations checkEnumerationReachViews holds (#1atvfp5) are snapshot-owned: a rollback that discards the IR a
// site was lowered into discards the site with it, and carrying one into another program's lowering would hold that
// program's views to an enumeration it never made.
func TestEnumerationReachSitesStaySnapshotOwned(test *testing.T) {
	test.Parallel()
	// Reads: go/compiler/lower/*.go
	// Reads: go/compiler/ir/*.go
	root, absolutePathError := filepath.Abs("../../../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	if loweringFieldPolicies["enumerationReachSites"] != speculativeState {
		test.Fatal("enumerationReachSites' policy must stay snapshot-only")
	}
	text := generatedCopier(test, root, mainLoweringFile(test, root))
	if !strings.Contains(text, "result.enumerationReachSites = func(value []enumerationReachSite)") {
		test.Fatal("enumerationReachSites lost its owned snapshot")
	}
	if strings.Contains(text, "enumerationReachSites: value.enumerationReachSites") {
		test.Fatal("enumerationReachSites must not be carried as a program fact")
	}
}

// The Array.isArray sites checkArrayArmViews holds (#9z2ksv7) are snapshot-owned: a rollback that discards the IR a
// site's test was lowered into discards the site with it, and carrying one into another program's lowering would hold
// that program's views to an arm it never tested.
func TestArrayArmSitesStaySnapshotOwned(test *testing.T) {
	test.Parallel()
	// Reads: go/compiler/lower/*.go
	// Reads: go/compiler/ir/*.go
	root, absolutePathError := filepath.Abs("../../../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	if loweringFieldPolicies["arrayArmSites"] != speculativeState {
		test.Fatal("arrayArmSites' policy must stay snapshot-only")
	}
	text := generatedCopier(test, root, mainLoweringFile(test, root))
	if !strings.Contains(text, "result.arrayArmSites = func(value []arrayArmSite)") {
		test.Fatal("arrayArmSites lost its owned snapshot")
	}
	if strings.Contains(text, "arrayArmSites: value.arrayArmSites") {
		test.Fatal("arrayArmSites must not be carried as a program fact")
	}
}

// The calls with a spread through a function value checkClosureSpreadLayouts judges (#wzr4atz) are snapshot-owned: a
// rollback that discards the IR a call was lowered into discards its site with it, and carrying one into another
// program's lowering would judge that program's target sets by a call it never made.
func TestClosureSpreadSitesStaySnapshotOwned(test *testing.T) {
	test.Parallel()
	// Reads: go/compiler/lower/*.go
	// Reads: go/compiler/ir/*.go
	root, absolutePathError := filepath.Abs("../../../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	if loweringFieldPolicies["closureSpreadSites"] != speculativeState {
		test.Fatal("closureSpreadSites' policy must stay snapshot-only")
	}
	text := generatedCopier(test, root, mainLoweringFile(test, root))
	if !strings.Contains(text, "result.closureSpreadSites = func(value []closureSpreadSite)") {
		test.Fatal("closureSpreadSites lost its owned snapshot")
	}
	if strings.Contains(text, "closureSpreadSites: value.closureSpreadSites") {
		test.Fatal("closureSpreadSites must not be carried as a program fact")
	}
}
