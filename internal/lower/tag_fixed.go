package lower

import (
	"fmt"
	"os"
	"regexp"
	"runtime"
	"sync"
	"weak"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/microsoft/TypeScript/tsc/shim/scanner"
	"github.com/system-inc/adamic/internal/load"
)

type tagFixedStop struct {
	node      *ast.Node
	reason    string
	producers []tagScanProducer
}

type tagFixedReachResult struct {
	reason    string
	producers []tagScanProducer
}

type tagFixedKey struct {
	program weak.Pointer[load.Program]
	checker *checker.Checker
}

type tagFixedQuestion struct {
	field string
	typ   *checker.Type
}

// The checker and its file graph belong to a loaded program. Keep one index
// for that pair even when the lowering is fresh, a speculative copy or an
// independently lowered census unit. The index does not retain load.Program.
// Its cleanup drops the checker and the source nodes when the program dies.
type tagFixedIndex struct {
	mu                sync.Mutex
	scanner           *tagWriteScanner
	carriers, effects []*ast.Node
	answers           map[tagFixedQuestion][]tagFixedStop
}

// tagFixedPrograms is the per-program cache that lives outside lowering.go.
// Its answers depend only on the program's AST and checker, so fresh
// lowerings, speculative copies and census units all share it. The weak
// program key does not keep the loaded program alive, and the cleanup
// removes its entry and releases the indexed checker and nodes. Statecopy
// (TestLatentSpeculativePrivateIRFields) has no lowering field to list or
// copy for this cache.
var tagFixedPrograms sync.Map

func (l *lowering) fixedTagIndex() *tagFixedIndex {
	key := tagFixedKey{weak.Make(l.program), l.checker}
	found, loaded := tagFixedPrograms.LoadOrStore(key, &tagFixedIndex{})
	if !loaded {
		runtime.AddCleanup(l.program, func(key tagFixedKey) { tagFixedPrograms.Delete(key) }, key)
	}
	index := found.(*tagFixedIndex)
	index.mu.Lock()
	defer index.mu.Unlock()
	if index.scanner == nil {
		// The constructor check has its own lowering state. The program's
		// active lowering need not have reached any constructor analysis.
		constructors := &lowering{program: l.program, checker: l.checker}
		s := &tagWriteScanner{checker: l.checker, files: map[*ast.SourceFile]bool{},
			newOnly: constructors.closedKindNewOnlyFunctions()}
		for _, file := range l.program.CompilerProgram().GetSourceFiles() {
			s.files[file] = true
			tagScanWalk(file.AsNode(), func(node *ast.Node) {
				switch node.Kind {
				case ast.KindInterfaceDeclaration, ast.KindClassDeclaration, ast.KindClassExpression, ast.KindTypeAliasDeclaration, ast.KindTypeLiteral:
					index.carriers = append(index.carriers, node)
				case ast.KindObjectLiteralExpression:
					index.carriers = append(index.carriers, node)
				case ast.KindNewExpression:
					index.carriers = append(index.carriers, node)
					if !file.IsDeclarationFile {
						index.effects = append(index.effects, node)
					}
				case ast.KindBinaryExpression, ast.KindPrefixUnaryExpression, ast.KindPostfixUnaryExpression, ast.KindDeleteExpression,
					ast.KindForInStatement, ast.KindForOfStatement, ast.KindCallExpression:
					if !file.IsDeclarationFile {
						index.effects = append(index.effects, node)
					}
				}
				s.findWritingBuiltinUse(node)
			})
		}
		s.reach = newTagScanReach(s)
		index.scanner = s
		index.answers = map[tagFixedQuestion][]tagFixedStop{}
	}
	runtime.KeepAlive(l.program)
	return index
}

func (l *lowering) tagFixed(field string, typ *checker.Type) bool {
	return len(l.tagFixedStops(field, typ)) == 0
}

