// Package checker is the pinned typescript-go checker used by the C bridge.
package checker

import (
	"context"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/bundled"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/microsoft/TypeScript/tsc/shim/compiler"
	"github.com/microsoft/TypeScript/tsc/shim/core"
	"github.com/microsoft/TypeScript/tsc/shim/locale"
	"github.com/microsoft/TypeScript/tsc/shim/scanner"
	"github.com/microsoft/TypeScript/tsc/shim/tsoptions"
	"github.com/microsoft/TypeScript/tsc/shim/tspath"
	"github.com/microsoft/TypeScript/tsc/shim/vfs/cachedvfs"
	"github.com/microsoft/TypeScript/tsc/shim/vfs/osvfs"
)

// Program owns the compiler and its checker pool. Dropping it releases Go's roots.
// The external checker runs Go's runtime and collector; Adamic values never enter it.
type Program struct {
	Compiler    *compiler.Program
	typeIds     map[*checker.Type]uint64
	typesById   []*checker.Type
	exactRanges map[*ast.SourceFile]map[nodeRange][]*ast.Node
}
type Result struct {
	Kind         uint32
	Symbol, Type string
}

func Path(path string) (string, error) {
	if !utf8.ValidString(path) || strings.ContainsRune(path, 0) {
		return "", fmt.Errorf("path must be UTF-8 without NUL")
	}
	absolute, absolutePathError := filepath.Abs(path)
	return filepath.ToSlash(absolute), absolutePathError
}

func Open(configurationPath string, files []string) (*Program, error) {
	absoluteConfigurationPath, pathError := Path(configurationPath)
	if pathError != nil {
		return nil, pathError
	}
	directory := filepath.ToSlash(filepath.Dir(absoluteConfigurationPath))
	fs := cachedvfs.From(bundled.WrapFS(osvfs.FS()))
	host := compiler.NewCachedFSCompilerHost(fs, bundled.LibPath(), nil, nil, nil)
	configuration, diagnostics := tsoptions.GetParsedCommandLineOfConfigFile(
		tspath.RootedFilePathFromAbsolute(absoluteConfigurationPath),
		nil,
		nil,
		tsoptions.NewDefaultParseConfigHost(fs),
		nil,
	)
	if configuration == nil {
		return nil, fmt.Errorf("cannot parse %s: %s", absoluteConfigurationPath, diagnosticText(diagnostics))
	}
	if len(configuration.Errors) != 0 {
		return nil, fmt.Errorf("invalid config: %s", diagnosticText(configuration.Errors))
	}
	if len(diagnostics) != 0 {
		return nil, fmt.Errorf("invalid config: %s", diagnosticText(diagnostics))
	}
	if len(files) > 0 {
		roots := make([]tspath.RootedFilePath, len(files))
		for index, file := range files {
			if !filepath.IsAbs(file) {
				file = filepath.Join(directory, file)
			}
			path, pathError := Path(file)
			if pathError != nil {
				return nil, pathError
			}
			roots[index] = tspath.RootedFilePathFromAbsolute(path)
			if !fs.FileExists(roots[index]) {
				return nil, fmt.Errorf("no file at %s", roots[index])
			}
		}
		for _, root := range roots {
			if strings.HasSuffix(root.AsString(), ".a") {
				configuration.CompilerOptions().AllowNonTsExtensions = core.TSTrue
			}
		}
		for _, declaration := range configuration.FileNames() {
			if strings.HasSuffix(declaration.AsString(), ".d.ts") {
				found := false
				for _, root := range roots {
					if root == declaration {
						found = true
					}
				}
				if !found {
					roots = append(roots, declaration)
				}
			}
		}
		configuration = configuration.WithFileNames(roots)
	}
	if len(configuration.ContentMappers()) != 0 {
		return nil, fmt.Errorf("content mappers are not supported by this bridge")
	}
	// The compiler fails a build only when its context is cancelled, which the background context never is.
	program, newProgramError := compiler.NewProgram(
		context.Background(),
		compiler.ProgramOptions{Config: configuration, Host: host, SingleThreaded: core.TSTrue},
	)
	if newProgramError != nil {
		return nil, fmt.Errorf("checker built no program: %w", newProgramError)
	}
	for _, file := range configuration.FileNames() {
		if program.GetSourceFile(file) == nil {
			return nil, fmt.Errorf("checker did not load %s", file)
		}
	}
	// Initialize the checker pool in the load phase. Type resolution stays lazy.
	if len(configuration.FileNames()) != 0 {
		_, release := program.GetTypeCheckerForFile(
			context.Background(),
			program.GetSourceFile(configuration.FileNames()[0]),
		)
		release()
	}
	return &Program{Compiler: program, typeIds: make(map[*checker.Type]uint64)}, nil
}

