package lower

import (
	"strconv"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
)

func (lowering *lowering) staticBase(declaration *ast.Node) *ast.Node {
	for _, clause := range nodesOf(declaration.ClassLikeData().HeritageClauses) {
		if clause.AsHeritageClause().Token != ast.KindExtendsKeyword {
			continue
		}
		for _, node := range clause.AsHeritageClause().Types.Nodes {
			symbol := lowering.symbol(ast.SkipParentheses(node.AsExpressionWithTypeArguments().Expression))
			if base := lowering.classBaseDeclaration(symbol); base != nil {
				return base
			}
		}
	}
	return nil
}
func (lowering *lowering) needsStatics(declaration *ast.Node) bool {
	// A class is in the temporal dead zone even when it has no static members.
	// Cyclic graphs and namespace classes need the same ready storage for
	// construction and extends, including classes without static members.
	if lowering.cyclicModules || declaration.Parent != nil && declaration.Parent.Kind == ast.KindModuleBlock {
		return true
	}
	for _, member := range declaration.Members() {
		if member.Kind == ast.KindClassStaticBlockDeclaration ||
			ast.HasSyntacticModifier(member, ast.ModifierFlagsStatic) {
			return true
		}
	}
	base := lowering.staticBase(declaration)
	return base != nil && lowering.needsStatics(base)
}
func (lowering *lowering) staticClass(proven *checker.Type, fallback *ast.Node) *ast.Node {
	symbol := proven.Symbol()
	if symbol != nil {
		for _, declaration := range symbol.Declarations() {
			if declaration.Kind == ast.KindClassDeclaration {
				return declaration
			}
		}
	}
	return fallback
}

