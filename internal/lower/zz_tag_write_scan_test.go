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
	roots := []string{path}
	if strings.HasSuffix(path, ".json") {
		fs := bundled.WrapFS(osvfs.FS())
		config, diagnostics := tsoptions.GetParsedCommandLineOfConfigFile(
			tspath.RootedFilePathFromAbsolute(path), &core.CompilerOptions{}, nil, fs, nil)
		if config != nil {
			diagnostics = append(diagnostics, config.GetConfigFileParsingDiagnostics()...)
		}
		for _, diagnostic := range diagnostics {
			t.Errorf("tsconfig: %s", diagnostic.Localize(locale.Locale{}))
		}
		if len(diagnostics) != 0 {
			t.FailNow()
		}
		if config == nil {
			t.Fatalf("could not load %s", path)
		}
		roots = nil
		for _, root := range config.FileNames() {
			roots = append(roots, root.AsString())
		}
	}
	program, err := load.UncheckedWithNode(roots)
	if err != nil {
		t.Fatal(err)
	}
	files := program.GetSourceFiles()
	if len(files) == 0 {
		t.Fatalf("no source files for %s", path)
	}
	// Use one checker throughout so carrier types can be compared across files.
	c, release := program.GetTypeCheckerForFile(context.Background(), files[0])
	defer release()
	fmt.Fprintln(out, tagScanNodeTypes(c, files))
	s := tagWriteScanner{
		tag: tag, dir: dir, out: out, checker: c,
		files: map[*ast.SourceFile]bool{}, carriers: map[*checker.Type]*checker.Type{},
		receiverCache: map[*checker.Type]bool{},
	}
	for _, file := range files {
		s.files[file] = true
		tagScanWalk(file.AsNode(), func(node *ast.Node) {
			s.collectCarrier(node)
			s.findWritingBuiltinUse(node)
		})
	}
	for _, file := range files {
		tagScanWalk(file.AsNode(), s.visit)
	}
	s.reportGenericWrites(files)
	fmt.Fprintf(out, "TAGWRITES %d %d %d %d\n", s.byType, s.byWindow, s.byNarrowing, s.unclassified)
}

func tagScanNodeTypes(c *checker.Checker, files []*ast.SourceFile) string {
	status, fsType := "missing", "<absent>"
	for _, file := range files {
		if load.IsNodeLibrary(file) {
			status = "loaded"
		}
		if !file.IsDeclarationFile && filepath.Base(file.FileName().AsString()) == "sys.ts" {
			tagScanWalk(file.AsNode(), func(node *ast.Node) {
				if node.Kind == ast.KindNamespaceImport && node.Name().Text() == "_fs" {
					fsType = c.TypeToString(c.GetTypeAtLocation(node.Name()))
				}
			})
		}
	}
	return fmt.Sprintf("TAGSCAN node-types %s _fs=%s", status, fsType)
}

