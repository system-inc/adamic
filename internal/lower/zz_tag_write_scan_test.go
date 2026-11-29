package lower

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/bundled"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/microsoft/TypeScript/tsc/shim/compiler"
	"github.com/microsoft/TypeScript/tsc/shim/core"
	"github.com/microsoft/TypeScript/tsc/shim/locale"
	"github.com/microsoft/TypeScript/tsc/shim/scanner"
	"github.com/microsoft/TypeScript/tsc/shim/tsoptions"
	"github.com/microsoft/TypeScript/tsc/shim/tspath"
	"github.com/microsoft/TypeScript/tsc/shim/vfs/osvfs"
	"github.com/system-inc/adamic/internal/load"
)

func TestTagWriteScan(t *testing.T) {
	input := os.Getenv("ADAMIC_TAG_WRITE_SCAN")
	if input == "" {
		t.Skip("set ADAMIC_TAG_WRITE_SCAN to a tsconfig or entry .ts")
	}
	scanTagWrites(t, os.Stdout, input, "kind")
}

func scanTagWrites(t *testing.T, out io.Writer, input, tag string) {
	t.Helper()
	path, err := filepath.Abs(input)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	path = filepath.ToSlash(path)
	dir := filepath.ToSlash(filepath.Dir(path))
	fs := bundled.WrapFS(osvfs.FS())
	host := compiler.NewCachedFSCompilerHost(fs, bundled.LibPath(), nil, nil, nil)
	var config *tsoptions.ParsedCommandLine
	if strings.HasSuffix(path, ".json") {
		var diagnostics []*ast.Diagnostic
		config, diagnostics = tsoptions.GetParsedCommandLineOfConfigFile(tspath.RootedFilePathFromAbsolute(path), &core.CompilerOptions{}, nil, fs, nil)
		if config != nil {
			diagnostics = append(diagnostics, config.GetConfigFileParsingDiagnostics()...)
		}
		for _, diagnostic := range diagnostics {
			t.Errorf("tsconfig: %s", diagnostic.Localize(locale.Locale{}))
		}
		if len(diagnostics) != 0 {
			t.FailNow()
		}
	} else {
		options := &core.CompilerOptions{Strict: core.TSTrue, NoEmit: core.TSTrue, Target: core.ScriptTargetESNext, Module: core.ModuleKindESNext, ModuleResolution: core.ModuleResolutionKindBundler, Types: []string{}}
		config = tsoptions.NewParsedCommandLine(options, []tspath.RootedFilePath{tspath.RootedFilePathFromAbsolute(path)}, nil, tspath.RootedDirectoryPathFromAbsolute(dir), fs.CaseSensitivity())
	}
	if config == nil {
		t.Fatalf("could not load %s", path)
	}
	program := compiler.NewProgram(compiler.ProgramOptions{Config: config, Host: host, SingleThreaded: core.TSTrue})
	s := tagWriteScanner{tag: tag, out: out, dir: dir, newOnly: map[*ast.Node]bool{}}
	if len(program.GetSourceFiles()) == 0 {
		t.Fatalf("no source files for %s", path)
	}
	for _, file := range program.GetSourceFiles() {
		s.file = file
		c, release := program.GetTypeCheckerForFile(context.Background(), file)
		if c != s.checker {
			s.checker = c
			factory := ast.NewNodeFactory(ast.NodeFactoryHooks{})
			literal := factory.NewStringLiteral(tag, ast.TokenFlagsNone)
			statement := factory.NewExpressionStatement(literal)
			literal.Parent, statement.Parent = statement, file.AsNode()
			s.tagType = c.GetTypeAtLocation(literal)
			if s.tagType.Flags()&checker.TypeFlagsStringLiteral == 0 {
				t.Fatal("checker did not resolve the tag name as a string literal")
			}
		}
		tagScanWalk(file.AsNode(), s.visit)
		release()
	}
	fmt.Fprintf(out, "TAGWRITES %d %d %d %d\n", s.byType, s.byWindow, s.byNarrowing, s.unclassified)
}