// Static layouts belong to source classes, independent of instance type arguments.
func (lowering *lowering) staticInstance(declaration *ast.Node) (*instance, error) {
	if staticClassDeclarationError := lowering.staticClassDeclaration(declaration); staticClassDeclarationError != nil {
		return nil, staticClassDeclarationError
	}
	symbol := lowering.symbol(declaration.Name())
	if existing := lowering.statics[symbol]; existing != nil {
		return existing, nil
	}
	if lowering.statics == nil {
		lowering.statics = map[*ast.Symbol]*instance{}
	}
	if lowering.staticGlobals == nil {
		lowering.staticGlobals = map[*ast.Symbol]int{}
	}
	if _, exists := lowering.staticGlobals[symbol]; !exists {
		local, declareLocalError := lowering.declareLocal(declaration.Name())
		if declareLocalError != nil {
			return nil, declareLocalError
		}
		lowering.result.Locals[local].Global = true
		lowering.staticStorage(declaration)
	}
	var base *instance
	if parent := lowering.staticBase(declaration); parent != nil {
		if extendsAppleError := lowering.extendsApple(
			declaration,
			lowering.symbol(parent.Name()),
		); extendsAppleError != nil {
			return nil, extendsAppleError
		}
		var staticInstanceError error
		base, staticInstanceError = lowering.staticInstance(parent)
		if staticInstanceError != nil {
			return nil, staticInstanceError
		}
	}
	if base != nil {
		if checkMemberOverridesError := lowering.checkMemberOverrides(
			declaration,
			lowering.checker.GetTypeOfSymbol(symbol),
			lowering.checker.GetTypeOfSymbol(lowering.symbol(lowering.staticBase(declaration).Name())),
			true,
		); checkMemberOverridesError != nil {
			return nil, checkMemberOverridesError
		}
	}
	lowered := &instance{
		static:      true,
		constructor: -1,
		initializer: -1,
		superReady:  -1,
		class:       len(lowering.result.Classes) + 1,
		base:        base,
		methods:     map[string]int{},
		slots:       map[string]int{},
	}
	metadata := ir.Class{
		Source:      lowering.functionSource(declaration),
		Name:        declaration.Name().Text() + "_static",
		Constructor: -1,
		Static:      true,
	}
	if base != nil {
		parent := lowering.result.Classes[base.class-1]
		metadata.Base = base.class
		metadata.Fields = append(metadata.Fields, parent.Fields...)
		metadata.Methods = append(metadata.Methods, parent.Methods...)
		metadata.StaticFlags = append(metadata.StaticFlags, parent.StaticFlags...)
		for name, function := range base.methods {
			lowered.methods[name] = function
		}
		for name, slot := range base.slots {
			lowered.slots[name] = slot
		}
	}
	metadata.OwnStart = len(metadata.Fields)
	if base != nil {
		metadata.Fields = append(metadata.Fields, ir.Field{
			Name:    "#static-parent:" + strconv.Itoa(lowered.class),
			Value:   ir.Undefined{Of: ir.Object},
			Private: true,
		})
		metadata.StaticFlags = append(metadata.StaticFlags, 0)
		metadata.StaticParent = len(metadata.Fields)
	}
	for _, member := range declaration.Members() {
		if !ast.HasSyntacticModifier(member, ast.ModifierFlagsStatic) {
			continue
		}
		if member.Name() == nil ||
			(!ast.IsIdentifier(member.Name()) && member.Name().Kind != ast.KindPrivateIdentifier) {
			return nil, lowering.notYet(member, "a static member without an identifier name")
		}
		if member.Kind == ast.KindPropertyDeclaration {
			if ast.HasSyntacticModifier(member, ast.ModifierFlagsAmbient|ast.ModifierFlagsAbstract) {
				return nil, lowering.notYet(member, "a declare or abstract static field")
			}
			of, typeOfError := lowering.typeOf(member.Name())
			if typeOfError != nil {
				return nil, typeOfError
			}
			if slotless(of) && lowering.placeholderOrigin(member.Name()) == "" {
				return nil, lowering.notYet(member, "a static field without a native slot")
			}
			if member.AsPropertyDeclaration().Initializer == nil &&
				!lowering.uninitializedDeclaration(member) &&
				!lowering.includesUndefined(lowering.checker.GetTypeAtLocation(member.Name())) {
				return nil, lowering.notYet(
					member,
					"an uninitialized nonnullable static field; initialize it at its declaration",
				)
			}
			value := zeroValue(of)
			if of.IsReference() {
				value = ir.Undefined{Of: of}
			}
			field := ir.Field{
				Name:          lowering.memberKey(member.Name(), lowered.class),
				Value:         value,
				Private:       member.Name().Kind == ast.KindPrivateIdentifier,
				Uninitialized: lowering.uninitializedDeclaration(member),
				Unset:         lowering.placeholderOrigin(member.Name()) != "",
			}
			slot := -1
			for index, previous := range metadata.Fields {
				if previous.Name == field.Name {
					slot = index
					if previous.Value.Type() != of {
						return nil, lowering.notYet(
							member,
							"a static field override with a different native representation",
						)
					}
					break
				}
			}
			if slot < 0 {
				slot = len(metadata.Fields)
				metadata.Fields = append(metadata.Fields, field)
				metadata.StaticFlags = append(metadata.StaticFlags, 0)
				metadata.Fields = append(
					metadata.Fields,
					ir.Field{Name: "#static-present:" + field.Name, Value: ir.NumberConstant{}, Private: true},
				)
				metadata.StaticFlags = append(metadata.StaticFlags, 0)
				if !field.Private {
					metadata.StaticFlags[slot] = len(metadata.Fields)
				}
			}
			if !field.Private {
				metadata.PublicFields = append(metadata.PublicFields, field)
			}
		}
	}
	lowering.result.Classes = append(lowering.result.Classes, metadata)
	lowering.statics[symbol] = lowered
	for _, member := range declaration.Members() {
		if !classFunction(member) || !ast.HasSyntacticModifier(member, ast.ModifierFlagsStatic) {
			continue
		}
		key := lowering.methodKey(member, lowered.class)
		function := len(lowering.result.Functions)
		lowered.methods[key] = function
		meta := &lowering.result.Classes[lowered.class-1]
		slot, exists := lowered.slots[key]
		if !exists {
			slot = len(meta.Methods)
			lowered.slots[key] = slot
			meta.Methods = append(meta.Methods, -1)
		}
		meta.Methods[slot] = function
		if accessorMember(member) {
			lowering.registerAccessor(lowered.class, member, function)
		} else if member.Name().Kind != ast.KindPrivateIdentifier {
			// methodKey is the identifier's plain text here, the name a view field carries (viewStaticsAdmitted).
			if lowering.staticMethodNames == nil {
				lowering.staticMethodNames = map[string]bool{}
			}
			lowering.staticMethodNames[key] = true
		}
		lowering.result.Functions = append(lowering.result.Functions, ir.Function{Name: metadata.Name + "_" + key})
	}
	outerInstance, outerType, outerNode, outerLocals :=
		lowering.instance, lowering.classType, lowering.classNode, lowering.locals
	outerSubstitution, outerMapper := lowering.substitution, lowering.typeMapper
	lowering.instance, lowering.classType, lowering.classNode = lowered, lowering.checker.GetTypeOfSymbol(
		symbol,
	), declaration.Name()
	lowering.substitution, lowering.typeMapper = nil, nil
	lowering.locals = map[*ast.Symbol]int{}
	for name, local := range outerLocals {
		if lowering.result.Locals[local].Global {
			lowering.locals[name] = local
		}
	}
	defer func() {
		lowering.instance, lowering.classType, lowering.classNode, lowering.locals =
			outerInstance, outerType, outerNode, outerLocals
		lowering.substitution, lowering.typeMapper = outerSubstitution, outerMapper
	}()
	for _, member := range declaration.Members() {
		if !classFunction(member) || !ast.HasSyntacticModifier(member, ast.ModifierFlagsStatic) {
			continue
		}
		function := lowered.methods[lowering.methodKey(member, lowered.class)]
		if signatureError := lowering.signature(function, member, lowering.thisLocal(function)); signatureError != nil {
			return nil, signatureError
		}
		if validateAccessorSignatureError := lowering.validateAccessorSignature(
			member,
			function,
		); validateAccessorSignatureError != nil {
			return nil, validateAccessorSignatureError
		}
	}
	for _, member := range declaration.Members() {
		if !classFunction(member) || !ast.HasSyntacticModifier(member, ast.ModifierFlagsStatic) {
			continue
		}
		if lowerFunctionError := lowering.lowerFunction(
			lowered.methods[lowering.methodKey(member, lowered.class)],
			member,
			-1,
		); lowerFunctionError != nil {
			return nil, lowerFunctionError
		}
	}
	return lowered, nil
}