func diagnosticText(diagnostics []*ast.Diagnostic) string {
	var english locale.Locale
	messages := make([]string, len(diagnostics))
	for index, diagnostic := range diagnostics {
		messages[index] = diagnostic.Localize(english)
	}
	return strings.Join(messages, "; ")
}

// Query selects the deepest AST child containing a zero-based UTF-8 byte offset.
// Ranges are half open; leading trivia belongs to the following node. EOF is refused.
// Type errors in the queried TypeScript are allowed, as they are in a lint checker.
func (program *Program) Query(file string, position uint64) (Result, error) {
	path, pathError := Path(file)
	if pathError != nil {
		return Result{}, pathError
	}
	source := program.Compiler.GetSourceFile(tspath.RootedFilePathFromAbsolute(path))
	if source == nil {
		return Result{}, fmt.Errorf("file is not in this program: %s", path)
	}
	if position >= uint64(len(source.Text())) {
		return Result{}, fmt.Errorf("position %d is outside %s", position, path)
	}
	node := ast.GetNodeAtPosition(source, int(position), false)
	typeChecker, release := program.Compiler.GetTypeCheckerForFile(context.Background(), source)
	defer release()
	result := Result{Kind: uint32(node.Kind), Type: typeChecker.TypeToString(typeChecker.GetTypeAtLocation(node))}
	if symbol := typeChecker.GetSymbolAtLocation(node); symbol != nil {
		result.Symbol = ast.EscapeAllInternalSymbolNames(ast.SymbolName(symbol))
	}
	return result, nil
}

// TypeParts identifies an exact AST node, rather than the deepest token at a
// position. A mismatch between parsers is refused instead of querying a neighbor.
// Frames are flags LF UTF-16-length LF TypeToString, with no trailing separator.
func (program *Program) TypeParts(file string, start, end uint64, kind string) (string, error) {
	path, pathError := Path(file)
	if pathError != nil {
		return "", pathError
	}
	source := program.Compiler.GetSourceFile(tspath.RootedFilePathFromAbsolute(path))
	if source == nil {
		return "", fmt.Errorf("file is not in this program: %s", path)
	}
	if start >= end || end > uint64(len(source.Text())) {
		return "", fmt.Errorf("invalid node range")
	}
	// GetNodeAtPosition deliberately skips token kinds (including identifiers).
	// Descend by ranges ourselves so an operand token is selectable too.
	var node *ast.Node
	var find func(*ast.Node) bool
	find = func(candidate *ast.Node) bool {
		if uint64(candidate.Pos()) > start || uint64(candidate.End()) < end {
			return false
		}
		if uint64(candidate.Pos()) == start &&
			uint64(candidate.End()) == end &&
			strings.TrimPrefix(candidate.Kind.String(), "Kind") == kind {
			node = candidate
			return true
		}
		return candidate.ForEachChild(find)
	}
	find(source.AsNode())
	if node == nil {
		return "", fmt.Errorf("no exact %s node at %d:%d in %s", kind, start, end, path)
	}
	typeChecker, release := program.Compiler.GetTypeCheckerForFile(context.Background(), source)
	defer release()
	actual := typeChecker.GetTypeAtLocation(node)
	if constraint := checker.CheckerGetBaseConstraintOfType(typeChecker, actual); constraint != nil {
		actual = constraint
	}
	parts := []*checker.Type{actual}
	if actual.Flags()&checker.TypeFlagsUnion != 0 {
		parts = actual.Types()
	}
	var framed strings.Builder
	for _, part := range parts {
		name := typeChecker.TypeToString(part)
		fmt.Fprintf(&framed, "%d\n%d\n%s", part.Flags(), len(utf16.Encode([]rune(name))), name)
	}
	return framed.String(), nil
}

