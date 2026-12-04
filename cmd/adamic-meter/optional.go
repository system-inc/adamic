package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/bundled"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/microsoft/TypeScript/tsc/shim/compiler"
	"github.com/microsoft/TypeScript/tsc/shim/core"
	"github.com/microsoft/TypeScript/tsc/shim/scanner"
	"github.com/microsoft/TypeScript/tsc/shim/tsoptions"
	"github.com/microsoft/TypeScript/tsc/shim/tspath"
	"github.com/microsoft/TypeScript/tsc/shim/vfs"
	"github.com/microsoft/TypeScript/tsc/shim/vfs/cachedvfs"
	"github.com/microsoft/TypeScript/tsc/shim/vfs/osvfs"
	"github.com/system-inc/adamic/internal/load"
)

var optionalDiagnostic = regexp.MustCompile(`^([^\n]+):([0-9]+):([0-9]+): error TS(2412|2375|2379):`)

const optionalRewrite = "present undefined in optional property declarations"

// This program is used only to resolve declarations in rejected source. It must never reach
// lowering: LoadOverlay remains the authoritative checker gate after every adaptation.
// The options match load's fixed options; the resolver needs no Adamic prelude declarations.
func optionalProgram(paths []string, overlay map[string]string) (*compiler.Program, map[string]bool, error) {
	cwd, workingDirectoryError := os.Getwd()
	if workingDirectoryError != nil {
		return nil, nil, workingDirectoryError
	}
	owned := make(map[string]bool)
	fs := &optionalFileSystem{FS: osvfs.FS(), source: make(map[string]string)}
	roots := make([]tspath.RootedFilePath, 0, len(paths))
	for _, path := range paths {
		absolute, absolutePathError := filepath.Abs(path)
		if absolutePathError != nil {
			return nil, nil, absolutePathError
		}
		name := filepath.ToSlash(absolute)
		owned[name] = true
		if strings.HasSuffix(name, ".a") {
			source, readError := os.ReadFile(path)
			if readError != nil {
				return nil, nil, readError
			}
			if fs.FS.FileExists(tspath.RootedFilePathFromAbsolute(name + ".ts")) {
				return nil, nil, fmt.Errorf("ambiguous adaptation source %s", name)
			}
			fs.source[name+".ts"] = string(source)
			owned[name+".ts"] = true
			name += ".ts"
		}
		roots = append(roots, tspath.RootedFilePathFromAbsolute(name))
	}
	for path, source := range overlay {
		absolute, absolutePathError := filepath.Abs(path)
		if absolutePathError != nil {
			return nil, nil, absolutePathError
		}
		name := filepath.ToSlash(absolute)
		if strings.HasSuffix(name, ".a") {
			name += ".ts"
		}
		fs.source[name] = source
	}
	options := &core.CompilerOptions{
		Strict: core.TSTrue, NoUncheckedIndexedAccess: core.TSTrue, ExactOptionalPropertyTypes: core.TSTrue,
		NoImplicitReturns: core.TSTrue, NoFallthroughCasesInSwitch: core.TSTrue, ErasableSyntaxOnly: core.TSTrue,
		VerbatimModuleSyntax: core.TSTrue, AllowImportingTsExtensions: core.TSTrue, NoEmit: core.TSTrue,
		Module: core.ModuleKindESNext, ModuleDetection: core.ModuleDetectionKindForce,
		ModuleResolution: core.ModuleResolutionKindBundler, Target: core.ScriptTargetES2024,
		Lib: []string{"lib.es2024.d.ts"}, Types: []string{},
	}
	fileSystem := cachedvfs.From(bundled.WrapFS(fs))
	configuration := tsoptions.NewParsedCommandLine(
		options,
		roots,
		nil,
		tspath.RootedDirectoryPathFromAbsolute(filepath.ToSlash(cwd)),
		fileSystem.CaseSensitivity(),
	)
	host := compiler.NewCachedFSCompilerHost(fileSystem, bundled.LibPath(), nil, nil, nil)
	program := compiler.NewProgram(
		compiler.ProgramOptions{Config: configuration, Host: host, SingleThreaded: core.TSTrue},
	)
	if program == nil {
		return nil, nil, errors.New("building optional-property declaration resolver")
	}
	return program, owned, nil
}

type optionalFileSystem struct {
	vfs.FS
	source map[string]string
}