// Allocation installs methods and accessors before the ordered field and block initializers run.
// The named map uses this static side's implementations, including inherited ones, while
// the class's virtual slots still serve nominal calls. Both keep the actual receiver as this.
func (lowering *lowering) staticDeclaration(declaration *ast.Node) ([]ir.Statement, error) {
	if staticClassDeclarationError := lowering.staticClassDeclaration(declaration); staticClassDeclarationError != nil {
		return nil, staticClassDeclarationError
	}
	if !lowering.needsStatics(declaration) && lowering.statics[lowering.symbol(declaration.Name())] == nil {
		return nil, nil
	}
	lowered, staticInstanceError := lowering.staticInstance(declaration)
	if staticInstanceError != nil {
		return nil, staticInstanceError
	}
	fields := append([]ir.Field{}, lowering.result.Classes[lowered.class-1].Fields...)
	if lowered.base != nil {
		parent := lowering.staticBase(declaration)
		slot := lowering.result.Classes[lowered.class-1].StaticParent - 1
		// Extends reads the public binding, whose name and ready point belong to
		// the source class, rather than the internal storage initialized earlier.
		checked := true
		for _, clause := range nodesOf(declaration.ClassLikeData().HeritageClauses) {
			if clause.AsHeritageClause().Token != ast.KindExtendsKeyword {
				continue
			}
			for _, element := range clause.AsHeritageClause().Types.Nodes {
				expression := ast.SkipParentheses(element.AsExpressionWithTypeArguments().Expression)
				if lowering.symbol(expression) == lowering.symbol(parent.Name()) {
					checked = !lowering.provenModuleReads[expression]
				}
			}
		}
		fields[slot].Value = ir.Read{
			Local:   lowering.locals[lowering.symbol(parent.Name())],
			Of:      ir.Object,
			Checked: checked,
		}
	}
	object := ir.Read{Local: lowering.staticGlobals[lowering.symbol(declaration.Name())], Of: ir.Object}
	statements := []ir.Statement{ir.Declare{Local: object.Local, Value: ir.ObjectLiteral{
		ProgramRegion: lowering.programClass(lowered.class),
		Fields:        fields,
		Class:         lowered.class,
		Methods:       lowered.methodList(),
	}}}
	outerInstance, outerType, outerNode := lowering.instance, lowering.classType, lowering.classNode
	lowering.instance, lowering.classType, lowering.classNode = lowered, lowering.checker.GetTypeOfSymbol(
		lowering.symbol(declaration.Name()),
	), declaration.Name()
	defer func() {
		lowering.instance, lowering.classType, lowering.classNode = outerInstance, outerType, outerNode
	}()
	available := map[string]bool{}
	if lowered.base != nil {
		for _, field := range lowering.result.Classes[lowered.base.class-1].Fields {
			available[field.Name] = true
		}
	}
	for _, member := range declaration.Members() {
		if member.Kind != ast.KindClassStaticBlockDeclaration &&
			!(member.Kind == ast.KindPropertyDeclaration && ast.HasSyntacticModifier(member, ast.ModifierFlagsStatic)) {
			continue
		}
		{
			var body *ast.Node
			if member.Kind == ast.KindClassStaticBlockDeclaration {
				body = member.AsClassStaticBlockDeclaration().Body
			} else {
				body = member.AsPropertyDeclaration().Initializer
			}
			if staticInitializationReadsError := lowering.staticInitializationReads(
				body,
				declaration,
				available,
				map[*ast.Node]uint8{},
				true,
				false,
			); staticInitializationReadsError != nil {
				return nil, staticInitializationReadsError
			}
		}
		index := len(lowering.result.Functions)
		lowering.result.Functions = append(
			lowering.result.Functions,
			ir.Function{Name: declaration.Name().Text() + "_static_initialize"},
		)
		self := lowering.thisLocal(index)
		lowering.result.Functions[index].Parameters = []int{self}
		outerThis, outerFunction, outerIndex, outerLocals :=
			lowering.this, lowering.function, lowering.functionIndex, lowering.locals
		function := lowering.result.Functions[index]
		lowering.this, lowering.function, lowering.functionIndex = self, &function, index
		lowering.locals = map[*ast.Symbol]int{}
		for symbol, local := range outerLocals {
			if lowering.result.Locals[local].Global {
				lowering.locals[symbol] = local
			}
		}
		var initializerError error
		if member.Kind == ast.KindClassStaticBlockDeclaration {
			function.Body, initializerError = lowering.statements(
				member.AsClassStaticBlockDeclaration().Body.AsBlock().Statements.Nodes,
			)
			if initializerError == nil {
				lowering.noteClassInitializer(declaration, member.AsClassStaticBlockDeclaration().Body)
			}
		} else if of, typeOfError := lowering.typeOf(member.Name()); typeOfError != nil {
			// staticInstance laid this field out by this same type and stopped where it had none, so this
			// never answers; were it to, its stop is returned below as an initializer's is.
			initializerError = typeOfError
		} else {
			value := zeroValue(of)
			initializer := member.AsPropertyDeclaration().Initializer

			if lowering.uninitializedDeclaration(member) {
				if of.IsReference() {
					value = ir.Undefined{Of: of}
				}
				if lowering.placeholderOrigin(member.Name()) != "" {
					value = lowering.placeholderInitialValue(initializer, of)
				}
			} else if initializer != nil {
				value, initializerError = lowering.expression(initializer)
				if initializerError == nil {
					lowering.noteClassInitializer(declaration, initializer)
				}
				value = fit(value, of)
			} else if of.IsReference() {
				value = ir.Undefined{Of: of}
			}
			if initializerError == nil {
				function.Body = []ir.Statement{ir.SetProperty{
					Object:        ir.Read{Local: self, Of: ir.Object},
					Name:          lowering.memberKey(member.Name(), lowered.class),
					Value:         value,
					Nullish:       lowering.fieldNullish(initializer, value),
					Define:        true,
					Uninitialized: lowering.uninitializedDeclaration(member),
					Unset:         lowering.placeholderOrigin(member.Name()) != "",
					Site:          lowering.staticWriteSite(declaration.Name()),
				}}
			}
			available[member.Name().Text()] = true
		}
		lowering.this, lowering.function, lowering.functionIndex, lowering.locals =
			outerThis, outerFunction, outerIndex, outerLocals
		if initializerError != nil {
			return nil, initializerError
		}
		lowering.result.Functions[index] = function
		statements = append(
			statements,
			ir.Evaluate{Value: ir.Call{Function: index, Arguments: []ir.Expression{object}}},
		)
	}
	statements = append(
		statements,
		ir.Declare{Local: lowering.locals[lowering.symbol(declaration.Name())], Value: object},
	)
	return statements, nil
}