func (l *lowering) tagFixedStops(field string, typ *checker.Type) []tagFixedStop {
	index := l.fixedTagIndex()
	index.mu.Lock()
	defer index.mu.Unlock()
	key := tagFixedQuestion{field, typ}
	if stops, found := index.answers[key]; found {
		return stops
	}
	s := *index.scanner
	s.tag, s.tagType = field, typ
	s.carriers = map[*checker.Type]*checker.Type{}
	s.receiverCache = map[*checker.Type]bool{}
	s.reachCache = map[*ast.Node]tagFixedReachResult{}
	reach := *s.reach
	reach.s = &s
	s.reach = &reach
	for _, node := range index.carriers {
		s.collectCarrier(node)
	}
	for _, node := range reach.dynamic {
		s.stops = append(s.stops, tagFixedStop{node: node, reason: "dynamic scope can write the tag"})
	}
	for _, node := range index.effects {
		s.visit(node)
	}
	index.answers[key] = s.stops
	if os.Getenv("ADAMIC_TAG_FIXED_TRACE") != "" {
		for _, stop := range s.stops {
			fmt.Fprintf(os.Stderr, "TAGFIXED %s %s %s\n", s.location(stop.node), field, stop.reason)
			for _, producer := range stop.producers {
				value := []rune(s.nodeText(producer.node))
				fmt.Fprintf(os.Stderr, "  producer=%s %q why=%s\n", s.location(producer.node), string(value[:min(80, len(value))]), producer.why)
			}
		}
	}
	return s.stops
}

func (s *tagWriteScanner) receiverReach(node *ast.Node) tagFixedReachResult {
	if reason, ok := s.reachCache[node]; ok {
		return reason
	}
	reason, producers := s.reach.reason(node)
	result := tagFixedReachResult{reason, producers}
	s.reachCache[node] = result
	return result
}

// Adamic's premise (#db79g62) is that the public .d.ts is the contract.
// stripInternal removes these declarations. Outside callers reaching one by
// the runtime ts namespace are off that contract. A program value use still
// escapes, and arguments still makes the parameters unknown.
func internalExportsHaveProgramCallers(decl *ast.Node) bool {
	file := ast.GetSourceFileOfNode(decl)
	if file == nil {
		return false
	}
	// Read the same leading comment ranges as stripInternal. Require a real
	// JSDoc tag there rather than accepting a word in prose or an inner tag.
	for comment := range scanner.GetLeadingCommentRanges(ast.NewNodeFactory(ast.NodeFactoryHooks{}), file.Text(), decl.Pos()) {
		if tagFixedInternalTag.MatchString(file.Text()[comment.Pos():comment.End()]) {
			return true
		}
	}
	return false
}

var tagFixedInternalTag = regexp.MustCompile(`(?m)(?:^/\*\*[ \t]*|^[ \t]*\*[ \t]*)@internal(?:[ \t\r\n]|\*/)`)

func tagFixedHasOutsideCallers(owner *ast.Node) bool {
	return ast.HasSyntacticModifier(owner, ast.ModifierFlagsExport|ast.ModifierFlagsDefault) &&
		!internalExportsHaveProgramCallers(owner) ||
		owner.Parent.Kind == ast.KindSourceFile && !ast.IsExternalModule(ast.GetSourceFileOfNode(owner))
}

type tagWriteScanner struct {
	newOnly    map[*ast.Symbol]bool
	tagType    *checker.Type
	reachCache map[*ast.Node]tagFixedReachResult
	stops      []tagFixedStop

	builtinUse    *ast.Node
	reach         *tagScanReach
	files         map[*ast.SourceFile]bool
	carriers      map[*checker.Type]*checker.Type
	receiverCache map[*checker.Type]bool
	tag           string
	checker       *checker.Checker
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
	case ast.KindObjectLiteralExpression, ast.KindNewExpression:
		typ = s.checker.GetTypeAtLocation(node)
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
			if s.tagBelongs(tagType) {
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
		s.checker.GetIndexTypeOfType(t, s.checker.GetStringType()) != nil || s.mayReceiveTag(t)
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

func (s *tagWriteScanner) tagBelongs(t *checker.Type) bool {
	if t.Flags()&checker.TypeFlagsUnion != 0 {
		for _, literal := range t.Types() {
			if s.tagBelongs(literal) {
				return true
			}
		}
		return false
	}
	if !tagScanLiteralType(t) {
		return false
	}
	if s.tagType.Flags()&checker.TypeFlagsUnion != 0 && tagScanLiteralType(s.tagType) {
		for _, member := range s.tagType.Types() {
			if checker.Checker_isTypeIdenticalTo(s.checker, t, member) {
				return true
			}
		}
		return false
	}
	return s.checker.IsTypeAssignableTo(t, s.tagType)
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
		}
	}
}