type tagWriteScanner struct {
	tagType                                     *checker.Type
	newOnly                                     map[*ast.Node]bool
	tag, dir                                    string
	out                                         io.Writer
	file                                        *ast.SourceFile
	checker                                     *checker.Checker
	byType, byWindow, byNarrowing, unclassified int
}

func tagScanWalk(node *ast.Node, visit func(*ast.Node)) {
	visit(node)
	node.ForEachChild(func(child *ast.Node) bool {
		tagScanWalk(child, visit)
		return false
	})
}

func (s *tagWriteScanner) mayCarry(t *checker.Type, source bool) bool {
	flags := t.Flags()
	if flags&(checker.TypeFlagsAny|checker.TypeFlagsUnknown|checker.TypeFlagsTypeParameter) != 0 {
		return true
	}
	if flags&(checker.TypeFlagsUnion|checker.TypeFlagsIntersection) != 0 {
		for _, member := range t.Types() {
			if s.mayCarry(member, source) {
				return true
			}
		}
	}
	if p := s.checker.GetPropertyOfType(t, s.tag); p != nil {
		if source || tagScanLiteralType(s.checker.GetTypeOfSymbol(p)) {
			return true
		}
	}
	return checker.Checker_getApplicableIndexInfo(s.checker, t, s.tagType) != nil
}

func tagScanLiteralType(t *checker.Type) bool {
	if t.Flags()&checker.TypeFlagsUnion != 0 {
		for _, member := range t.Types() {
			if !tagScanLiteralType(member) {
				return false
			}
		}
		return true
	}
	return t.Flags()&(checker.TypeFlagsStringLiteral|checker.TypeFlagsNumberLiteral|checker.TypeFlagsBigIntLiteral|checker.TypeFlagsBooleanLiteral|checker.TypeFlagsNull|checker.TypeFlagsUndefined|checker.TypeFlagsEnumLiteral) != 0
}

func (s *tagWriteScanner) visit(node *ast.Node) {
	switch node.Kind {
	case ast.KindBinaryExpression:
		binary := node.AsBinaryExpression()
		if ast.IsAssignmentOperator(binary.OperatorToken.Kind) {
			// Defaulted destructuring targets are visited as their own assignment.
			s.target(node, binary.Left)
		}
	case ast.KindPrefixUnaryExpression:
		unary := node.AsPrefixUnaryExpression()
		if unary.Operator == ast.KindPlusPlusToken || unary.Operator == ast.KindMinusMinusToken {
			s.target(node, unary.Operand)
		}
	case ast.KindPostfixUnaryExpression:
		s.target(node, node.AsPostfixUnaryExpression().Operand)
	case ast.KindDeleteExpression:
		s.target(node, node.AsDeleteExpression().Expression)
	case ast.KindForInStatement, ast.KindForOfStatement:
		s.target(node, node.AsForInOrOfStatement().Initializer)
	case ast.KindCallExpression, ast.KindNewExpression:
		s.call(node)
	}
}

func (s *tagWriteScanner) target(where, target *ast.Node) {
	if target == nil {
		return
	}
	target = ast.SkipParentheses(target)
	switch target.Kind {
	case ast.KindPropertyAccessExpression:
		p := target.AsPropertyAccessExpression()
		if target.Name().Text() == s.tag {
			s.write(where, p.Expression, nil, 1, s.tag)
		} else {
			s.byType++
		}
	case ast.KindElementAccessExpression:
		p := target.AsElementAccessExpression()
		s.write(where, p.Expression, p.ArgumentExpression, 2, "[]")
	case ast.KindObjectLiteralExpression:
		for _, property := range target.AsObjectLiteralExpression().Properties.Nodes {
			switch property.Kind {
			case ast.KindPropertyAssignment:
				s.target(where, property.AsPropertyAssignment().Initializer)
			case ast.KindSpreadAssignment:
				s.target(where, property.AsSpreadAssignment().Expression)
			}
		}
	case ast.KindArrayLiteralExpression:
		for _, element := range target.AsArrayLiteralExpression().Elements.Nodes {
			if element.Kind == ast.KindSpreadElement {
				element = element.AsSpreadElement().Expression
			}
			s.target(where, element)
		}
	}
}