func (lowering *lowering) isStaticType(proven *checker.Type) bool {
	return proven != nil &&
		len(lowering.checker.GetSignaturesOfType(proven, checker.SignatureKindConstruct)) > 0 &&
		lowering.staticClass(proven, nil) != nil
}
func (lowering *lowering) staticWriteSite(node *ast.Node) int {
	lowering.writeSites = append(lowering.writeSites, writeSite{holder: lowering.classType, node: node})
	return len(lowering.writeSites)
}

// JavaScript leaves future fields undefined. A nonnullable native slot cannot pretend that
// value is its declared type, including when an initializer calls a helper that reads it.
// judged says node is the body or a parameter of a function every call edge reaching it in this
// walk has judged (staticParameterCalls), so a call of that function's own parameter is known.
//
// Mutates: seen is the walk's record of the nodes it has read and how, shared with every call it makes so
// a body reached again the same way is read once.
func (lowering *lowering) staticInitializationReads(
	node, declaration *ast.Node,
	available map[string]bool,
	seen map[*ast.Node]uint8,
	receiver, judged bool,
) error {
	pending := false
	for _, member := range declaration.Members() {
		if member.Kind == ast.KindPropertyDeclaration &&
			ast.HasSyntacticModifier(member, ast.ModifierFlagsStatic) &&
			!available[member.Name().Text()] {
			pending = true
		}
	}
	state := uint8(1)
	if receiver {
		state = 2
	}
	if judged {
		state <<= 2
	}
	if node == nil || seen[node]&state != 0 {
		return nil
	}
	seen[node] |= state
	var failure error
	var visit ast.Visitor
	visit = func(child *ast.Node) bool {
		if failure != nil {
			return true
		}
		if ast.IsPartOfTypeNode(child) {
			return false
		}
		if child.Kind == ast.KindPropertyAccessExpression {
			access := child.AsPropertyAccessExpression()
			object := ast.SkipParentheses(access.Expression)
			current := receiver && object.Kind == ast.KindThisKeyword
			if ast.IsIdentifier(object) {
				current = lowering.symbol(object) == lowering.symbol(declaration.Name())
			}
			if current {
				symbol := lowering.checker.GetSymbolAtLocation(child.Name())
				if symbol != nil && len(symbol.Declarations()) > 0 {
					member := symbol.Declarations()[0]
					if member.Kind == ast.KindPropertyDeclaration && !available[member.Name().Text()] {
						failure = &Refused{
							Where: lowering.program.Where(child),
							What: "a static field read before its initializer has run: " +
								declaration.Name().Text() +
								"." +
								member.Name().Text(),
							Fix: "declare the field earlier, or move the read after that field's initialization",
						}
						return true
					}
					if accessorMember(member) {
						for _, candidate := range symbol.Declarations() {
							if accessorMember(candidate) {
								failure = lowering.staticInitializationReads(
									candidate.Body(),
									declaration,
									available,
									seen,
									true,
									false,
								)
								if failure != nil {
									break
								}
							}
						}
						if failure != nil {
							return true
						}
					}
				}
			}
			// An instance accessor of this class runs whenever an instance it constructed
			// during static initialization is read or written, so its bodies are reached too.
			if !current {
				if symbol := lowering.checker.GetSymbolAtLocation(child.Name()); symbol != nil {
					for _, candidate := range symbol.Declarations() {
						if accessorMember(candidate) &&
							candidate.Parent == declaration &&
							!ast.HasSyntacticModifier(candidate, ast.ModifierFlagsStatic) {
							failure = lowering.staticInitializationReads(
								candidate.Body(),
								declaration,
								available,
								seen,
								false,
								false,
							)
							if failure != nil {
								return true
							}
						}
					}
				}
			}
		}
		// A shorthand { C } is a declaration name too, the property's, and a read of the class besides.
		if ast.IsIdentifier(child) &&
			lowering.valueSymbol(child) == lowering.symbol(declaration.Name()) &&
			(!ast.IsDeclarationName(child) || child.Parent.Kind == ast.KindShorthandPropertyAssignment) {
			if !insideClass(child, declaration) {
				failure = &Refused{
					Where: lowering.program.Where(child),
					What:  "an outside helper reading a class during its declaration (the temporal dead zone)",
					Fix:   "run the helper after the class declaration, or read this inside a static method",
				}
				return true
			}
			parent := child.Parent
			if pending && (parent == nil ||
				parent.Kind != ast.KindPropertyAccessExpression ||
				parent.AsPropertyAccessExpression().Expression != child) {
				if construction := selfConstruction(child); construction != nil && !extendsClass(declaration) {
					// The class constructing itself is judged by what the construction reads, as
					// the future-read ruling judges any initializer (#1451npc): the constructor and
					// everything it reaches, against the same available fields. The arguments are
					// the new expression's own children and are walked after this.
					failure = lowering.staticConstructionReads(construction, declaration, available, seen)
				} else {
					failure = &Refused{
						Where: lowering.program.Where(child),
						What:  "a constructor object escaping before static fields are initialized",
						Fix:   "publish the class value after the last static field initializer",
					}
				}
				if failure != nil {
					return true
				}
			}
		}
		if child.Kind == ast.KindThisKeyword && receiver {
			parent := child.Parent
			if pending && (parent == nil ||
				parent.Kind != ast.KindPropertyAccessExpression ||
				parent.AsPropertyAccessExpression().Expression != child) {
				failure = &Refused{
					Where: lowering.program.Where(child),
					What:  "a constructor object escaping before static fields are initialized",
					Fix:   "publish this after the last static field initializer",
				}
				return true
			}
		}
		if child.Kind == ast.KindCallExpression {
			callee := ast.SkipParentheses(child.AsCallExpression().Expression)
			symbol := lowering.checker.GetSymbolAtLocation(callee)
			if ast.IsIdentifier(callee) {
				symbol = lowering.symbol(callee)
			}
			known := false
			if symbol != nil && len(symbol.Declarations()) > 0 {
				target := symbol.Declarations()[0]
				known = load.IsLibrary(ast.GetSourceFileOfNode(target)) ||
					load.IsPrelude(ast.GetSourceFileOfNode(target))
				if target.Kind == ast.KindFunctionDeclaration {
					known = true
					failure = lowering.staticParameterCalls(target, child, declaration, available, seen)
					if failure == nil {
						failure = lowering.staticInitializationReads(
							target.Body(),
							declaration,
							available,
							seen,
							false,
							true,
						)
					}
				}
				if target.Kind == ast.KindMethodDeclaration &&
					ast.HasSyntacticModifier(target, ast.ModifierFlagsStatic) {
					known = true
					current := false
					if callee.Kind == ast.KindPropertyAccessExpression {
						object := ast.SkipParentheses(callee.AsPropertyAccessExpression().Expression)
						current = (receiver &&
							(object.Kind == ast.KindThisKeyword || object.Kind == ast.KindSuperKeyword)) ||
							(ast.IsIdentifier(object) && lowering.symbol(object) == lowering.symbol(declaration.Name()))
					}
					failure = lowering.staticParameterCalls(target, child, declaration, available, seen)
					if failure == nil {
						failure = lowering.staticInitializationReads(
							target.Body(),
							declaration,
							available,
							seen,
							current,
							true,
						)
					}
				}
				// A parameter of the function this walk is in was judged at every edge that reached it.
				if judged &&
					target.Kind == ast.KindParameter &&
					target.Parent == node.Parent &&
					!lowering.assignedSymbol(symbol) {
					known = true
				}
			}
			if !known && lowering.staticLibraryCallsNothing(callee) {
				known = true
			}
			if known && symbol != nil && len(symbol.Declarations()) > 0 && (load.IsLibrary(
				ast.GetSourceFileOfNode(symbol.Declarations()[0]),
			) || load.IsPrelude(ast.GetSourceFileOfNode(symbol.Declarations()[0]))) {
				for _, argument := range nodesOf(child.AsCallExpression().Arguments) {
					if len(
						lowering.checker.GetSignaturesOfType(
							lowering.checker.GetTypeAtLocation(argument),
							checker.SignatureKindCall,
						),
					) == 0 {
						continue
					}
					if ast.IsFunctionLike(ast.SkipParentheses(argument)) {
						continue
					}
					target := lowering.symbol(ast.SkipParentheses(argument))
					if target != nil &&
						len(target.Declarations()) == 1 &&
						target.Declarations()[0].Kind == ast.KindFunctionDeclaration {
						failure = lowering.staticInitializationReads(
							target.Declarations()[0].Body(),
							declaration,
							available,
							seen,
							false,
							false,
						)
					} else {
						failure = lowering.notYet(
							argument,
							"an indirect callback before static fields are initialized; move it after the field initializers",
						)
					}
					if failure != nil {
						break
					}
				}
			}
			if !known && failure == nil {
				failure = lowering.notYet(
					child,
					"an indirect call before static fields are initialized; move it after the field initializers",
				)
			}
			if failure != nil {
				return true
			}
		}
		return child.ForEachChild(visit)
	}
	visit(node)
	return failure
}