func (fileSystem *optionalFileSystem) ReadFile(path tspath.RootedFilePath) (string, bool) {
	if source, ok := fileSystem.source[path.AsString()]; ok {
		return source, true
	}
	return fileSystem.FS.ReadFile(path)
}
func (fileSystem *optionalFileSystem) FileExists(path tspath.RootedFilePath) bool {
	_, ok := fileSystem.source[path.AsString()]
	return ok || fileSystem.FS.FileExists(path)
}

type optionalEdit struct {
	start, end  int
	replacement string
	ownerStart  int
}

func optionalAdaptations(paths []string, overlay map[string]string, before error) (map[string]string, int, error) {
	var diagnostics *load.CheckError
	if !errors.As(before, &diagnostics) {
		return overlay, 0, nil
	}
	relevant := false
	for _, diagnostic := range diagnostics.Diagnostics {
		if optionalDiagnostic.MatchString(diagnostic) {
			relevant = true
			break
		}
	}
	if !relevant {
		return overlay, 0, nil
	}
	program, owned, optionalProgramError := optionalProgram(paths, overlay)
	if optionalProgramError != nil {
		return nil, 0, optionalProgramError
	}
	files := make(map[string]*ast.SourceFile)
	for _, file := range program.GetSourceFiles() {
		files[file.FileName().AsString()] = file
	}
	selected := make(map[*ast.Node]bool)
	for _, diagnostic := range diagnostics.Diagnostics {
		match := optionalDiagnostic.FindStringSubmatch(diagnostic)
		if match == nil || strings.Contains(diagnostic, "could be instantiated") {
			continue
		}
		name, absolutePathError := filepath.Abs(match[1])
		if absolutePathError != nil {
			return nil, 0, absolutePathError
		}
		name = filepath.ToSlash(name)
		if strings.HasSuffix(name, ".a") {
			name += ".ts"
		}
		file := files[name]
		if file == nil {
			continue
		}
		line, lineError := strconv.Atoi(match[2])
		if lineError != nil {
			return nil, 0, fmt.Errorf("reading the optional diagnostic's line in %s: %w", match[0], lineError)
		}
		column, columnError := strconv.Atoi(match[3])
		if columnError != nil {
			return nil, 0, fmt.Errorf("reading the optional diagnostic's column in %s: %w", match[0], columnError)
		}
		offset := optionalPosition(file, line, column)
		if offset < 0 {
			return nil, 0, fmt.Errorf("invalid optional diagnostic position %s", match[0])
		}
		node := optionalNodeAt(file.AsNode(), offset)
		typeChecker, release := program.GetTypeCheckerForFile(context.Background(), file)
		if match[4] == "2412" {
			for index := node; index != nil; index = index.Parent {
				if index.Kind != ast.KindBinaryExpression {
					continue
				}
				assignment := index.AsBinaryExpression()
				if assignment.OperatorToken.Kind == ast.KindEqualsToken &&
					assignment.Left.Pos() <= offset &&
					offset < assignment.Left.End() &&
					!unprovenIndexRead(typeChecker, assignment.Right) &&
					!genericReceiver(typeChecker, assignment.Left) {
					for _, declaration := range selectOptional(
						typeChecker,
						typeChecker.GetSymbolAtLocation(assignment.Left),
						typeChecker.GetTypeAtLocation(assignment.Right),
						owned,
					) {
						selected[declaration] = true
					}
				}
				break
			}
		} else {
			// A contextual object view covers literals, forwarded options, returns, and arguments.
			// A required field, a union discriminator, or a generic target is not an optional slot.
			for index := node; index != nil; index = index.Parent {
				expression := contextualExpression(index)
				if expression == nil {
					continue
				}
				target := typeChecker.GetContextualType(expression, checker.ContextFlagsNone)
				if target == nil || target.Flags()&(checker.TypeFlagsTypeParameter|checker.TypeFlagsAnyOrUnknown) != 0 {
					continue
				}
				properties := typeChecker.GetPropertiesOfType(target)
				if len(properties) == 0 {
					continue
				}
				source := typeChecker.GetTypeAtLocation(expression)
				for _, property := range properties {
					actual := typeChecker.GetPropertyOfType(source, property.Name)
					if actual == nil {
						continue
					}
					value := typeChecker.GetTypeOfSymbolAtLocation(actual, expression)
					if len(actual.Declarations) == 1 {
						declaration := actual.Declarations[0]
						if declaration.Kind == ast.KindPropertyAssignment &&
							unprovenIndexRead(typeChecker, declaration.AsPropertyAssignment().Initializer) {
							continue
						}
					}
					// An optional source property without an explicit undefined union does not supply
					// evidence of a present-undefined write. Its read type includes absent/missing too.
					if actual.Flags&ast.SymbolFlagsOptional != 0 {
						if len(actual.Declarations) != 1 || actual.Declarations[0].Type() == nil {
							continue
						}
						value = typeChecker.GetTypeFromTypeNode(actual.Declarations[0].Type())
					}
					for _, declaration := range selectOptional(typeChecker, property, value, owned) {
						selected[declaration] = true
					}
				}
				break
			}
		}
		release()
	}
	edits := make(map[string][]optionalEdit)
	sources := make(map[string]string)
	for declaration := range selected {
		file := ast.GetSourceFileOfNode(declaration)
		name := file.FileName().AsString()
		if strings.HasSuffix(name, ".a.ts") && owned[strings.TrimSuffix(name, ".ts")] {
			name = strings.TrimSuffix(name, ".ts")
		}
		sources[name] = file.Text()
		node := declaration.Type()
		start := scanner.GetTokenPosOfNode(node, file, false)
		ownerStart := declaration.Pos()
		edits[name] = append(edits[name], optionalEdit{node.End(), node.End(), ") | undefined", ownerStart})
		if declaration.Kind == ast.KindMethodSignature {
			start = declaration.AsMethodSignatureDeclaration().PostfixToken.End()
			colon := node.Pos() - 1
			// Type.Pos includes the trivia after the return colon. Validate the delimiter;
			// never interpret the method's return annotation as the callable slot type.
			if colon < start || file.Text()[colon] != ':' {
				return nil, 0, fmt.Errorf("invalid method signature delimiter in %s", name)
			}
			edits[name] = append(
				edits[name],
				optionalEdit{start, start, ": (", ownerStart},
				optionalEdit{colon, colon + 1, " =>", ownerStart},
			)
		} else {
			edits[name] = append(edits[name], optionalEdit{start, start, "(", ownerStart})
		}
	}
	// adapted is the caller's overlay with this round's edits, a copy, so the overlay the caller passed stays the one
	// its diagnostics came from.
	adapted := make(map[string]string, len(overlay)+len(edits))
	maps.Copy(adapted, overlay)
	count := len(selected)
	for path, list := range edits {
		// Insert wrappers rather than replacing whole types, so nested optional declarations
		// compose. At a shared end, insert the outer suffix first and the inner one before it.
		sort.Slice(list, func(left, right int) bool {
			if list[left].start != list[right].start {
				return list[left].start > list[right].start
			}
			if list[left].end != list[right].end {
				return list[left].end > list[right].end
			}
			return list[left].ownerStart < list[right].ownerStart
		})
		source := sources[path]
		boundary := len(source)
		for _, edit := range list {
			if edit.start < 0 || edit.end > boundary || edit.start > edit.end {
				return nil, 0, fmt.Errorf("overlapping optional declaration edits in %s", path)
			}
			source = source[:edit.start] + edit.replacement + source[edit.end:]
			boundary = edit.start
		}
		adapted[path] = source
	}
	return adapted, count, nil
}