func (s *tagWriteScanner) write(where, receiver, key *ast.Node, rule int, form string) {
	if key != nil {
		key = ast.SkipParentheses(key)
		if key.Kind == ast.KindStringLiteral || key.Kind == ast.KindNoSubstitutionTemplateLiteral {
			if key.Text() != s.tag {
				s.byType++
				return
			}
			form += " " + fmt.Sprintf("%q", key.Text())
		}
	}
	typ := s.checker.GetTypeAtLocation(receiver)
	if rule != 3 && !s.mayCarry(typ, false) {
		s.byType++
		return
	}
	keyReceiver := receiver
	if key != nil && where.Kind == ast.KindCallExpression {
		keyReceiver = ast.SkipParentheses(where.Arguments()[0])
	}
	if key != nil && s.narrowed(where, key, keyReceiver) {
		s.byNarrowing++
		return
	}
	if rule != 4 && s.inWindow(where, receiver) {
		s.byWindow++
		return
	}
	if typ.Flags()&(checker.TypeFlagsAny|checker.TypeFlagsUnknown) != 0 {
		rule = 4
	}
	s.report(where, typ, rule, form)
}

func (s *tagWriteScanner) report(where *ast.Node, typ *checker.Type, rule int, form string) {
	s.unclassified++
	pos := scanner.GetTokenPosOfNode(where, s.file, false)
	line, col := scanner.GetLineAndCharacterOfPosition(s.file, pos)
	file := s.file.FileName().AsString()
	if rel, err := filepath.Rel(s.dir, file); err == nil {
		file = filepath.ToSlash(rel)
	}
	receiverType := strings.Join(strings.Fields(s.checker.TypeToString(typ)), " ")
	fmt.Fprintf(s.out, "TAGWRITE %s:%d:%d %d %s %s\n", file, line+1, col+1, rule, receiverType, form)
}

func (s *tagWriteScanner) call(where *ast.Node) {
	callee := ast.SkipParentheses(where.Expression())
	args := where.Arguments()
	if where.Kind == ast.KindCallExpression {
		form := s.reflectiveCall(callee)
		switch form {
		case "Object.assign", "Object.defineProperties":
			// Object literal spread creates a fresh object. A literal with
			// spread used as an assign source is checked here by its type.
			if len(args) != 0 && args[0].Kind != ast.KindSpreadElement {
				for _, source := range args[1:] {
					if source.Kind == ast.KindSpreadElement || s.mayCarry(s.checker.GetTypeAtLocation(source), true) {
						s.write(where, args[0], nil, 3, form)
						return
					}
				}
				s.byType++
				return
			}
		case "Object.defineProperty", "Reflect.set", "Reflect.defineProperty", "Reflect.deleteProperty":
			if len(args) >= 2 && args[0].Kind != ast.KindSpreadElement && args[1].Kind != ast.KindSpreadElement {
				receiver := args[0]
				if form == "Reflect.set" && len(args) >= 4 && !s.mayCarry(s.checker.GetTypeAtLocation(receiver), false) {
					receiver = args[3]
				}
				s.write(where, receiver, args[1], 2, form)
				return
			}
		}
	}
	sig := s.checker.GetResolvedSignature(where)
	if sig != nil && sig.Declaration() != nil && sig.Declaration().Kind == ast.KindFunctionDeclaration && sig.Declaration().Body() != nil && callee.Kind == ast.KindIdentifier {
		return
	}
	var receiver *ast.Node
	switch callee.Kind {
	case ast.KindPropertyAccessExpression, ast.KindElementAccessExpression:
		receiver = callee.Expression()
	}
	// Report the first possible affected receiver per call.
	for _, candidate := range append([]*ast.Node{receiver}, args...) {
		if candidate == nil {
			continue
		}
		if candidate.Kind == ast.KindSpreadElement {
			typ := s.checker.GetTypeAtLocation(candidate.AsSpreadElement().Expression)
			element := s.checker.GetIndexTypeOfType(typ, s.checker.GetNumberType())
			if element == nil || s.mayCarry(element, false) {
				s.report(where, typ, 4, "call spread")
				return
			}
			continue
		}
		if s.mayCarry(s.checker.GetTypeAtLocation(candidate), false) {
			s.write(where, candidate, nil, 4, "call")
			return
		}
	}
}