type tagWriteScanner struct {
	genericWrites                               []tagScanGenericWrite
	builtinUse                                  *ast.Node
	reach                                       *tagScanReach
	files                                       map[*ast.SourceFile]bool
	carriers                                    map[*checker.Type]*checker.Type
	receiverCache                               map[*checker.Type]bool
	tag, dir                                    string
	out                                         io.Writer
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

func (s *tagWriteScanner) collectCarrier(node *ast.Node) {
	var typ *checker.Type
	switch node.Kind {
	case ast.KindInterfaceDeclaration, ast.KindClassDeclaration, ast.KindClassExpression, ast.KindTypeAliasDeclaration:
		if symbol := s.checker.GetSymbolOfDeclaration(node); symbol != nil {
			typ = s.checker.GetDeclaredTypeOfSymbol(symbol)
		}
	case ast.KindTypeLiteral:
		typ = s.checker.GetTypeFromTypeNode(node)
	}
	if typ == nil {
		return
	}
	members := []*checker.Type{typ}
	if typ.Flags()&checker.TypeFlagsUnion != 0 {
		members = typ.Types()
	}
	for _, member := range members {
		if member.Flags()&(checker.TypeFlagsObject|checker.TypeFlagsIntersection) == 0 || s.carriers[member] != nil {
			continue
		}
		if property := s.checker.GetPropertyOfType(member, s.tag); property != nil {
			tagType := s.checker.GetTypeOfSymbol(property)
			if tagScanLiteralType(tagType) {
				s.carriers[member] = tagType
			}
		}
	}
}

func (s *tagWriteScanner) mayReceiveTag(t *checker.Type) bool {
	if result, ok := s.receiverCache[t]; ok {
		return result
	}
	result := s.checkReceiver(t)
	s.receiverCache[t] = result
	return result
}

func (s *tagWriteScanner) checkReceiver(t *checker.Type) bool {
	if t.Flags()&(checker.TypeFlagsAny|checker.TypeFlagsUnknown) != 0 {
		return true
	}
	if t.Flags()&checker.TypeFlagsTypeParameter != 0 {
		constraint := s.checker.GetBaseConstraintOfType(t)
		return constraint == nil || constraint == t || s.mayReceiveTag(constraint)
	}
	if t.Flags()&checker.TypeFlagsUnion != 0 {
		for _, member := range t.Types() {
			if s.mayReceiveTag(member) {
				return true
			}
		}
		return false
	}
	if t.Flags()&(checker.TypeFlagsObject|checker.TypeFlagsIntersection|checker.TypeFlagsNonPrimitive) == 0 {
		return false
	}
	for carrier := range s.carriers {
		if s.checker.IsTypeAssignableTo(carrier, t) {
			return true
		}
	}
	return false
}

// Sources can introduce a property even when the destination is not currently
// a carrier. Check an explicit property or an applicable index on the source.
func (s *tagWriteScanner) maySupplyTag(t *checker.Type) bool {
	if t.Flags()&(checker.TypeFlagsAny|checker.TypeFlagsUnknown|checker.TypeFlagsTypeParameter) != 0 {
		return true
	}
	if t.Flags()&(checker.TypeFlagsUnion|checker.TypeFlagsIntersection) != 0 {
		for _, member := range t.Types() {
			if s.maySupplyTag(member) {
				return true
			}
		}
	}
	return s.checker.GetPropertyOfType(t, s.tag) != nil ||
		s.checker.GetIndexTypeOfType(t, s.checker.GetStringType()) != nil
}

func (s *tagWriteScanner) mayWriteTagValue(value, receiver *checker.Type) bool {
	switch {
	case value.Flags()&checker.TypeFlagsNever != 0:
		return false
	case value.Flags()&(checker.TypeFlagsAny|checker.TypeFlagsUnknown) != 0:
		return true
	case value.Flags()&checker.TypeFlagsInstantiable != 0:
		constraint := s.checker.GetBaseConstraintOfType(value)
		return constraint == nil || constraint == value || s.mayWriteTagValue(constraint, receiver)
	case value.Flags()&checker.TypeFlagsUnion != 0:
		for _, member := range value.Types() {
			if s.mayWriteTagValue(member, receiver) {
				return true
			}
		}
		return false
	}
	if len(s.carriers) == 0 {
		return true
	}
	for carrier, tag := range s.carriers {
		if s.carrierFits(carrier, receiver) && s.valueOverlapsTag(value, tag) {
			return true
		}
	}
	return false
}

func (s *tagWriteScanner) carrierFits(carrier, receiver *checker.Type) bool {
	switch {
	case receiver.Flags()&(checker.TypeFlagsAny|checker.TypeFlagsUnknown) != 0:
		return true
	case receiver.Flags()&checker.TypeFlagsTypeParameter != 0:
		constraint := s.checker.GetBaseConstraintOfType(receiver)
		return constraint == nil || constraint == receiver || s.carrierFits(carrier, constraint)
	case receiver.Flags()&checker.TypeFlagsUnion != 0:
		for _, member := range receiver.Types() {
			if s.carrierFits(carrier, member) {
				return true
			}
		}
		return false
	default:
		return s.checker.IsTypeAssignableTo(carrier, receiver)
	}
}

func (s *tagWriteScanner) valueOverlapsTag(value, tag *checker.Type) bool {
	if tag.Flags()&checker.TypeFlagsUnion != 0 {
		for _, literal := range tag.Types() {
			if s.valueOverlapsTag(value, literal) {
				return true
			}
		}
		return false
	}
	return s.checker.IsTypeAssignableTo(tag, value) || s.checker.IsTypeAssignableTo(value, tag)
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
	case ast.KindSpreadAssignment, ast.KindSpreadElement:
		if (node.Parent.Kind == ast.KindObjectLiteralExpression || node.Parent.Kind == ast.KindArrayLiteralExpression) &&
			!ast.IsAssignmentTarget(node.Parent) {
			s.byType++
		}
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
			s.write(where, p.Expression, nil, nil, 1, s.tag)
		} else {
			s.byType++
		}
	case ast.KindElementAccessExpression:
		p := target.AsElementAccessExpression()
		var value *ast.Node
		if where.Kind == ast.KindBinaryExpression {
			binary := where.AsBinaryExpression()
			if ast.SkipParentheses(binary.Left) == target && (binary.OperatorToken.Kind == ast.KindEqualsToken || ast.IsLogicalOrCoalescingAssignmentOperator(binary.OperatorToken.Kind)) {
				value = binary.Right
			}
		}
		s.write(where, p.Expression, p.ArgumentExpression, value, 2, "[]")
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

func (s *tagWriteScanner) write(where, receiver, key, value *ast.Node, rule int, form string) {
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
	if !s.mayReceiveTag(typ) {
		s.byType++
		return
	}
	if key != nil {
		if loop := s.forInKeyLoop(where, key); loop != nil {
			if s.guardedForInKey(where, key, loop) {
				s.byNarrowing++
				s.writeRow("TAGCLEAR", where, typ, rule, form, "key guarded off the tag")
				return
			}
		} else if s.narrowed(where, key, ast.SkipParentheses(receiver)) {
			s.byNarrowing++
			return
		}
	}
	if rule != 4 && s.inWindow(where, receiver) {
		s.byWindow++
		return
	}
	opaque := typ.Flags()&(checker.TypeFlagsAny|checker.TypeFlagsUnknown) != 0
	if value != nil && !opaque && !s.mayWriteTagValue(s.checker.GetTypeAtLocation(value), typ) {
		s.byType++
		return
	}
	reason := "tag write outside construction window"
	if rule == 2 {
		reason = "key may name tag and write can change it"
	}
	if rule == 3 {
		reason = "source may supply tag to existing target"
	}
	switch form {
	case "Object.setPrototypeOf", "Reflect.setPrototypeOf":
		reason = "prototype change on a possibly tagged target"
	case "Error.captureStackTrace":
		reason = "stack write on a possibly tagged target"
	}
	if opaque && rule != 3 {
		rule = 4
		reason = "receiver is any or unknown"
		if key != nil {
			form += fmt.Sprintf(" receiver=%q", s.nodeText(receiver))
		}
	}
	if key != nil && (rule == 2 || opaque) {
		if s.reach == nil {
			s.reach = newTagScanReach(s)
		}
		var producers []tagScanProducer
		reason, producers = s.reach.reason(receiver)
		for _, producer := range producers {
			excerpt := []rune(s.nodeText(producer.node))
			if len(excerpt) > 80 {
				excerpt = excerpt[:80]
			}
			form += fmt.Sprintf(" producer=%s %q why=%s", s.location(producer.node), string(excerpt), producer.why)
		}
		if reason == "no tagged allocation reaches" {
			s.byType++
			s.writeRow("TAGCLEAR", where, typ, rule, form, reason)
			return
		}
	}
	if key != nil {
		s.recordGenericWrite(where)
	}
	s.report(where, typ, rule, form, reason)
}

func (s *tagWriteScanner) nodeText(node *ast.Node) string {
	file := ast.GetSourceFileOfNode(node)
	return file.Text()[scanner.GetTokenPosOfNode(node, file, false):node.End()]
}

func (s *tagWriteScanner) report(where *ast.Node, typ *checker.Type, rule int, form, reason string) {
	s.unclassified++
	s.writeRow("TAGWRITE", where, typ, rule, form, reason)
}

func (s *tagWriteScanner) location(where *ast.Node) string {
	source := ast.GetSourceFileOfNode(where)
	pos := scanner.GetTokenPosOfNode(where, source, false)
	line, col := scanner.GetLineAndCharacterOfPosition(source, pos)
	file := source.FileName().AsString()
	if rel, err := filepath.Rel(s.dir, file); err == nil {
		file = filepath.ToSlash(rel)
	}
	return fmt.Sprintf("%s:%d:%d", file, line+1, col+1)
}

func (s *tagWriteScanner) writeRow(prefix string, where *ast.Node, typ *checker.Type, rule int, form, reason string) {
	receiverType := strings.Join(strings.Fields(s.checker.TypeToString(typ)), " ")
	fmt.Fprintf(s.out, "%s %s %d %s %s reason=%s\n", prefix, s.location(where), rule, receiverType, form, reason)
}

func (s *tagWriteScanner) call(where *ast.Node) {
	callee := ast.SkipParentheses(where.Expression())
	args := where.Arguments()

	var receiver *ast.Node
	access := tagScanUnwrap(callee)
	if access.Kind == ast.KindPropertyAccessExpression || access.Kind == ast.KindElementAccessExpression {
		receiver = access.Expression()
	}
	apply := false
	if name := tagScanAccessName(access); name != nil {
		if (name.Text() == "call" || name.Text() == "apply") && s.libraryGlobal(name) {
			callee = ast.SkipParentheses(receiver)
			receiver = nil
			apply = name.Text() == "apply"
		}
	}
	if where.Kind == ast.KindCallExpression {
		writeArgs := args
		if callee != ast.SkipParentheses(where.Expression()) && len(args) != 0 {
			writeArgs = args[1:]
			if apply {
				writeArgs = nil
				if len(args) >= 2 {
					list := ast.SkipParentheses(args[1])
					if list.Kind == ast.KindArrayLiteralExpression {
						writeArgs = list.AsArrayLiteralExpression().Elements.Nodes
					}
				}
			}
		}
		if s.builtinWrite(where, callee, writeArgs) {
			return
		}
	}
	s.reportOptionalMapCallee(where, callee)
	if typ, form := s.callReceiver(receiver, args, apply); typ != nil {
		// The expression's type includes assertions. Optional and non-null
		// syntax leave the same callable after removing null and undefined.
		ctype := s.checker.GetTypeAtLocation(callee)
		opaque := s.opaqueCallee(ctype)
		if s.resolvedProgramCall(where, callee) {
			s.byType++
			return
		}
		checkerError := ctype.Flags()&checker.TypeFlagsAny != 0 && ctype.AsIntrinsicType().IntrinsicName() == "error"
		if (!opaque || checkerError) && s.optionalLibraryCallee(where, callee) {
			s.byType++
			return
		}
		// A function handed in from outside the program (a host callback or an
		// API caller's transformer) that writes kind is outside the contract,
		// since kind is readonly in the public .d.ts. Such a function counts as
		// non-writing. Within the program, this proof holds only while no
		// writing builtin is used as a value.
		if !opaque && where.Kind == ast.KindCallExpression && s.functionValue(callee, s.checker.GetNonNullableType(ctype)) {
			if s.builtinUse == nil {
				s.byType++
			} else {
				s.report(where, typ, 4, form+fmt.Sprintf(" callee=%q", s.nodeText(callee)),
					"writing builtin used as a value at "+s.location(s.builtinUse))
			}
			return
		}
		if !opaque && s.hasKnownCallee(where, callee) {
			s.byType++
			return
		}
		reason := "possibly tagged value reaches unresolved callee"
		if opaque {
			reason = "possibly tagged value reaches an any, unknown or Function callee"
		}
		s.report(where, typ, 4, form+fmt.Sprintf(" callee=%q", s.nodeText(callee)), reason)
	}
}

// A selected program declaration is evidence even when the optional
// continuation's expression type is a union or its member symbol is missing.
func (s *tagWriteScanner) resolvedProgramCall(where, callee *ast.Node) bool {
	if where.Kind != ast.KindCallExpression || callee != ast.SkipParentheses(where.Expression()) {
		return false
	}
	sig := s.checker.GetResolvedSignature(where)
	if sig == nil || sig.Declaration() == nil {
		return false
	}
	decl := sig.Declaration()
	switch decl.Kind {
	case ast.KindFunctionDeclaration, ast.KindMethodDeclaration, ast.KindFunctionExpression, ast.KindArrowFunction:
		return s.declarationHasBody(decl)
	}
	return false
}

// A continuation may carry the checker's optional marker on its receiver.
// Resolve each member on the non-nullish arm before looking up its library signature.
func (s *tagWriteScanner) optionalLibraryCallee(where, callee *ast.Node) bool {
	ref := tagScanUnwrap(callee)
	if where.Kind != ast.KindCallExpression || callee != ast.SkipParentheses(where.Expression()) ||
		(!ast.IsOptionalChain(where) && !tagScanOptionalMemberChain(ref)) {
		return false
	}
	if sig := s.checker.GetResolvedSignature(where); sig != nil && tagScanLibrarySignature(sig) {
		return true
	}
	typ := s.optionalContinuationType(ref)
	if s.libraryCallableType(typ) {
		return true
	}
	// The checker can see only a nullish arm for a captured receiver. Look
	// up the member on its declared arm to recover the inherited signature.
	return s.libraryCallableType(s.optionalDeclaredContinuationType(ref))
}

func tagScanOptionalMemberChain(node *ast.Node) bool {
	for node = tagScanUnwrap(node); node != nil; node = tagScanUnwrap(node.Expression()) {
		if ast.IsOptionalChain(node) {
			return true
		}
		if tagScanAccessName(node) == nil {
			break
		}
	}
	return false
}

func (s *tagWriteScanner) libraryCallableType(typ *checker.Type) bool {
	if typ == nil || s.opaqueCallee(typ) {
		return false
	}
	signatures := s.checker.GetSignaturesOfType(s.checker.GetNonNullableType(typ), checker.SignatureKindCall)
	if len(signatures) == 0 {
		return false
	}
	for _, sig := range signatures {
		if !tagScanLibrarySignature(sig) {
			return false
		}
	}
	return true
}

func (s *tagWriteScanner) optionalDeclaredContinuationType(node *ast.Node) *checker.Type {
	if name := tagScanAccessName(node); name != nil {
		owner := s.optionalDeclaredContinuationType(tagScanUnwrap(node.Expression()))
		if owner == nil || s.opaqueCallee(owner) {
			return nil
		}
		return s.checker.GetTypeOfPropertyOfType(s.checker.GetNonNullableType(owner), name.Text())
	}
	flow := s.checker.GetTypeAtLocation(node)
	if node.Kind == ast.KindIdentifier && !s.opaqueCallee(flow) &&
		s.checker.GetNonNullableType(flow).Flags()&checker.TypeFlagsNever != 0 {
		if symbol := s.genericValueSymbol(node); symbol != nil {
			return s.checker.GetTypeOfSymbol(symbol)
		}
	}
	return flow
}

func (s *tagWriteScanner) reportOptionalMapCallee(where, callee *ast.Node) {
	if where.Kind != ast.KindCallExpression || !tagScanOptionalMemberChain(callee) {
		return
	}
	file := filepath.Base(ast.GetSourceFileOfNode(where).FileName().AsString())
	if file != "module.ts" && file != "system.ts" {
		return
	}
	text := s.nodeText(callee)
	if text != "currentModuleInfo?.exportSpecifiers.get" && text != "moduleInfo?.exportSpecifiers.get" {
		return
	}
	signatureFile := "nil"
	if sig := s.checker.GetResolvedSignature(where); sig != nil && sig.Declaration() != nil {
		if source := ast.GetSourceFileOfNode(sig.Declaration()); source != nil {
			signatureFile = source.FileName().AsString()
		}
	}
	show := func(t *checker.Type) string {
		if t == nil {
			return "nil"
		}
		return s.checker.TypeToString(t)
	}
	fmt.Fprintf(s.out, "TAGCALLEE %s callee=%q type=%q signature=%q continuation=%q declared-continuation=%q\n",
		s.location(where), text, show(s.checker.GetTypeAtLocation(callee)), signatureFile,
		show(s.optionalContinuationType(callee)), show(s.optionalDeclaredContinuationType(callee)))
}

func tagScanStandardLibrary(file *ast.SourceFile) bool {
	return load.IsLibrary(file) || load.IsNodeLibrary(file)
}

func tagScanLibrarySignature(sig *checker.Signature) bool {
	decl := sig.Declaration()
	return decl != nil && tagScanStandardLibrary(ast.GetSourceFileOfNode(decl))
}

func (s *tagWriteScanner) optionalContinuationType(node *ast.Node) *checker.Type {
	if ast.IsOptionalChain(node) {
		if name := tagScanAccessName(node); name != nil {
			owner := s.optionalContinuationType(tagScanUnwrap(node.Expression()))
			if owner != nil && !s.opaqueCallee(owner) {
				return s.checker.GetTypeOfPropertyOfType(s.checker.GetNonNullableType(owner), name.Text())
			}
		}
	}
	return s.checker.GetTypeAtLocation(node)
}

func (s *tagWriteScanner) functionValue(callee *ast.Node, typ *checker.Type) bool {
	if len(s.checker.GetSignaturesOfType(typ, checker.SignatureKindCall)) == 0 {
		return false
	}
	// Only a direct reference to a declaration with a scanned body is a
	// direct function or method call. A callable expression can otherwise be
	// a local, property, assertion, logical expression or another call.
	ref := tagScanUnwrap(callee)
	switch ref.Kind {
	case ast.KindIdentifier, ast.KindPropertyAccessExpression, ast.KindElementAccessExpression:
		symbol := s.checker.GetSymbolAtLocation(ref)
		if symbol != nil && symbol.Flags&ast.SymbolFlagsAlias != 0 {
			symbol = s.checker.GetAliasedSymbol(symbol)
		}
		if symbol != nil {
			for _, decl := range symbol.Declarations {
				if (decl.Kind == ast.KindFunctionDeclaration || decl.Kind == ast.KindMethodDeclaration) && s.declarationHasBody(decl) {
					return false
				}
			}
		}
	}
	return true
}

func (s *tagWriteScanner) findWritingBuiltinUse(node *ast.Node) {
	if s.builtinUse != nil || tagScanAmbient(node) {
		return
	}
	if node.Kind == ast.KindBindingElement && node.Parent.Kind == ast.KindObjectBindingPattern {
		binding := node.AsBindingElement()
		owner := node.Parent.Parent
		if binding.DotDotDotToken == nil && (owner.Kind == ast.KindVariableDeclaration || owner.Kind == ast.KindParameter) {
			if s.destructuresWritingBuiltin(owner.Initializer(), binding.PropertyName, node.Name()) {
				s.builtinUse = node
			}
		}
		return
	}
	if node.Kind == ast.KindBinaryExpression {
		binary := node.AsBinaryExpression()
		left := ast.SkipParentheses(binary.Left)
		if binary.OperatorToken.Kind == ast.KindEqualsToken && left.Kind == ast.KindObjectLiteralExpression {
			for _, property := range left.AsObjectLiteralExpression().Properties.Nodes {
				if s.destructuresWritingBuiltin(binary.Right, property.Name(), nil) {
					s.builtinUse = property
					return
				}
			}
		}
		return
	}
	name := tagScanAccessName(node)
	if name == nil || (!tagScanWritingBuiltin("Object."+name.Text()) && !tagScanWritingBuiltin("Reflect."+name.Text()) && !tagScanWritingBuiltin("Error."+name.Text())) {
		return
	}
	builtin := s.builtinMember(node, name)
	if !tagScanWritingBuiltin(builtin) {
		return
	}
	ref := node
	for ref.Parent != nil && (ref.Parent.Kind == ast.KindParenthesizedExpression || ref.Parent.Kind == ast.KindNonNullExpression) {
		ref = ref.Parent
	}
	parent := ref.Parent
	// V8's optional stack hook is presence-tested in debug.ts. That
	// condition consumes a boolean and cannot pass the function onward.
	if builtin == "Error.captureStackTrace" && parent != nil && parent.Kind == ast.KindIfStatement &&
		parent.AsIfStatement().Expression == ref {
		return
	}
	if parent == nil || parent.Kind != ast.KindCallExpression || parent.Expression() != ref {
		s.builtinUse = node
	}
}

func (s *tagWriteScanner) destructuresWritingBuiltin(value, property, fallback *ast.Node) bool {
	owner := tagScanUnwrap(value)
	if owner == nil || owner.Kind != ast.KindIdentifier || (owner.Text() != "Object" && owner.Text() != "Reflect" && owner.Text() != "Error") ||
		!s.libraryGlobal(owner) {
		return false
	}
	if property == nil {
		property = fallback
	}
	if property != nil && property.Kind == ast.KindComputedPropertyName {
		property = tagScanUnwrap(property.Expression())
		if property.Kind != ast.KindStringLiteral && property.Kind != ast.KindNoSubstitutionTemplateLiteral {
			return false
		}
	}
	return property != nil && tagScanWritingBuiltin(owner.Text()+"."+property.Text())
}

func tagScanWritingBuiltin(name string) bool {
	switch name {
	case "Object.assign", "Object.defineProperty", "Object.defineProperties", "Reflect.set",
		"Reflect.defineProperty", "Object.setPrototypeOf", "Reflect.setPrototypeOf", "Reflect.deleteProperty", "Error.captureStackTrace":
		return true
	}
	return false
}

func (s *tagWriteScanner) builtinWrite(where, callee *ast.Node, args []*ast.Node) bool {

	form := s.reflectiveCall(where, callee)
	switch form {
	case "Object.assign", "Object.defineProperties":
		// Object literal spread creates a fresh object. A literal with
		// spread used as an assign source is checked here by its type.
		if len(args) != 0 && args[0].Kind != ast.KindSpreadElement {
			target := ast.SkipOuterExpressions(args[0], ast.OEKParentheses|ast.OEKAssertions)
			if target.Kind == ast.KindObjectLiteralExpression || target.Kind == ast.KindArrayLiteralExpression {
				s.byType++
				return true
			}
			for _, source := range args[1:] {
				if source.Kind == ast.KindSpreadElement || s.maySupplyTag(s.checker.GetTypeAtLocation(source)) {
					s.write(where, args[0], nil, nil, 3, form)
					return true
				}
			}
			s.byType++
			return true
		}
	case "Error.captureStackTrace":
		if len(args) > 0 && args[0].Kind != ast.KindSpreadElement {
			s.write(where, args[0], nil, nil, 3, form)
			return true
		}
	case "Object.setPrototypeOf", "Reflect.setPrototypeOf":
		if len(args) >= 2 && args[0].Kind != ast.KindSpreadElement {
			s.write(where, args[0], nil, nil, 3, form)
			return true
		}
	case "Object.defineProperty", "Reflect.set", "Reflect.defineProperty", "Reflect.deleteProperty":
		if len(args) >= 2 && args[0].Kind != ast.KindSpreadElement && args[1].Kind != ast.KindSpreadElement {
			var value *ast.Node
			if form == "Reflect.set" && len(args) >= 3 && args[2].Kind != ast.KindSpreadElement {
				value = args[2]
			}
			s.write(where, args[0], args[1], value, 2, form)
			return true
		}
	}

	return false
}

func (s *tagWriteScanner) callReceiver(receiver *ast.Node, args []*ast.Node, apply bool) (*checker.Type, string) {
	if receiver != nil {
		typ := s.checker.GetTypeAtLocation(receiver)
		if s.mayReceiveTag(typ) {
			return typ, "call"
		}
	}
	for i, arg := range args {
		if arg.Kind == ast.KindSpreadElement {
			typ := s.checker.GetTypeAtLocation(arg.AsSpreadElement().Expression)
			elem := s.checker.GetIndexTypeOfType(typ, s.checker.GetNumberType())
			if elem == nil || s.mayReceiveTag(elem) {
				return typ, "call spread"
			}
			continue
		}
		typ := s.checker.GetTypeAtLocation(arg)
		if apply && i == 1 {
			elem := s.checker.GetIndexTypeOfType(typ, s.checker.GetNumberType())
			if elem != nil && s.mayReceiveTag(elem) || typ.Flags()&(checker.TypeFlagsAny|checker.TypeFlagsUnknown) != 0 {
				return typ, "apply arguments"
			}
		} else if s.mayReceiveTag(typ) {
			return typ, "call"
		}
	}
	return nil, ""
}

func (s *tagWriteScanner) opaqueCallee(typ *checker.Type) bool {
	if typ.Flags()&(checker.TypeFlagsAny|checker.TypeFlagsUnknown) != 0 {
		return true
	}
	if typ.Flags()&(checker.TypeFlagsUnion|checker.TypeFlagsIntersection) != 0 {
		for _, member := range typ.Types() {
			if s.opaqueCallee(member) {
				return true
			}
		}
	}
	if symbol := typ.Symbol(); symbol != nil && symbol.Name == "Function" {
		for _, declaration := range symbol.Declarations {
			if load.IsLibrary(ast.GetSourceFileOfNode(declaration)) {
				return true
			}
		}
	}
	return false
}

func tagScanAmbient(node *ast.Node) bool {
	if node == nil {
		return false
	}
	file := ast.GetSourceFileOfNode(node)
	return node.Flags&ast.NodeFlagsAmbient != 0 || file != nil && file.IsDeclarationFile
}

func (s *tagWriteScanner) ambientBinding(callee *ast.Node) bool {
	for node := callee; node != nil; {
		symbol := s.checker.GetSymbolAtLocation(node)
		if symbol != nil && symbol.Flags&ast.SymbolFlagsAlias != 0 {
			symbol = s.checker.GetAliasedSymbol(symbol)
		}
		if symbol != nil && tagScanAmbient(symbol.ValueDeclaration) {
			return true
		}
		if node.Kind != ast.KindPropertyAccessExpression && node.Kind != ast.KindElementAccessExpression {
			break
		}
		node = ast.SkipParentheses(node.Expression())
	}
	return false
}

func (s *tagWriteScanner) hasKnownCallee(where, callee *ast.Node) bool {
	typ := s.checker.GetTypeAtLocation(callee)
	if typ.Flags()&checker.TypeFlagsUnion == 0 {
		if callee == ast.SkipParentheses(where.Expression()) {
			if sig := s.checker.GetResolvedSignature(where); sig != nil && (s.declarationHasBody(sig.Declaration()) || tagScanAmbient(sig.Declaration())) {
				return true
			}
		}
		symbol := s.checker.GetSymbolAtLocation(callee)
		if symbol != nil && symbol.Flags&ast.SymbolFlagsAlias != 0 {
			symbol = s.checker.GetAliasedSymbol(symbol)
		}
		if symbol != nil && symbol.ValueDeclaration != nil {
			declaration := symbol.ValueDeclaration
			if s.declarationHasBody(declaration) {
				return true
			}
			if declaration.Kind == ast.KindVariableDeclaration && declaration.Parent.Flags&ast.NodeFlagsConst != 0 {
				init := declaration.AsVariableDeclaration().Initializer
				if init != nil {
					init = ast.SkipOuterExpressions(init, ast.OEKParentheses|ast.OEKAssertions)
					if ast.IsFunctionLike(init) && s.declarationHasBody(init) {
						return true
					}
				}
			}
		}
	}
	kind := checker.SignatureKindCall
	if where.Kind == ast.KindNewExpression {
		kind = checker.SignatureKindConstruct
	}
	return s.typeHasKnownCallee(typ, kind) || s.ambientBinding(callee)
}

func (s *tagWriteScanner) typeHasKnownCallee(typ *checker.Type, kind checker.SignatureKind) bool {
	if typ.Flags()&checker.TypeFlagsUnion != 0 {
		for _, member := range typ.Types() {
			if !s.typeHasKnownCallee(member, kind) {
				return false
			}
		}
		return true
	}
	signatures := s.checker.GetSignaturesOfType(typ, kind)
	if len(signatures) == 0 {
		return false
	}
	for _, sig := range signatures {
		if !s.declarationHasBody(sig.Declaration()) && !tagScanAmbient(sig.Declaration()) {
			return false
		}
	}
	return true
}

func (s *tagWriteScanner) declarationHasBody(node *ast.Node) bool {
	if node == nil || !s.files[ast.GetSourceFileOfNode(node)] {
		return false
	}
	if node.Body() != nil {
		return true
	}
	// An overload's selected signature has no body. Its symbol can still
	// name an implementation in the program.
	if symbol := s.checker.GetSymbolOfDeclaration(node); symbol != nil {
		for _, declaration := range symbol.Declarations {
			if declaration.Body() != nil && s.files[ast.GetSourceFileOfNode(declaration)] {
				return true
			}
		}
	}
	return false
}

func tagScanAccessName(callee *ast.Node) *ast.Node {
	switch callee.Kind {
	case ast.KindPropertyAccessExpression:
		return callee.Name()
	case ast.KindElementAccessExpression:
		key := ast.SkipParentheses(callee.AsElementAccessExpression().ArgumentExpression)
		if key.Kind == ast.KindStringLiteral || key.Kind == ast.KindNoSubstitutionTemplateLiteral {
			return key
		}
	}
	return nil
}

func (s *tagWriteScanner) builtinMember(access, name *ast.Node) string {
	owner := ast.SkipParentheses(access.Expression())
	if owner.Kind == ast.KindIdentifier && (owner.Text() == "Object" || owner.Text() == "Reflect" || owner.Text() == "Error") && s.libraryGlobal(owner) {
		return owner.Text() + "." + name.Text()
	}
	if symbol := s.checker.GetSymbolAtLocation(name); symbol != nil {
		for _, declaration := range symbol.Declarations {
			if builtin := tagScanBuiltinDeclaration(declaration); builtin != "" {
				return builtin
			}
		}
	}
	return ""
}

func tagScanBuiltinDeclaration(decl *ast.Node) string {
	if decl == nil || decl.Name() == nil || !tagScanStandardLibrary(ast.GetSourceFileOfNode(decl)) {
		return ""
	}
	owner := decl.Parent
	if owner.Kind == ast.KindInterfaceDeclaration {
		switch owner.Name().Text() {
		case "ObjectConstructor":
			return "Object." + decl.Name().Text()
		case "ErrorConstructor":
			return "Error." + decl.Name().Text()
		}
	}
	if owner.Kind == ast.KindModuleBlock && owner.Parent.Name().Text() == "Reflect" {
		return "Reflect." + decl.Name().Text()
	}
	return ""
}

func (s *tagWriteScanner) reflectiveCall(where, callee *ast.Node) string {
	if name := tagScanAccessName(callee); name != nil {
		if builtin := s.builtinMember(callee, name); builtin != "" {
			return builtin
		}
	}
	// A typed alias of a builtin retains its declaration on the signature.
	if len(where.Arguments()) >= 2 && callee == ast.SkipParentheses(where.Expression()) {
		if sig := s.checker.GetResolvedSignature(where); sig != nil {
			return tagScanBuiltinDeclaration(sig.Declaration())
		}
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

// A for-in key gets the clone-loop certificate only from its own loop's
// leading guard. The general expression guards do not certify these writes.
func (s *tagWriteScanner) forInKeyLoop(where, key *ast.Node) *ast.Node {
	if key.Kind != ast.KindIdentifier {
		return nil
	}
	symbol := s.checker.GetSymbolAtLocation(key)
	if symbol == nil {
		return nil
	}
	for child := where; child.Parent != nil; child = child.Parent {
		owner := child.Parent
		if ast.IsFunctionLike(owner) {
			break
		}
		if owner.Kind != ast.KindForInStatement || owner.AsForInOrOfStatement().Statement != child {
			continue
		}
		init := owner.Initializer()
		if init.Kind == ast.KindVariableDeclarationList {
			decls := init.AsVariableDeclarationList().Declarations.Nodes
			if len(decls) == 1 && s.checker.GetSymbolAtLocation(decls[0].Name()) == symbol {
				return owner
			}
		} else if init.Kind == ast.KindIdentifier && s.checker.GetSymbolAtLocation(init) == symbol {
			return owner
		}
	}
	return nil
}

func (s *tagWriteScanner) guardedForInKey(where, key, loop *ast.Node) bool {
	init, body := loop.Initializer(), loop.AsForInOrOfStatement().Statement
	if init.Kind != ast.KindVariableDeclarationList || init.Flags&ast.NodeFlagsConst == 0 || body.Kind != ast.KindBlock {
		return false
	}
	statements := body.AsBlock().Statements.Nodes
	if len(statements) == 0 || statements[0].Kind != ast.KindIfStatement {
		return false
	}
	guard := statements[0].AsIfStatement()
	condition := ast.SkipParentheses(guard.Expression)
	if condition.Kind != ast.KindBinaryExpression {
		return false
	}
	binary := condition.AsBinaryExpression()
	left, right := ast.SkipParentheses(binary.Left), ast.SkipParentheses(binary.Right)
	if left.Kind == ast.KindStringLiteral {
		left, right = right, left
	}
	symbol := s.checker.GetSymbolAtLocation(key)
	if left.Kind != ast.KindIdentifier || s.checker.GetSymbolAtLocation(left) != symbol ||
		right.Kind != ast.KindStringLiteral || right.Text() != s.tag {
		return false
	}
	var child *ast.Node
	for child = where; child.Parent != body && child.Parent != statements[0]; child = child.Parent {
	}
	switch binary.OperatorToken.Kind {
	case ast.KindEqualsEqualsEqualsToken:
		if child == statements[0] || child.Parent == statements[0] || guard.ElseStatement != nil || !tagScanContinue(guard.ThenStatement) {
			return false
		}
	case ast.KindExclamationEqualsEqualsToken:
		if child != guard.ThenStatement && (child == statements[0] || child.Parent == statements[0] || !tagScanContinue(guard.ElseStatement)) {
			return false
		}
	default:
		return false
	}
	assigned := false
	tagScanWalk(body, func(node *ast.Node) {
		if !assigned && node.Kind == ast.KindIdentifier && ast.IsAssignmentTarget(node) {
			target := s.checker.GetSymbolAtLocation(node)
			if node.Parent.Kind == ast.KindShorthandPropertyAssignment {
				target = s.checker.GetShorthandAssignmentValueSymbol(node.Parent)
			}
			assigned = target == symbol
		}
	})
	return !assigned
}

func tagScanContinue(node *ast.Node) bool {
	if node != nil && node.Kind == ast.KindBlock && len(node.AsBlock().Statements.Nodes) == 1 {
		node = node.AsBlock().Statements.Nodes[0]
	}
	return node != nil && node.Kind == ast.KindContinueStatement && node.AsContinueStatement().Label == nil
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
	} else if !closedKindDeclaresThis(owner) {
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
const program = { visit(value: Tagged) {} };
program.visit(dst);
program.visit.call(undefined, dst);
program.visit.apply(undefined, [dst]);
declare function ambient(value: Tagged): void;
ambient.apply(undefined, [dst]);
const fresh = { ...dst };
function Allocator(this: Tagged, kind: Tagged["kind"]) {
    this.kind = kind;
}
interface MapLike<V> { [key: string]: V }
declare const table: MapLike<{ readonly option: true }>;
declare const key: string;
table[key] = { option: true };
dst[key] = ["incompatible"];
function generic<T, K extends keyof T>(target: T, key: K, value: T[K]) {
    target[key] = value;
}
interface NumericTag { kind: 0 | 1 }
declare const numeric: NumericTag;
declare const text: string;
numeric[key] = text;
opaque[key] = 42;
[dst].includes(dst);
declare const invoke: any;
invoke(dst);
declare const loose: Function;
loose.call(undefined, dst);
Object.assign(table, src);
Object.setPrototypeOf(dst, null);
export {};
function consume(callback: (value: Tagged) => void) {
    callback(dst);
}
generic({kind: "a"} as const, "kind", "a");
const options: any = Object.create(null);
options[key] = 42;
interface Host { optional?(value: Tagged): void }
declare const host: Host;
host.optional?.(dst);
declare const before: ((node: Tagged) => void) | undefined;
declare const after: (node: Tagged) => void;
(before || after)(dst);
declare const raw: any;
type F = (node: Tagged) => void;
(raw as F)(dst);
declare function untracked(): any;
const unknownOptions = before ? untracked() : host.optional;
unknownOptions[key] = 42;
`
	if err := os.WriteFile(path, []byte(fixture), 0600); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(dir, "tsconfig.json")
	if err := os.WriteFile(config, []byte(`{"compilerOptions":{"strict":true,"target":"esnext","types":[]},"files":["fixture.ts"]}`), 0600); err != nil {
		t.Fatal(err)
	}
	const want = "TAGSCAN node-types missing _fs=<absent>\n" +
		"TAGCLEAR fixture.ts:10:5 2 Tagged [] reason=key guarded off the tag\n" +
		"TAGWRITE fixture.ts:13:5 2 Tagged [] producer=fixture.ts:5:15 \"dst: Tagged\" why=ambient variable reason=reach unknown\n" +
		"TAGWRITE fixture.ts:15:1 3 Tagged Object.assign reason=source may supply tag to existing target\n" +
		"TAGWRITE fixture.ts:16:1 4 any kind reason=receiver is any or unknown\n" +
		"TAGWRITE fixture.ts:33:5 2 T [] reason=tagged allocation reaches receiver\n" +
		"TAGWRITE fixture.ts:39:1 4 any [] receiver=\"opaque\" producer=fixture.ts:7:15 \"opaque: any\" why=ambient variable reason=reach unknown\n" +
		"TAGWRITE fixture.ts:42:1 4 Tagged call callee=\"invoke\" reason=possibly tagged value reaches an any, unknown or Function callee\n" +
		"TAGWRITE fixture.ts:44:1 4 Tagged call callee=\"loose\" reason=possibly tagged value reaches an any, unknown or Function callee\n" +
		"TAGWRITE fixture.ts:46:1 3 Tagged Object.setPrototypeOf reason=prototype change on a possibly tagged target\n" +
		"TAGCLEAR fixture.ts:53:1 4 any [] receiver=\"options\" reason=no tagged allocation reaches\n" +
		"TAGWRITE fixture.ts:65:1 4 any [] receiver=\"unknownOptions\" producer=fixture.ts:64:33 \"untracked()\" why=KindCallExpression producer=fixture.ts:64:47 \"host.optional\" why=KindPropertyAccessExpression reason=reach unknown\n" +
		"TAGWRITES 15 2 1 9\n"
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

	t.Run("builtin as value", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "fixture.ts")
		const escaped = fixture + "declare function take(value: typeof Object.assign): void;\ntake(Object.assign);\n"
		if err := os.WriteFile(path, []byte(escaped), 0600); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		scanTagWrites(t, &out, path, "kind")
		const reason = " reason=writing builtin used as a value at fixture.ts:67:6\n"
		for _, row := range []string{
			"TAGWRITE fixture.ts:56:1 4 Tagged call callee=\"host.optional\"" + reason,
			"TAGWRITE fixture.ts:59:1 4 Tagged call callee=\"before || after\"" + reason,
			"TAGWRITE fixture.ts:62:1 4 Tagged call callee=\"raw as F\"" + reason,
			"TAGWRITE fixture.ts:49:5 4 Tagged call callee=\"callback\"" + reason,
			"TAGWRITES 9 2 1 15\n",
		} {
			if !strings.Contains(out.String(), row) {
				t.Fatalf("missing %q in:\n%s", row, &out)
			}
		}
	})

	t.Run("round six", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "round6.ts")
		const source = `interface Tagged { kind: "a" }
declare const tagged: Tagged;
declare const key: string;
interface MultiMap<K, V> extends Map<K, V[]> {} declare const info: { exportSpecifiers: MultiMap<string, Tagged> } | undefined;
info?.exportSpecifiers.get(tagged);
declare function take(value: typeof Object.assign): void;
take(Object.assign);
let idle: any;
idle[key] = 42;
let options: any;
options = {};
options[key] = 42;
const nullish: any = null;
nullish[key] = 42;
const undef: any = undefined;
undef[key] = 42;
const defaulted = (options ??= {});
defaulted[key] = 42;
const disjunction = (options ||= {});
disjunction[key] = 42;
const conjunction = (options &&= {});
conjunction[key] = 42;
export function assign<T extends object>(t: T, _options: object): T { return t; }
assign(tagged, {});
let assigned: any;
(assigned ??= assign({}, tagged))[key] = 42;
declare const target: Tagged;
for (const p in tagged) {
    if (p === "kind") continue;
    target[p] = "a";
}
for (const p in tagged) {
    0;
    if (p === "kind") continue;
    target[p] = "a";
}
for (const p in tagged) {
    if (key === "kind") continue;
    target[p] = "a";
}
for (const p in tagged) {
    if (p !== "kind") {
        target[p] = "a";
    }
}
for (const p in tagged) {
    if (p === "kind") continue;
    p = key;
    target[p] = "a";
}
`
		if err := os.WriteFile(path, []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		scanTagWrites(t, &out, path, "kind")
		for _, row := range []string{
			"TAGCLEAR round6.ts:9:1 4 any [] receiver=\"idle\" reason=no tagged allocation reaches\n",
			"TAGCLEAR round6.ts:26:1 4 any [] receiver=\"(assigned ??= assign({}, tagged))\" reason=no tagged allocation reaches\n",
			"TAGCLEAR round6.ts:30:5 2 Tagged [] reason=key guarded off the tag\n",
			"TAGWRITE round6.ts:35:5 2 Tagged [] ",
			"TAGWRITE round6.ts:39:5 2 Tagged [] ",
			"TAGCLEAR round6.ts:43:9 2 Tagged [] reason=key guarded off the tag\n",
			"TAGWRITE round6.ts:49:5 2 Tagged [] ",
			"TAGWRITES 11 0 2 3\n",
		} {
			if !strings.Contains(out.String(), row) {
				t.Fatalf("missing %q in:\n%s", row, &out)
			}
		}
		if strings.Contains(out.String(), "TAGWRITE round6.ts:5:") {
			t.Fatalf("optional library continuation survived:\n%s", &out)
		}
		t.Logf("\n%s", &out)
	})

	t.Run("embedded Node", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "sys.ts")
		const source = `import * as _fs from "node:fs";
interface Tagged { kind: "a" }
declare const tagged: Tagged;
_fs.writeFileSync("fixture.txt", tagged);
if (Error.captureStackTrace) Error.captureStackTrace(tagged);
let referenceStatuses;
(referenceStatuses ||= []).push(tagged);
`
		if err := os.WriteFile(path, []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
		bare, err := load.Unchecked([]string{path})
		if err != nil {
			t.Fatal(err)
		}
		bareFiles := bare.GetSourceFiles()
		c, release := bare.GetTypeCheckerForFile(context.Background(), bareFiles[0])
		baseline := tagScanNodeTypes(c, bareFiles)
		release()
		if baseline != "TAGSCAN node-types missing _fs=any" {
			t.Fatalf("unexpected baseline: %s", baseline)
		}
		t.Log(baseline)
		var out bytes.Buffer
		scanTagWrites(t, &out, path, "kind")
		if got := out.String(); !strings.HasPrefix(got, "TAGSCAN node-types loaded _fs=typeof import(") ||
			!strings.Contains(got, "TAGWRITE sys.ts:5:30 3 Tagged Error.captureStackTrace") ||
			!strings.Contains(got, "TAGWRITE sys.ts:7:1 4 ") ||
			!strings.HasSuffix(got, "TAGWRITES 1 0 0 2\n") {
			t.Fatalf("unexpected Node scan:\n%s", got)
		}
		t.Logf("\n%s", &out)
	})

	t.Run("optional inherited Map method", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "module.ts")
		const source = `interface Identifier { kind: "identifier" }
interface ExportSpecifier { name: Identifier }
interface MultiMap<K, V> extends Map<K, V[]> {}
interface ExternalModuleInfo { exportSpecifiers: MultiMap<string, ExportSpecifier> }
declare const name: Identifier;
let currentModuleInfo: ExternalModuleInfo | undefined = undefined!;
currentModuleInfo?.exportSpecifiers.get(name);
declare const moduleInfo: ExternalModuleInfo | undefined;
moduleInfo?.exportSpecifiers.get(name);
`
		if err := os.WriteFile(path, []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		scanTagWrites(t, &out, path, "kind")
		got := out.String()
		for _, row := range []string{
			"TAGCALLEE module.ts:7:1 callee=\"currentModuleInfo?.exportSpecifiers.get\" type=\"any\" signature=\"nil\" continuation=\"any\"",
			"TAGCALLEE module.ts:9:1 callee=\"moduleInfo?.exportSpecifiers.get\"",
			"signature=\"bundled:///libs/lib.es2015.collection.d.ts\"",
			"declared-continuation=\"(key: string) => ExportSpecifier[] | undefined\"",
			"TAGWRITES 2 0 0 0\n",
		} {
			if !strings.Contains(got, row) {
				t.Fatalf("missing %q in:\n%s", row, got)
			}
		}
		t.Logf("\n%s", got)
	})

	t.Run("generic callers", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "core.ts")
		const source = `interface Options { option: string }
interface Tagged { kind: "a" }
const options: Options = { option: "value" };
const tagged: Tagged = { kind: "a" };
/** @internal */
export function assign<T extends object>(target: T, key: keyof T, value: T[keyof T]) {
    target[key] = value;
}
assign(options, "option", "updated");
assign<Tagged>(tagged, "kind", "a");
`
		if err := os.WriteFile(path, []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		scanTagWrites(t, &out, path, "kind")
		for _, row := range []string{
			"TAGWRITE core.ts:7:5 2 T [] reason=tagged allocation reaches receiver",
			"TAGGENERIC core.ts:7:5 call=core.ts:9:1 T=Options carrier=none",
			"TAGGENERIC core.ts:7:5 call=core.ts:10:1 T=Tagged carrier=Tagged",
			"TAGGENERIC core.ts:7:5 escaped=no",
			"TAGGENERIC core.ts:7:5 calls=2 tagged=1",
		} {
			if !strings.Contains(out.String(), row+"\n") {
				t.Fatalf("missing %q in:\n%s", row, &out)
			}
		}
		t.Logf("\n%s", &out)
		if err := os.WriteFile(path, []byte(source+"const held = { assign };\n"), 0600); err != nil {
			t.Fatal(err)
		}
		out.Reset()
		scanTagWrites(t, &out, path, "kind")
		if !strings.Contains(out.String(), "TAGGENERIC core.ts:7:5 escaped=yes\n") ||
			!strings.Contains(out.String(), "TAGGENERIC core.ts:7:5 calls=2 tagged=1\n") {
			t.Fatalf("unexpected generic escapes:\n%s", &out)
		}
	})

	t.Run("program method and return reach", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "round8.ts")
		const source = `interface Tagged { kind: "tag" }
declare const tagged: Tagged;
declare const key: string;
class IdentifierMap {
    get(key: Tagged): Tagged { return key; }
}
function callMethods(info: { map: IdentifierMap } | undefined) {
    info?.map.get(tagged);
    (info?.map.get)!(tagged); }
declare function store(fn: (...args: any[]) => unknown): void;
function createHost() { return {}; }
store(createHost);
const returned: any = createHost();
returned[key] = 42;
declare const flag: boolean;
function createMaybe(value: any) { return flag ? value : {}; }
store(createMaybe);
const uncertain: any = createMaybe({});
uncertain[key] = 42;
function checkFields() {
    const options = {};
    const config = { compilerOptions: options };
    const direct: any = config.compilerOptions;
    direct[key] = 42;
    const overwritten = { compilerOptions: {} };
    overwritten.compilerOptions = {};
    const changed: any = overwritten.compilerOptions;
    changed[key] = 42;
    const indexed = { compilerOptions: {} };
    indexed[key as "compilerOptions"] = {};
    const indexedRead: any = indexed.compilerOptions;
    indexedRead[key] = 42;
    const aliased = { compilerOptions: {} };
    const alias = aliased;
    const leaked: any = aliased.compilerOptions;
    leaked[key] = 42;
}
async function createAsync() { return {}; }
const asyncResult: any = createAsync();
asyncResult[key] = 42;
function fallsThrough() { if (flag) return {}; }
const maybeResult: any = fallsThrough();
maybeResult[key] = 42;
export {};
`
		if err := os.WriteFile(path, []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		scanTagWrites(t, &out, path, "kind")
		got := out.String()
		for _, row := range []string{
			"TAGCLEAR round8.ts:14:1 4 any [] receiver=\"returned\" reason=no tagged allocation reaches\n",
			"TAGWRITE round8.ts:19:1 4 any [] receiver=\"uncertain\"",
			"why=parameter with untracked callers or arguments reason=reach unknown\n",
			"TAGCLEAR round8.ts:24:5 4 any [] receiver=\"direct\" reason=no tagged allocation reaches\n",
			"TAGWRITE round8.ts:28:5 4 any [] receiver=\"changed\" producer=round8.ts:27:26 \"overwritten.compilerOptions\" why=KindPropertyAccessExpression reason=reach unknown\n",
			"TAGWRITE round8.ts:32:5 4 any [] receiver=\"indexedRead\"",
			"TAGWRITE round8.ts:36:5 4 any [] receiver=\"leaked\"",
			"TAGWRITE round8.ts:40:1 4 any [] receiver=\"asyncResult\"",
			"why=async or generator result reason=reach unknown\n",
			"TAGWRITE round8.ts:43:1 4 any [] receiver=\"maybeResult\"",
			"why=function body does not end in a return reason=reach unknown\n",
			"TAGWRITES 6 0 0 6\n",
		} {
			if !strings.Contains(got, row) {
				t.Fatalf("missing %q in:\n%s", row, got)
			}
		}
		if strings.Contains(got, "TAGWRITE round8.ts:8:") || strings.Contains(got, "TAGWRITE round8.ts:9:") {
			t.Fatalf("resolved program method survived:\n%s", got)
		}
		t.Logf("\n%s", got)
	})
}