// selfConstruction is the new expression name, a read of the class's own name, is the constructor
// of, `new Version(...)`, or nil where the class object is handed somewhere.
func selfConstruction(name *ast.Node) *ast.Node {
	parent := name.Parent
	for parent != nil && parent.Kind == ast.KindParenthesizedExpression {
		parent = parent.Parent
	}
	if parent != nil &&
		parent.Kind == ast.KindNewExpression &&
		ast.SkipParentheses(parent.AsNewExpression().Expression) == name {
		return parent
	}
	return nil
}

// extendsClass reports whether declaration has a base, whose constructor's reach the static
// initialization walk doesn't follow.
func extendsClass(declaration *ast.Node) bool {
	for _, clause := range nodesOf(declaration.ClassLikeData().HeritageClauses) {
		if clause.AsHeritageClause().Token == ast.KindExtendsKeyword {
			return true
		}
	}
	return false
}

// Constructing a class without a base runs, in order, the implementation's parameter defaults,
// the instance field initializers and the constructor body, each with this the new instance
// rather than the class. Overload signatures have no body and run nothing. construction, the new
// expression, is the call edge the constructor's own parameter calls are judged by.
func (lowering *lowering) staticConstructionReads(
	construction, declaration *ast.Node,
	available map[string]bool,
	seen map[*ast.Node]uint8,
) error {
	var implementation *ast.Node
	for _, member := range declaration.Members() {
		if member.Kind == ast.KindConstructor && member.Body() != nil {
			implementation = member
		}
	}
	if implementation != nil {
		if staticParameterCallsError := lowering.staticParameterCalls(
			implementation,
			construction,
			declaration,
			available,
			seen,
		); staticParameterCallsError != nil {
			return staticParameterCallsError
		}
		for _, parameter := range implementation.Parameters() {
			if staticInitializationReadsError := lowering.staticInitializationReads(
				parameter,
				declaration,
				available,
				seen,
				false,
				true,
			); staticInitializationReadsError != nil {
				return staticInitializationReadsError
			}
		}
	}
	for _, member := range declaration.Members() {
		if member.Kind == ast.KindPropertyDeclaration && !ast.HasSyntacticModifier(member, ast.ModifierFlagsStatic) {
			if staticInitializationReadsError := lowering.staticInitializationReads(
				member.AsPropertyDeclaration().Initializer,
				declaration,
				available,
				seen,
				false,
				false,
			); staticInitializationReadsError != nil {
				return staticInitializationReadsError
			}
		}
	}
	if implementation != nil {
		return lowering.staticInitializationReads(implementation.Body(), declaration, available, seen, false, true)
	}
	return nil
}