func (s *tagWriteScanner) target(where, target *ast.Node) {
	if target == nil {
		return
	}
	target = tagScanUnwrap(target)
	switch target.Kind {
	case ast.KindPropertyAccessExpression:
		p := target.AsPropertyAccessExpression()
		if target.Name().Text() == s.tag {
			s.write(where, p.Expression, nil, nil, 1, s.tag)
		} else {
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
				return
			}
			form += " " + fmt.Sprintf("%q", key.Text())
		}
	}
	typ := s.checker.GetTypeAtLocation(receiver)
	if !s.mayReceiveTag(typ) {
		return
	}
	if key != nil {
		if loop := s.forInKeyLoop(where, key); loop != nil {
			if s.guardedForInKey(where, key, loop) {
				return
			}
		}
	}
	if rule != 4 && s.inWindow(where, receiver) {
		return
	}
	opaque := typ.Flags()&(checker.TypeFlagsAny|checker.TypeFlagsUnknown) != 0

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
	// A definite non-carrier allocation can clear any kind of write, not
	// just an indexed write. Unknown producers never clear it.
	reach := s.receiverReach(receiver)
	if reach.reason == "no tagged allocation reaches" {
		return
	}
	s.report(where, typ, rule, form, reason+". "+reach.reason, reach.producers...)
}

func (s *tagWriteScanner) nodeText(node *ast.Node) string {
	file := ast.GetSourceFileOfNode(node)
	return file.Text()[scanner.GetTokenPosOfNode(node, file, false):node.End()]
}

func (s *tagWriteScanner) report(where *ast.Node, typ *checker.Type, rule int, form, reason string, producers ...tagScanProducer) {
	s.stops = append(s.stops, tagFixedStop{node: where, reason: fmt.Sprintf("%s: %s", form, reason), producers: producers})
}

func (s *tagWriteScanner) location(where *ast.Node) string {
	file := ast.GetSourceFileOfNode(where)
	line, col := scanner.GetLineAndCharacterOfPosition(file, scanner.GetTokenPosOfNode(where, file, false))
	return fmt.Sprintf("%s:%d:%d", file.FileName().AsString(), line+1, col+1)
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
		if tagScanWritingBuiltin(s.reflectiveCall(where, callee)) {
			if typ, form := s.callReceiver(receiver, args, apply, true); typ != nil {
				s.report(where, typ, 4, form, "writing builtin has untracked target or key arguments")
			}
			return
		}
	}
	if s.nonWritingHostCall(callee) {
		return
	}
	if typ, _ := s.callReceiver(receiver, args, apply, false); typ != nil {
		// The expression's type includes assertions. Optional and non-null
		// syntax leave the same callable after removing null and undefined.
		ctype := s.checker.GetTypeAtLocation(callee)
		opaque := s.opaqueCallee(ctype)
		if s.resolvedProgramCall(where, callee) {
			return
		}
		checkerError := ctype.Flags()&checker.TypeFlagsAny != 0 && ctype.AsIntrinsicType().IntrinsicName() == "error"
		if (!opaque || checkerError) && s.optionalLibraryCallee(where, callee) {
			return
		}
		// A function handed in from outside the program (a host callback or an
		// API caller's transformer) that writes kind is outside the contract,
		// since kind is readonly in the public .d.ts. Such a function counts as
		// non-writing. Within the program, this proof holds only while no
		// writing builtin is used as a value.
		if !opaque && where.Kind == ast.KindCallExpression && s.functionValue(callee, s.checker.GetNonNullableType(ctype)) {
			if s.builtinUse == nil {
			} else {
				if typ, form := s.callReceiver(receiver, args, apply, true); typ != nil {
					s.report(where, typ, 4, form+fmt.Sprintf(" callee=%q", s.nodeText(callee)),
						"writing builtin used as a value at "+s.location(s.builtinUse))
				}
			}
			return
		}
		if !opaque && s.hasKnownCallee(where, callee) {
			return
		}
		reason := "possibly tagged value reaches unresolved callee"
		if opaque {
			reason = "possibly tagged value reaches an any, unknown or Function callee"
		}
		if typ, form := s.callReceiver(receiver, args, apply, true); typ != nil {
			s.report(where, typ, 4, form+fmt.Sprintf(" callee=%q", s.nodeText(callee)), reason)
		}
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
		if symbol := s.tagValueSymbol(node); symbol != nil {
			return s.checker.GetTypeOfSymbol(symbol)
		}
	}
	return flow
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
				return true
			}
			for _, source := range args[1:] {
				if source.Kind == ast.KindSpreadElement || s.maySupplyTag(s.checker.GetTypeAtLocation(source)) {
					s.write(where, args[0], nil, nil, 3, form)
					return true
				}
			}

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