// selectOptional is the declarations of symbol to rewrite as optional slots that take a present undefined, given
// value written to it, or none when any of them can't be.
func selectOptional(
	typeChecker *checker.Checker,
	symbol *ast.Symbol,
	value *checker.Type,
	owned map[string]bool,
) []*ast.Node {
	if symbol == nil || symbol.Flags&ast.SymbolFlagsOptional == 0 || len(symbol.Declarations) == 0 || value == nil {
		return nil
	}
	parts := []*checker.Type{value}
	if value.Flags()&checker.TypeFlagsUnion != 0 {
		parts = value.AsUnionType().Types()
	}
	hasUndefined := false
	for _, part := range parts {
		if part.Flags()&checker.TypeFlagsUndefined != 0 {
			hasUndefined = true
		}
	}
	if !hasUndefined {
		return nil
	}
	// Resolve every declaration of a merged symbol. Never rewrite external libraries,
	// required properties, live methods/accessors, inferred slots, or a narrower generic contract.
	for _, declaration := range symbol.Declarations {
		if declaration.Kind != ast.KindPropertySignature &&
			declaration.Kind != ast.KindPropertyDeclaration &&
			declaration.Kind != ast.KindMethodSignature {
			return nil
		}
		if !ast.HasQuestionToken(declaration) ||
			declaration.Type() == nil ||
			!owned[ast.GetSourceFileOfNode(declaration).FileName().AsString()] {
			return nil
		}
		var target *checker.Type
		if declaration.Kind == ast.KindMethodSignature {
			if len(symbol.Declarations) != 1 {
				return nil
			}
			target = typeChecker.GetTypeOfSymbolAtLocation(symbol, declaration)
			parts := target.Distributed()
			present := make([]*checker.Type, 0, len(parts))
			for _, part := range parts {
				if part.Flags()&checker.TypeFlagsUndefined == 0 {
					present = append(present, part)
				}
			}
			target = typeChecker.GetUnionType(present)
		} else {
			target = typeChecker.GetTypeFromTypeNode(declaration.Type())
		}
		if target.Flags()&(checker.TypeFlagsAnyOrUnknown|checker.TypeFlagsTypeParameter|checker.TypeFlagsIndexedAccess) != 0 ||
			typeChecker.IsTypeAssignableTo(typeChecker.GetUndefinedType(), target) {
			return nil
		}
		for _, part := range parts {
			if part.Flags()&checker.TypeFlagsUndefined != 0 {
				continue
			}
			if part.Flags()&(checker.TypeFlagsAnyOrUnknown|checker.TypeFlagsTypeParameter|checker.TypeFlagsIndexedAccess) != 0 ||
				!typeChecker.IsTypeAssignableTo(part, target) {
				return nil
			}
		}
	}
	return symbol.Declarations
}