// A parameter a function calls runs what the call edge passed for it, or its default, so each edge
// reaching the function in a static initialization walk judges its own (#1451npc, Adamic's ruling):
// with neither, the parameter is undefined and the call runs no program code (debug.ts's assert,
// reached with no verboseDebugInfo); a value nothing can call runs none either; a function written
// in place, or a function declaration, is walked; anything else can't be followed and keeps the stop.
func (lowering *lowering) staticParameterCalls(
	function, edge, declaration *ast.Node,
	available map[string]bool,
	seen map[*ast.Node]uint8,
) error {
	if function.Body() == nil {
		return nil
	}
	var arguments []*ast.Node
	switch edge.Kind {
	case ast.KindCallExpression:
		arguments = nodesOf(edge.AsCallExpression().Arguments)
	case ast.KindNewExpression:
		arguments = nodesOf(edge.AsNewExpression().Arguments)
	}
	for index, parameter := range function.Parameters() {
		symbol := lowering.symbol(parameter.Name())
		if symbol == nil ||
			parameter.AsParameterDeclaration().DotDotDotToken != nil ||
			!lowering.callsParameter(function, symbol) {
			continue
		}
		var argument *ast.Node
		for position, candidate := range arguments {
			if candidate.Kind == ast.KindSpreadElement && position <= index {
				return lowering.notYet(
					candidate,
					"an indirect callback before static fields are initialized; move it after the field initializers",
				)
			}
			if position == index {
				argument = candidate
			}
		}
		if argument == nil {
			argument = parameter.AsParameterDeclaration().Initializer
		}
		if argument == nil || !lowering.mayBeCallable(lowering.checker.GetTypeAtLocation(argument)) {
			continue
		}
		inner := ast.SkipParentheses(argument)
		if ast.IsFunctionLike(inner) {
			if staticInitializationReadsError := lowering.staticInitializationReads(
				inner.Body(),
				declaration,
				available,
				seen,
				false,
				false,
			); staticInitializationReadsError != nil {
				return staticInitializationReadsError
			}
			continue
		}
		target := lowering.symbol(inner)
		if target != nil &&
			len(target.Declarations()) == 1 &&
			target.Declarations()[0].Kind == ast.KindFunctionDeclaration {
			if staticInitializationReadsError := lowering.staticInitializationReads(
				target.Declarations()[0].Body(),
				declaration,
				available,
				seen,
				false,
				false,
			); staticInitializationReadsError != nil {
				return staticInitializationReadsError
			}
			continue
		}
		return lowering.notYet(
			argument,
			"an indirect callback before static fields are initialized; move it after the field initializers",
		)
	}
	return nil
}