func (s *tagWriteScanner) reflectiveCall(callee *ast.Node) string {
	var name string
	switch callee.Kind {
	case ast.KindPropertyAccessExpression:
		name = callee.Name().Text()
	case ast.KindElementAccessExpression:
		key := ast.SkipParentheses(callee.AsElementAccessExpression().ArgumentExpression)
		if key.Kind != ast.KindStringLiteral && key.Kind != ast.KindNoSubstitutionTemplateLiteral {
			return ""
		}
		name = key.Text()
	default:
		return ""
	}
	owner := ast.SkipParentheses(callee.Expression())
	if owner.Kind == ast.KindIdentifier && (owner.Text() == "Object" || owner.Text() == "Reflect") && s.libraryGlobal(owner) {
		return owner.Text() + "." + name
	}
	return ""
}

func (s *tagWriteScanner) libraryGlobal(node *ast.Node) bool {
	symbol := s.checker.GetSymbolAtLocation(node)
	if symbol != nil {
		for _, declaration := range symbol.Declarations {
			if file := ast.GetSourceFileOfNode(declaration); file != nil && load.IsLibrary(file) {
				return true
			}
		}
	}
	return false
}

func (s *tagWriteScanner) narrowed(where, key, receiver *ast.Node) bool {
	if key.Kind != ast.KindIdentifier || !tagScanStringKey(s.checker.GetTypeAtLocation(key)) {
		return false
	}
	symbol := s.checker.GetSymbolAtLocation(key)
	if symbol == nil {
		return false
	}
	stable := false
	if declaration := symbol.ValueDeclaration; declaration != nil && declaration.Kind == ast.KindVariableDeclaration {
		stable = declaration.Parent.Flags&ast.NodeFlagsConst != 0
	}
	if !stable && receiver.Kind != ast.KindIdentifier && receiver.Kind != ast.KindThisKeyword {
		return false
	}
	guard := func(condition *ast.Node, operator ast.Kind) bool {
		condition = ast.SkipParentheses(condition)
		if condition.Kind != ast.KindBinaryExpression {
			return false
		}
		binary := condition.AsBinaryExpression()
		if binary.OperatorToken.Kind != operator {
			return false
		}
		left, right := ast.SkipParentheses(binary.Left), ast.SkipParentheses(binary.Right)
		if left.Kind == ast.KindStringLiteral {
			left, right = right, left
		}
		return right.Kind == ast.KindStringLiteral && right.Text() == s.tag &&
			left.Kind == ast.KindIdentifier && s.checker.GetSymbolAtLocation(left) == symbol
	}
	// A const key stays narrowed across intervening statements. For mutable
	// keys require the write to immediately follow the guard on its path.
	for child := where; child.Parent != nil; child = child.Parent {
		parent := child.Parent
		switch parent.Kind {
		case ast.KindExpressionStatement, ast.KindParenthesizedExpression:
			continue
		case ast.KindIfStatement:
			branch := parent.AsIfStatement()
			if child == branch.ThenStatement && guard(branch.Expression, ast.KindExclamationEqualsEqualsToken) {
				return true
			}
			if stable && (child == branch.ThenStatement || child == branch.ElseStatement) {
				continue
			}
		case ast.KindBinaryExpression:
			binary := parent.AsBinaryExpression()
			return child == binary.Right && binary.OperatorToken.Kind == ast.KindAmpersandAmpersandToken &&
				guard(binary.Left, ast.KindExclamationEqualsEqualsToken)
		case ast.KindBlock:
			statements := parent.AsBlock().Statements.Nodes
			if len(statements) > 0 && child == statements[0] {
				continue
			}
			if len(statements) < 2 || !stable && child != statements[1] || statements[0].Kind != ast.KindIfStatement {
				return false
			}
			switch parent.Parent.Kind {
			case ast.KindForStatement, ast.KindForInStatement, ast.KindForOfStatement, ast.KindWhileStatement, ast.KindDoStatement:
				skip := statements[0].AsIfStatement()
				then := skip.ThenStatement
				if then.Kind == ast.KindBlock && len(then.AsBlock().Statements.Nodes) == 1 {
					then = then.AsBlock().Statements.Nodes[0]
				}
				return skip.ElseStatement == nil && then.Kind == ast.KindContinueStatement &&
					then.AsContinueStatement().Label == nil && guard(skip.Expression, ast.KindEqualsEqualsEqualsToken)
			}
			if stable {
				continue
			}
		}
		return false
	}
	return false
}