func hasIndexRead(node *ast.Node) bool {
	if node.Kind == ast.KindElementAccessExpression {
		return true
	}
	return node.ForEachChild(hasIndexRead)
}
func optionalNodeAt(node *ast.Node, offset int) *ast.Node {
	result := node
	node.ForEachChild(func(child *ast.Node) bool {
		if child.Pos() <= offset && offset < child.End() {
			result = optionalNodeAt(child, offset)
			return true
		}
		return false
	})
	return result
}
func optionalPosition(file *ast.SourceFile, line, column int) int {
	starts := scanner.GetECMALineStarts(file)
	if line < 1 || line > len(starts) || column < 1 {
		return -1
	}
	offset := int(starts[line-1])
	units := 1
	for units < column && offset < len(file.Text()) {
		character, size := utf8.DecodeRuneInString(file.Text()[offset:])
		if character == '\n' || character == '\r' {
			return -1
		}
		units++
		if character > 0xffff {
			units++
		}
		offset += size
	}
	if units != column {
		return -1
	}
	return offset
}

func genericReceiver(typeChecker *checker.Checker, left *ast.Node) bool {
	if left.Kind != ast.KindPropertyAccessExpression {
		return true
	}
	receiver := typeChecker.GetTypeAtLocation(left.AsPropertyAccessExpression().Expression)
	return receiver.Flags()&(checker.TypeFlagsTypeParameter|checker.TypeFlagsIndexedAccess|checker.TypeFlagsAnyOrUnknown) != 0
}

func contextualExpression(node *ast.Node) *ast.Node {
	switch node.Kind {
	case ast.KindReturnStatement:
		return node.AsReturnStatement().Expression
	case ast.KindVariableDeclaration:
		return node.AsVariableDeclaration().Initializer
	case ast.KindBinaryExpression:
		if node.AsBinaryExpression().OperatorToken.Kind == ast.KindEqualsToken {
			return node.AsBinaryExpression().Right
		}
	}
	if ast.IsExpression(node) {
		return node
	}
	return nil
}

// A missing-value branch is already part of the program's meaning. Its optional payload may
// truthfully include undefined even if another branch indexes an array. A bare required read
// still needs its own invariant and is never the seed for this mechanical adaptation.
func unprovenIndexRead(typeChecker *checker.Checker, node *ast.Node) bool {
	if !hasIndexRead(node) {
		return false
	}
	if node.Kind == ast.KindConditionalExpression {
		conditional := node.AsConditionalExpression()
		if typeChecker.GetTypeAtLocation(conditional.WhenTrue).Flags()&checker.TypeFlagsUndefined != 0 ||
			typeChecker.GetTypeAtLocation(conditional.WhenFalse).Flags()&checker.TypeFlagsUndefined != 0 {
			return false
		}
	}
	return true
}