// callsParameter reports whether function, its parameters or its body, calls parameter by name.
func (lowering *lowering) callsParameter(function *ast.Node, parameter *ast.Symbol) bool {
	found := false
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if found || ast.IsPartOfTypeNode(node) {
			return found
		}
		if node.Kind == ast.KindCallExpression {
			callee := ast.SkipParentheses(node.AsCallExpression().Expression)
			if ast.IsIdentifier(callee) && lowering.symbol(callee) == parameter {
				found = true
				return true
			}
		}
		return node.ForEachChild(visit)
	}
	function.ForEachChild(visit)
	return found
}

// mayBeCallable reports whether any member of a value's type can be called: string | (() => string)
// can, though the union has no call signature of its own.
func (lowering *lowering) mayBeCallable(proven *checker.Type) bool {
	if proven.Flags()&(checker.TypeFlagsAny|checker.TypeFlagsUnknown) != 0 {
		return true
	}
	for _, member := range castMembers(proven) {
		if len(lowering.checker.GetSignaturesOfType(member, checker.SignatureKindCall)) > 0 {
			return true
		}
	}
	return false
}

// libraryMembersCallingNothing are the library members whose call runs no program code: Node's
// Error.captureStackTrace sets its target's stack and calls only an installed
// Error.prepareStackTrace, and every road to installing one, or to replacing captureStackTrace
// itself, stays stopped (TestPrepareStackTraceStaysStopped). Its constructorOpt is a frame marker V8 never calls. A
// member that calls its arguments, as Array.from does, isn't one.
var libraryMembersCallingNothing = map[string]bool{nodeCaptureStackTraceMember: true}

// staticLibraryCallsNothing reports whether callee is a member libraryMembersCallingNothing names,
// read off a library global. Both resolve by symbol, never by name: the receiver, past parentheses
// and casts such as tsc's (Error as any), is a global every declaration of which is a library's, and
// the member is that global's own, found on its declared type.
func (lowering *lowering) staticLibraryCallsNothing(callee *ast.Node) bool {
	unwrapped := ast.SkipOuterExpressions(callee, ast.OEKParentheses|ast.OEKAssertions)
	if unwrapped.Kind != ast.KindPropertyAccessExpression {
		return false
	}
	receiver := ast.SkipOuterExpressions(
		unwrapped.AsPropertyAccessExpression().Expression,
		ast.OEKParentheses|ast.OEKAssertions,
	)
	if !ast.IsIdentifier(receiver) {
		return false
	}
	global := lowering.checker.GetSymbolAtLocation(receiver)
	if !librarySymbol(global) {
		return false
	}
	member := lowering.checker.GetPropertyOfType(lowering.checker.GetTypeOfSymbol(global), unwrapped.Name().Text())
	return librarySymbol(member) && libraryMembersCallingNothing[nodeLibraryName(member)]
}

// librarySymbol reports whether symbol is declared, every declaration of it, by TypeScript's bundled
// library or Node's, so no program declaration merges into it.
func librarySymbol(symbol *ast.Symbol) bool {
	if symbol == nil || len(symbol.Declarations()) == 0 {
		return false
	}
	for _, declaration := range symbol.Declarations() {
		file := ast.GetSourceFileOfNode(declaration)
		if !load.IsLibrary(file) && !load.IsNodeLibrary(file) {
			return false
		}
	}
	return true
}

// Constructor built-ins have function semantics, not ordinary class storage.
func (lowering *lowering) staticProperty(node *ast.Node) error {
	receiver := node.AsPropertyAccessExpression().Expression
	if !lowering.isStaticType(lowering.checker.GetTypeAtLocation(receiver)) &&
		!(lowering.instance != nil &&
			lowering.instance.static &&
			ast.SkipParentheses(receiver).Kind == ast.KindThisKeyword) {
		return nil
	}
	symbol := lowering.checker.GetSymbolAtLocation(node.Name())
	if symbol != nil {
		for _, member := range symbol.Declarations() {
			if member.Parent != nil &&
				member.Parent.Kind == ast.KindClassDeclaration &&
				ast.HasSyntacticModifier(member, ast.ModifierFlagsStatic) {
				return nil
			}
		}
	}
	return lowering.notYet(node, "an implicit constructor property such as prototype, name or length")
}