func (s *tagWriteScanner) callReceiver(receiver *ast.Node, args []*ast.Node, apply, useReach bool) (*checker.Type, string) {
	if receiver != nil {
		typ := s.checker.GetTypeAtLocation(receiver)
		if s.callValueMayCarry(receiver, typ, useReach) {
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
		} else if s.callValueMayCarry(arg, typ, useReach) {
			return typ, "call"
		}
	}
	return nil, ""
}

func (s *tagWriteScanner) callValueMayCarry(node *ast.Node, typ *checker.Type, useReach bool) bool {
	if !s.mayReceiveTag(typ) {
		return false
	}
	return !useReach || s.receiverReach(node).reason != "no tagged allocation reaches"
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

// A shorthand names the property to GetSymbolAtLocation. For a value read
// or write, including a destructuring target, follow the binding it refers to.
func (s *tagWriteScanner) valueSymbol(node *ast.Node) *ast.Symbol {
	if parent := node.Parent; parent != nil && parent.Kind == ast.KindShorthandPropertyAssignment && parent.Name() == node {
		return s.checker.GetShorthandAssignmentValueSymbol(parent)
	}
	return s.checker.GetSymbolAtLocation(node)
}

// A for-in key gets the clone-loop certificate only from its own loop's
// leading guard. The general expression guards do not certify these writes.
func (s *tagWriteScanner) forInKeyLoop(where, key *ast.Node) *ast.Node {
	if key.Kind != ast.KindIdentifier {
		return nil
	}
	symbol := s.valueSymbol(key)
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
			if len(decls) == 1 && s.valueSymbol(decls[0].Name()) == symbol {
				return owner
			}
		} else if init.Kind == ast.KindIdentifier && s.valueSymbol(init) == symbol {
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
	symbol := s.valueSymbol(key)
	if left.Kind != ast.KindIdentifier || s.valueSymbol(left) != symbol ||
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
			assigned = s.valueSymbol(node) == symbol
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
	} else {
		symbol := s.checker.GetSymbolOfDeclaration(owner)
		if !closedKindDeclaresThis(owner) || symbol == nil || tagFixedHasOutsideCallers(owner) ||
			!s.newOnly[s.checker.GetExportSymbolOfSymbol(symbol)] {
			return false
		}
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

func isTagScanCalleeWrapper(parent, child *ast.Node) bool {
	switch parent.Kind {
	case ast.KindParenthesizedExpression, ast.KindNonNullExpression, ast.KindAsExpression,
		ast.KindTypeAssertionExpression, ast.KindSatisfiesExpression:
		return parent.Expression() == child
	}
	return false
}

func (s *tagWriteScanner) tagValueSymbol(ref *ast.Node) *ast.Symbol {
	symbol := s.checker.GetSymbolAtLocation(ref)
	if symbol == nil {
		if name := tagScanAccessName(ref); name != nil {
			symbol = s.checker.GetSymbolAtLocation(name)
		}
	}
	if ref.Kind == ast.KindIdentifier && ref.Parent.Kind == ast.KindShorthandPropertyAssignment {
		symbol = s.checker.GetShorthandAssignmentValueSymbol(ref.Parent)
	}
	if symbol != nil && symbol.Flags&ast.SymbolFlagsAlias != 0 {
		symbol = s.checker.GetAliasedSymbol(symbol)
	}
	return symbol
}

// Match the actual Node require binding, not a program function that happens
// to have the same spelling or an arbitrary object's install property.
func (s *tagWriteScanner) nonWritingHostCall(callee *ast.Node) bool {
	access := tagScanUnwrap(callee)
	name := tagScanAccessName(access)
	if name == nil {
		return false
	}
	receiver := tagScanUnwrap(access.Expression())
	if receiver == nil || receiver.Kind != ast.KindCallExpression {
		return false
	}
	require := tagScanUnwrap(receiver.Expression())
	args := receiver.Arguments()
	if require.Kind != ast.KindIdentifier || require.Text() != "require" || len(args) != 1 || args[0].Kind != ast.KindStringLiteral {
		return false
	}
	if _, ok := hostBindingNonWritingCalls[args[0].Text()+"."+name.Text()]; !ok {
		return false
	}
	symbol := s.tagValueSymbol(require)
	if symbol != nil {
		for _, decl := range symbol.Declarations {
			if load.IsNodeLibrary(ast.GetSourceFileOfNode(decl)) {
				return true
			}
		}
	}
	return false
}