func (program *Program) exact(file string, start, end uint64, kind string) (*ast.SourceFile, *ast.Node, error) {
	path, pathError := Path(file)
	if pathError != nil {
		return nil, nil, pathError
	}
	source := program.Compiler.GetSourceFile(tspath.RootedFilePathFromAbsolute(path))
	if source == nil {
		return nil, nil, fmt.Errorf("file is not in this program: %s", path)
	}
	if (start >= end && !(start == 0 && end == 0 && kind == "SourceFile" && len(source.Text()) == 0)) ||
		end > uint64(len(source.Text())) {
		return nil, nil, fmt.Errorf("invalid node range")
	}
	// Root-only metadata requests need no descendant index. In particular, a
	// large literal table with no operand queries should not pay for one.
	if start == uint64(source.Pos()) && end == uint64(source.End()) && kind == "SourceFile" {
		return source, source.AsNode(), nil
	}
	ranges := program.exactRanges[source]
	if ranges == nil {
		ranges = make(map[nodeRange][]*ast.Node)
		var index func(*ast.Node)
		index = func(candidate *ast.Node) {
			span := nodeRange{uint64(candidate.Pos()), uint64(candidate.End())}
			ranges[span] = append(ranges[span], candidate)
			candidate.ForEachChild(func(child *ast.Node) bool { index(child); return false })
		}
		// Preorder preserves the original first-match semantics for equal spans.
		index(source.AsNode())
		if program.exactRanges == nil {
			program.exactRanges = make(map[*ast.SourceFile]map[nodeRange][]*ast.Node)
		}
		program.exactRanges[source] = ranges
	}
	for _, candidate := range ranges[nodeRange{start, end}] {
		if candidate.Kind.String() == "Kind"+kind {
			return source, candidate, nil
		}
	}
	return nil, nil, fmt.Errorf("no exact %s node at %d:%d in %s", kind, start, end, file)
}