func (lowering *lowering) staticClassDeclaration(declaration *ast.Node) error {
	if ast.HasSyntacticModifier(declaration, ast.ModifierFlagsAmbient) {
		return lowering.notYet(declaration, "a declare class without a runtime definition")
	}
	for _, clause := range nodesOf(declaration.ClassLikeData().HeritageClauses) {
		if clause.AsHeritageClause().Token == ast.KindExtendsKeyword && lowering.staticBase(declaration) == nil {
			// Lifting this stop reopens a road into a catch, which the catch narrowing stands on (looseCaughtRoad,
			// loose_slots.go).
			return lowering.notYet(clause, "a computed class base; name the base class directly")
		}
	}
	// Instance-private names belong to instance storage, even in the declaring class.
	// Diagnose this shape before registering static bodies: the wrong method key can
	// otherwise reach call-target analysis as an internal compiler error.
	for _, member := range declaration.Members() {
		if member.Kind != ast.KindClassStaticBlockDeclaration &&
			!ast.HasSyntacticModifier(member, ast.ModifierFlagsStatic) {
			continue
		}
		var failure error
		var visit ast.Visitor
		visit = func(node *ast.Node) bool {
			if node.Kind == ast.KindPropertyAccessExpression && node.Name().Kind == ast.KindPrivateIdentifier {
				symbol := lowering.checker.GetSymbolAtLocation(node.Name())
				if symbol != nil && len(symbol.Declarations()) > 0 {
					target := symbol.Declarations()[0]
					if target.Parent == declaration && !ast.HasSyntacticModifier(target, ast.ModifierFlagsStatic) {
						failure = &Refused{
							Where: lowering.program.Where(node),
							What: "instance private storage reached from a static member: " +
								declaration.Name().Text() +
								"." +
								node.Name().Text() +
								" (adamic/private-instance-from-static)",
							Fix: "move the private access into an instance method; call that instance method from the static member",
						}
						return true
					}
				}
			}
			return node.ForEachChild(visit)
		}
		member.ForEachChild(visit)
		if failure != nil {
			return failure
		}
	}
	return nil
}

func (lowering *lowering) staticStorage(declaration *ast.Node) {
	symbol := lowering.symbol(declaration.Name())
	if _, exists := lowering.staticGlobals[symbol]; exists {
		return
	}
	local := len(lowering.result.Locals)
	lowering.result.Locals = append(
		lowering.result.Locals,
		ir.Local{Name: declaration.Name().Text() + "_class", Type: ir.Object, Function: -1, Global: true},
	)
	lowering.staticGlobals[symbol] = local
	lowering.noteLocal(local, lowering.checker.GetTypeOfSymbol(symbol), declaration.Name())
}
func insideClass(node, declaration *ast.Node) bool {
	for parent := node.Parent; parent != nil; parent = parent.Parent {
		if parent.Kind == ast.KindClassDeclaration {
			return parent == declaration
		}
	}
	return false
}
func (lowering *lowering) staticClassRead(node *ast.Node) (ir.Expression, bool) {
	symbol := lowering.symbol(node)
	declaration := lowering.classes[symbol]
	local, exists := lowering.staticGlobals[symbol]
	if !exists || !insideClass(node, declaration) {
		return nil, false
	}
	return ir.Read{Local: local, Of: ir.Object, Checked: !lowering.provenModuleReads[node]}, true
}

// Looking up the constructor precedes evaluating new's arguments. Instance allocators
// remain independent functions, so make that declaration-readiness check explicit here.
func (lowering *lowering) staticConstruct(
	node, declaration *ast.Node,
	constructor int,
	arguments []ir.Expression,
) ir.Expression {
	symbol := lowering.symbol(declaration.Name())
	_, hasStorage := lowering.staticGlobals[symbol]
	if !hasStorage {
		return ir.Call{Function: constructor, Arguments: arguments, Returns: ir.Object}
	}
	expression := ast.SkipParentheses(node.AsNewExpression().Expression)
	receiver := ir.Expression(
		ir.Read{Local: lowering.locals[symbol], Of: ir.Object, Checked: !lowering.provenModuleReads[expression]},
	)
	if inner, handled := lowering.staticClassRead(ast.SkipParentheses(node.AsNewExpression().Expression)); handled {
		receiver = inner
	}
	index := len(lowering.result.Functions)
	self := len(lowering.result.Locals)
	lowering.result.Locals = append(lowering.result.Locals, ir.Local{Name: "class", Type: ir.Object, Function: index})
	function := ir.Function{
		Name:              "class_ready_new",
		Parameters:        []int{self},
		Returns:           ir.Object,
		Receiver:          true,
		ForwardsArguments: constructor + 1,
		RestElement:       lowering.result.Functions[constructor].RestElement,
	}
	forwarded := []ir.Expression{}
	for _, parameter := range lowering.result.Functions[constructor].Parameters {
		local := len(lowering.result.Locals)
		incoming := lowering.result.Locals[parameter]
		incoming.Function, incoming.Global, incoming.Captured, incoming.Borrowed = index, false, false, false
		lowering.result.Locals = append(lowering.result.Locals, incoming)
		function.Parameters = append(function.Parameters, local)
		forwarded = append(forwarded, ir.Read{Local: local, Of: incoming.Type})
	}
	function.Body = []ir.Statement{ir.Return{Value: ir.Call{
		Function:     constructor,
		Arguments:    forwarded,
		Returns:      ir.Object,
		ForwardCount: true,
		RestPacked:   true,
	}}}
	lowering.result.Functions = append(lowering.result.Functions, function)
	return ir.Call{Function: index, Arguments: append([]ir.Expression{receiver}, arguments...), Returns: ir.Object}
}