func tagScanStringKey(t *checker.Type) bool {
	if t.Flags()&checker.TypeFlagsUnion != 0 {
		for _, member := range t.Types() {
			if !tagScanStringKey(member) {
				return false
			}
		}
		return true
	}
	return t.Flags()&checker.TypeFlagsStringLike != 0
}

func (s *tagWriteScanner) inWindow(where, receiver *ast.Node) bool {
	if ast.SkipParentheses(receiver).Kind != ast.KindThisKeyword || where.Kind != ast.KindBinaryExpression {
		return false
	}
	binary := where.AsBinaryExpression()
	if binary.OperatorToken.Kind != ast.KindEqualsToken ||
		(binary.Left.Kind != ast.KindPropertyAccessExpression && binary.Left.Kind != ast.KindElementAccessExpression) {
		return false
	}
	if where.Parent.Kind != ast.KindExpressionStatement || !tagScanWithoutThis(binary.Right) || !s.constructionField(binary.Left) {
		return false
	}
	// Only follow straight-line blocks and conditional branches. A loop could
	// execute an escape after the write and then revisit it.
	for child := where.Parent; child.Parent != nil; child = child.Parent {
		parent := child.Parent
		switch parent.Kind {
		case ast.KindBlock:
			for _, previous := range parent.AsBlock().Statements.Nodes {
				if previous == child {
					break
				}
				if !s.beforeEscape(previous) {
					return false
				}
			}
		case ast.KindIfStatement:
			if !tagScanWithoutThis(parent.AsIfStatement().Expression) {
				return false
			}
		case ast.KindConstructor, ast.KindFunctionDeclaration:
			return child == parent.Body() && s.startsWithFreshThis(parent)
		default:
			return false
		}
	}
	return false
}

func (s *tagWriteScanner) startsWithFreshThis(owner *ast.Node) bool {
	if owner.Kind == ast.KindConstructor {
		for _, member := range owner.Parent.Members() {
			if member.Kind == ast.KindPropertyDeclaration {
				if init := member.AsPropertyDeclaration().Initializer; init != nil && !tagScanWithoutThis(init) {
					return false
				}
			}
		}
	} else if !s.functionConstructor(owner) {
		return false
	}
	for _, parameter := range owner.Parameters() {
		if init := parameter.AsParameterDeclaration().Initializer; init != nil && !tagScanWithoutThis(init) {
			return false
		}
	}
	return true
}

func (s *tagWriteScanner) constructionField(target *ast.Node) bool {
	receiver := target.Expression()
	var name string
	if target.Kind == ast.KindPropertyAccessExpression {
		name = target.Name().Text()
	} else {
		key := ast.SkipParentheses(target.AsElementAccessExpression().ArgumentExpression)
		if key.Kind != ast.KindStringLiteral && key.Kind != ast.KindNoSubstitutionTemplateLiteral {
			return false
		}
		name = key.Text()
	}
	property := s.checker.GetPropertyOfType(s.checker.GetTypeAtLocation(receiver), name)
	return property != nil && property.Flags&(ast.SymbolFlagsGetAccessor|ast.SymbolFlagsSetAccessor) == 0
}