// Inspect's supported questions are documented in facts.md. Exact nodes and
// opaque per-program type identities are facts, never addresses or owned handles.
func (program *Program) Inspect(file string, start, end uint64, kind, question string) (string, error) {
	source, node, exactError := program.exact(file, start, end, kind)
	if exactError != nil {
		return "", exactError
	}
	typeChecker, release := program.Compiler.GetTypeCheckerForFile(context.Background(), source)
	defer release()
	out := &fields{}
	out.number(1)
	mode := strings.Split(question, "\n")[0]
	out.text(mode)
	switch mode {
	case "symbol-origin":
		if question != mode {
			return "", fmt.Errorf("unexpected symbol-origin suffix")
		}
		symbol := typeChecker.GetSymbolAtLocation(node)
		file := ""
		if symbol != nil && symbol.ValueDeclaration() != nil {
			if sourceFile := ast.GetSourceFileOfNode(symbol.ValueDeclaration()); sourceFile != nil {
				file = sourceFile.FileName().AsString()
			}
		}
		out.text(file)
	case "type-origin", "property-info", "call-count":
		split := strings.SplitN(question, "\n", 3)
		if len(split) < 2 ||
			(mode == "property-info" && len(split) != 3) ||
			(mode != "property-info" && len(split) != 2) {
			return "", fmt.Errorf("invalid metadata question")
		}
		id, parseError := strconv.ParseUint(split[1], 10, 64)
		if parseError != nil ||
			id == 0 ||
			id > uint64(len(program.typesById)) ||
			strconv.FormatUint(id, 10) != split[1] {
			return "", fmt.Errorf("unknown checker type identity")
		}
		subject := program.typesById[id-1]
		if mode == "call-count" {
			out.number(uint64(len(typeChecker.GetSignaturesOfType(subject, checker.SignatureKindCall))))
		} else if mode == "type-origin" {
			writeSymbolOrigin(out, program, subject.Symbol())
		} else {
			writePropertyInfo(out, checker.CheckerGetPropertyOfType(typeChecker, subject, split[2]))
		}
	case "scope-locals":
		if question != mode || node.Kind != ast.KindSourceFile {
			return "", fmt.Errorf("scope-locals requires a SourceFile")
		}
		scopeTables(out, node)
	case "options", "strict-this":
		if question != mode || node.Kind != ast.KindSourceFile {
			return "", fmt.Errorf("%s requires a SourceFile", mode)
		}
		option := program.Compiler.Options().StrictNullChecks
		if mode == "strict-this" {
			option = program.Compiler.Options().NoImplicitThis
		}
		out.yes(program.Compiler.Options().GetStrictOptionValue(option))
	case "assignable":
		split := strings.Split(question, "\n")
		if len(split) != 4 {
			return "", fmt.Errorf("assignable requires target start, end and kind")
		}
		first, e1 := strconv.ParseUint(split[1], 10, 64)
		last, e2 := strconv.ParseUint(split[2], 10, 64)
		if e1 != nil || e2 != nil {
			return "", fmt.Errorf("invalid assignability target")
		}
		_, target, exactError := program.exact(file, first, last, split[3])
		if exactError != nil {
			return "", exactError
		}
		out.yes(checker.CheckerIsTypeAssignableTo(
			typeChecker,
			typeChecker.GetTypeAtLocation(node),
			typeChecker.GetTypeAtLocation(target),
		))
	case "assignable-types":
		split := strings.Split(question, "\n")
		if len(split) != 3 {
			return "", fmt.Errorf("assignable-types requires two type identities")
		}
		selected := make([]*checker.Type, 2)
		for index := range selected {
			id, parseError := strconv.ParseUint(split[index+1], 10, 64)
			if parseError != nil ||
				id == 0 ||
				id > uint64(len(program.typesById)) ||
				strconv.FormatUint(id, 10) != split[index+1] {
				return "", fmt.Errorf("unknown checker type identity")
			}
			selected[index] = program.typesById[id-1]
		}
		out.yes(checker.CheckerIsTypeAssignableTo(typeChecker, selected[0], selected[1]))
	case "enum-types":
		if question != mode {
			return "", fmt.Errorf("unexpected enum question suffix")
		}
		graph := &graph{program: program, checker: typeChecker}
		subject := typeChecker.GetTypeAtLocation(node)
		parts := []*checker.Type{subject}
		if subject.Flags()&checker.TypeFlagsUnion != 0 {
			parts = subject.Types()
		}
		var bases []uint64
		for _, part := range parts {
			if part.Flags()&checker.TypeFlagsEnumLiteral == 0 {
				continue
			}
			base := part
			if symbol := part.Symbol(); symbol != nil &&
				symbol.Flags()&ast.SymbolFlagsEnumMember != 0 &&
				symbol.ValueDeclaration() != nil &&
				symbol.ValueDeclaration().Parent != nil {
				base = typeChecker.GetTypeAtLocation(symbol.ValueDeclaration().Parent)
			}
			bases = append(bases, graph.id(base))
		}
		out.ids(bases)
	case "name", "type-symbol":
		split := strings.Split(question, "\n")
		if len(split) != 2 {
			return "", fmt.Errorf("name requires a type identity")
		}
		id, parseError := strconv.ParseUint(split[1], 10, 64)
		if parseError != nil ||
			id == 0 ||
			id > uint64(len(program.typesById)) ||
			strconv.FormatUint(id, 10) != split[1] {
			return "", fmt.Errorf("unknown checker type identity")
		}
		if mode == "type-symbol" {
			name := ""
			if symbol := program.typesById[id-1].Symbol(); symbol != nil {
				name = symbol.Name()
			}
			out.text(name)
		} else {
			out.text(typeChecker.TypeToString(program.typesById[id-1]))
		}
	case "declarations":
		if question != mode {
			return "", fmt.Errorf("unexpected declaration question suffix")
		}
		switch node.Kind {
		case ast.KindClassDeclaration, ast.KindInterfaceDeclaration:
		default:
			return "", fmt.Errorf("declarations requires a class or interface")
		}
		var symbol *ast.Symbol
		if name := node.Name(); name != nil {
			symbol = typeChecker.GetSymbolAtLocation(name)
		}
		write := func(symbol *ast.Symbol) {
			out.yes(symbol != nil)
			if symbol == nil {
				out.number(0)
				return
			}
			out.number(uint64(len(symbol.Declarations())))
			for _, declaration := range symbol.Declarations() {
				out.text(strings.TrimPrefix(declaration.Kind.String(), "Kind"))
				out.number(uint64(declaration.Pos()))
				out.number(uint64(declaration.End()))
				file := ast.GetSourceFileOfNode(declaration)
				if file == nil {
					// Invariant: every declaration a checker symbol holds was parsed from one of the program's
					// source files, so its chain of parents ends at that file.
					panic("declaration has no source")
				}
				out.text(file.FileName().AsString())
				if name := declaration.Name(); name != nil {
					out.number(uint64(scanner.GetTokenPosOfNode(name, source, false)))
					out.number(uint64(name.End()))
				} else {
					out.number(0)
					out.number(0)
				}
			}
		}
		write(symbol)
		write(node.LocalSymbol())
	case "call-parameters", "apparent-shape", "base-shapes", "call-returns", "property-shape", "contextual-shape",
		"widened-shape", "raw-type", "type", "base-type", "signature", "raw-shape", "type-shape", "signature-shape":
		if question != mode &&
			mode != "property-shape" &&
			mode != "call-parameters" &&
			mode != "apparent-shape" &&
			mode != "base-shapes" {
			return "", fmt.Errorf("unexpected type question suffix")
		}
		graph := &graph{
			program: program,
			checker: typeChecker,
			seen:    make(map[*checker.Type]bool),
			names: !strings.HasSuffix(
				mode,
				"-shape",
			) && mode != "call-returns" && mode != "call-parameters" && mode != "base-shapes",
		}
		var roots []uint64
		var rest []bool
		present := true
		if mode == "call-parameters" || mode == "apparent-shape" || mode == "base-shapes" {
			split := strings.Split(question, "\n")
			if len(split) != 2 {
				return "", fmt.Errorf("type metadata requires an identity")
			}
			id, parseError := strconv.ParseUint(split[1], 10, 64)
			if parseError != nil ||
				id == 0 ||
				id > uint64(len(program.typesById)) ||
				strconv.FormatUint(id, 10) != split[1] {
				return "", fmt.Errorf("unknown checker type identity")
			}
			subject := program.typesById[id-1]
			if mode == "apparent-shape" {
				roots = append(roots, graph.add(checker.CheckerGetApparentType(typeChecker, subject)))
			} else if mode == "base-shapes" {
				symbol := subject.Symbol()
				if symbol != nil && symbol.Flags()&(ast.SymbolFlagsClass|ast.SymbolFlagsInterface) != 0 {
					for _, base := range checker.CheckerGetBaseTypes(
						typeChecker,
						checker.CheckerGetDeclaredTypeOfSymbol(typeChecker, symbol),
					) {
						roots = append(roots, graph.add(base))
					}
				}
			} else {
				for _, signature := range typeChecker.GetSignaturesOfType(subject, checker.SignatureKindCall) {
					parameters := checker.ParametersOfSignature(signature)
					if len(parameters) > 0 {
						roots = append(
							roots,
							graph.add(
								checker.CheckerGetApparentType(
									typeChecker,
									typeChecker.GetTypeOfSymbolAtLocation(parameters[0], node),
								),
							),
						)
					}
				}
			}
		} else if mode == "call-returns" {
			for _, signature := range typeChecker.GetSignaturesOfType(
				typeChecker.GetTypeAtLocation(node),
				checker.SignatureKindCall,
			) {
				roots = append(roots, graph.add(typeChecker.GetReturnTypeOfSignature(signature)))
			}
		} else if mode == "property-shape" {
			split := strings.SplitN(question, "\n", 3)
			if len(split) != 3 {
				return "", fmt.Errorf("property-shape requires type identity and property name")
			}
			id, parseError := strconv.ParseUint(split[1], 10, 64)
			if parseError != nil ||
				id == 0 ||
				id > uint64(len(program.typesById)) ||
				strconv.FormatUint(id, 10) != split[1] {
				return "", fmt.Errorf("unknown checker type identity")
			}
			property := checker.CheckerGetPropertyOfType(typeChecker, program.typesById[id-1], split[2])
			present = property != nil
			if present {
				roots = append(roots, graph.add(typeChecker.GetTypeOfSymbolAtLocation(property, node)))
			}
		} else if mode == "contextual-shape" {
			subjectType := checker.CheckerGetContextualType(typeChecker, node, checker.ContextFlagsNone)
			present = subjectType != nil
			if present {
				roots = append(roots, graph.add(subjectType))
			}
		} else if mode == "signature" || mode == "signature-shape" {
			switch node.Kind {
			case ast.KindCallExpression, ast.KindNewExpression, ast.KindTaggedTemplateExpression:
			default:
				return "", fmt.Errorf("signature requires a call-like node")
			}
			var callee *ast.Node
			if node.Kind == ast.KindTaggedTemplateExpression {
				callee = node.AsTaggedTemplateExpression().Tag
			} else {
				callee = node.Expression()
			}
			roots = append(roots, graph.add(typeChecker.GetTypeAtLocation(callee)))
			signature := typeChecker.GetResolvedSignature(node)
			present = signature != nil
			if signature != nil {
				for _, parameter := range checker.ParametersOfSignature(signature) {
					subjectType := typeChecker.GetTypeOfSymbolAtLocation(parameter, node)
					if subjectType == nil {
						continue
					}
					isRest := len(parameter.Declarations()) > 0 &&
						parameter.Declarations()[0].Kind == ast.KindParameter &&
						parameter.Declarations()[0].AsParameterDeclaration().DotDotDotToken != nil
					if isRest {
						subjectType = constrained(typeChecker, subjectType)
						root := graph.add(subjectType)
						// The number index is needed only for a signature's rest parameter.
						element := graph.add(
							checker.CheckerGetIndexTypeOfType(
								typeChecker,
								subjectType,
								checker.NumberTypeOfChecker(typeChecker),
							),
						)
						for index := range graph.records {
							if graph.records[index].id == root {
								graph.records[index].element = element
							}
						}
						roots = append(roots, root)
					} else {
						roots = append(roots, graph.add(subjectType))
					}
					rest = append(rest, isRest)
					if isRest {
						break
					}
				}
			}
		} else {
			subjectType := typeChecker.GetTypeAtLocation(node)
			if mode != "raw-type" && mode != "raw-shape" && mode != "widened-shape" {
				subjectType = constrained(typeChecker, subjectType)
			}
			if mode == "widened-shape" {
				subjectType = checker.CheckerGetWidenedType(typeChecker, subjectType)
			}
			if mode == "base-type" {
				subjectType = checker.CheckerGetBaseTypeOfLiteralType(typeChecker, subjectType)
			}
			roots = append(roots, graph.add(subjectType))
		}
		out.yes(program.Compiler.Options().GetStrictOptionValue(program.Compiler.Options().StrictNullChecks))
		out.yes(present)
		out.ids(roots)
		out.number(uint64(len(rest)))
		for _, isRest := range rest {
			out.yes(isRest)
		}
		graph.write(out)
	default:
		return "", fmt.Errorf("unsupported checker question: %s", question)
	}
	return out.String(), nil
}