func (s *tagWriteScanner) beforeEscape(statement *ast.Node) bool {
	if tagScanWithoutThis(statement) {
		return true
	}
	if statement.Kind != ast.KindExpressionStatement || statement.Expression().Kind != ast.KindBinaryExpression {
		return false
	}
	init := statement.Expression().AsBinaryExpression()
	return init.OperatorToken.Kind == ast.KindEqualsToken &&
		(init.Left.Kind == ast.KindPropertyAccessExpression || init.Left.Kind == ast.KindElementAccessExpression) &&
		init.Left.Expression().Kind == ast.KindThisKeyword && tagScanWithoutThis(init.Right) && s.constructionField(init.Left)
}

// Require a module-local function with at least one observed construction and
// no uses except as a new callee. Casts directly around a new callee are transparent.
func (s *tagWriteScanner) functionConstructor(owner *ast.Node) bool {
	if owner.Kind != ast.KindFunctionDeclaration || owner.Name() == nil || !closedKindDeclaresThis(owner) ||
		ast.HasSyntacticModifier(owner, ast.ModifierFlagsExport|ast.ModifierFlagsAsync) ||
		!ast.IsExternalModule(s.file) {
		return false
	}
	if result, seen := s.newOnly[owner]; seen {
		return result
	}
	symbol := s.checker.GetSymbolAtLocation(owner.Name())
	seenNew, otherUse := false, symbol == nil
	tagScanWalk(s.file.AsNode(), func(node *ast.Node) {
		if otherUse || node == owner.Name() || node.Kind != ast.KindIdentifier || ast.IsPartOfTypeNode(node) {
			return
		}
		use := s.checker.GetSymbolAtLocation(node)
		if node.Parent.Kind == ast.KindShorthandPropertyAssignment {
			use = s.checker.GetShorthandAssignmentValueSymbol(node.Parent)
		}
		if use != symbol {
			return
		}
		ref := node
		for parent := ref.Parent; parent != nil; parent = ref.Parent {
			switch parent.Kind {
			case ast.KindParenthesizedExpression, ast.KindAsExpression, ast.KindTypeAssertionExpression, ast.KindNonNullExpression:
				ref = parent
				continue
			case ast.KindNewExpression:
				if parent.Expression() == ref {
					seenNew = true
					return
				}
			}
			break
		}
		otherUse = true
	})
	s.newOnly[owner] = seenNew && !otherUse
	return s.newOnly[owner]
}

func tagScanWithoutThis(expression *ast.Node) bool {
	free := true
	tagScanWalk(expression, func(node *ast.Node) {
		free = free && node.Kind != ast.KindThisKeyword && node.Kind != ast.KindSuperKeyword
	})
	return free
}

func TestTagWriteScanFixture(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "fixture.ts")
	const fixture = `class Tagged {
    kind: "a" | "b";
    constructor() { this.kind = "a"; }
}
declare const dst: Tagged;
declare const src: Tagged;
declare const opaque: any;
for (const k in src) {
    if (k === "kind") continue;
    dst[k] = src[k];
}
for (const k in src) {
    dst[k] = src[k];
}
Object.assign(dst, src);
opaque.kind = "b";
`
	if err := os.WriteFile(path, []byte(fixture), 0600); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(dir, "tsconfig.json")
	if err := os.WriteFile(config, []byte(`{"compilerOptions":{"strict":true,"target":"esnext","types":[]},"files":["fixture.ts"]}`), 0600); err != nil {
		t.Fatal(err)
	}
	const want = "TAGWRITE fixture.ts:13:5 2 Tagged []\n" +
		"TAGWRITE fixture.ts:15:1 3 Tagged Object.assign\n" +
		"TAGWRITE fixture.ts:16:1 4 any kind\n" +
		"TAGWRITES 0 1 1 3\n"
	for _, input := range []string{path, config} {
		t.Run(filepath.Base(input), func(t *testing.T) {
			var out bytes.Buffer
			scanTagWrites(t, &out, input, "kind")
			if out.String() != want {
				t.Fatalf("got:\n%swant:\n%s", &out, want)
			}
			t.Logf("\n%s", &out)
		})
	}
}
