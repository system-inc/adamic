package lower

import (
	"maps"
	"sort"
	"strings"
	"sync/atomic"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
)

// placeholderDeclaration admits only literal slot initializers. A shadowed
// undefined binding is an ordinary assertion, as are calls and standalone values.
func (lowering *lowering) placeholderDeclaration(written *ast.Node) bool {
	if !lowering.uninitializedInitializer(written) {
		return false
	}
	node := written
	for node.Parent != nil &&
		(node.Parent.Kind == ast.KindParenthesizedExpression || node.Parent.Kind == ast.KindAsExpression) {
		node = node.Parent
	}
	if node.Parent == nil {
		return false
	}
	switch parent := node.Parent; parent.Kind {
	case ast.KindVariableDeclaration:
		return parent.AsVariableDeclaration().Initializer == node
	case ast.KindPropertyDeclaration:
		return parent.AsPropertyDeclaration().Initializer == node
	case ast.KindParameter:
		return parent.AsParameterDeclaration().Initializer == node
	case ast.KindPropertyAssignment:
		return parent.AsPropertyAssignment().Initializer == node
	case ast.KindBinaryExpression:
		binary := parent.AsBinaryExpression()
		return binary.OperatorToken.Kind == ast.KindEqualsToken && binary.Right == node
	}
	return false
}

// placeholderZero is the observable undefined payload of an unset slot.
func placeholderZero(of ir.Type) ir.Expression {
	if of.IsReference() {
		return ir.Undefined{Of: of}
	}
	if of == ir.MaybeBoolean {
		return ir.MaybeOf{Of: of}
	}
	return zeroValue(of)
}

// Placeholder storage uses the existing counted union: `NULL` is undefined,
// adamic_null is null, and each present arm retains its ordinary ownership.
func placeholderStorage(of ir.Type) ir.Type {
	if of == 0 {
		return 0
	}
	return ir.Union
}

func (lowering *lowering) placeholderInitialValue(written *ast.Node, of ir.Type) ir.Expression {
	if written != nil && lowering.uninitializedInitializer(written) {
		node := ast.SkipParentheses(written)
		for node.Kind == ast.KindAsExpression {
			node = ast.SkipParentheses(node.AsAsExpression().Expression)
		}
		if ast.SkipParentheses(node.AsNonNullExpression().Expression).Kind == ast.KindNullKeyword {
			return fit(ir.Null{}, of)
		}
	}
	return placeholderZero(of)
}

// placeholderResetRefusal refuses a reset to a placeholder (x = undefined!) of a local whose
// readiness flag the backends never declare where the reset can reach it. The flag is declared
// with its local's declaration (ir.Declare) or held in its cell. A parameter without a default and
// a for-of or for-in variable have no declaration, unless a closure captures them into a cell; an
// async frame's local declares its flag in the resume block it starts in, and a reset after an
// await is in another. Each such reset wrote an undeclared flag: C that does not compile,
// JavaScript that throws a ReferenceError. A defaulted or destructured parameter is declared from
// its incoming value, so it has its flag.
func (lowering *lowering) placeholderResetRefusal(target *ast.Node, local int) error {
	what, fix := "", ""
	var declaration *ast.Node
	if symbol := lowering.symbol(target); symbol != nil {
		declaration = symbol.ValueDeclaration()
	}
	root := declaration
	for root != nil && root.Kind == ast.KindBindingElement {
		root = root.Parent.Parent
	}
	switch {
	case lowering.result.Locals[local].Global:
		// A global's flag is static, declared once for the whole program.
	case !lowering.result.Locals[local].Captured &&
		declaration != nil &&
		declaration.Kind == ast.KindParameter &&
		declaration.AsParameterDeclaration().Initializer == nil:
		what, fix = "a parameter", "declare a local with let and assign the placeholder to it, or give the "+
			"parameter a value of its type"
	case !lowering.result.Locals[local].Captured &&
		root != nil &&
		root.Kind == ast.KindVariableDeclaration &&
		root.Parent.Parent.Kind == ast.KindForOfStatement:
		what, fix = "a for-of loop variable", "declare a local with let in the loop body and assign the placeholder "+
			"to it, or give the loop variable a value of its type"
	case !lowering.result.Locals[local].Captured &&
		root != nil &&
		root.Kind == ast.KindVariableDeclaration &&
		root.Parent.Parent.Kind == ast.KindForInStatement:
		what, fix = "a for-in loop variable", "declare a local with let in the loop body and assign the placeholder "+
			"to it, or give the loop variable a value of its type"
	case lowering.result.Locals[local].Function >= 0 &&
		lowering.result.Functions[lowering.result.Locals[local].Function].Generator:
		what, fix = "a local of a generator function", "give the local a value of its type, or hold the placeholder "+
			"in a local of a function that isn't a generator"
	case lowering.result.Locals[local].Function >= 0 &&
		lowering.result.Functions[lowering.result.Locals[local].Function].Async:
		what, fix = "a local of an async function", "give the local a value of its type, or hold the placeholder in "+
			"a local of a synchronous function"
	case lowering.result.Locals[local].Function < 0 && moduleAwaits(ast.GetSourceFileOfNode(target).AsNode()):
		what, fix = "a block local of a module that awaits at its top level", "give the local a value of its type, "+
			"or hold the placeholder in a top-level let"
	}
	if what == "" {
		return nil
	}
	return &Refused{Where: lowering.program.Where(target), What: "a placeholder reset of " + what, Fix: fix}
}

// moduleAwaits is whether a file awaits outside every function, which makes its top level an
// async function after lowering (flow's async normalization), with its block locals in frame cells.
func moduleAwaits(file *ast.Node) bool {
	var awaits ast.Visitor
	awaits = func(node *ast.Node) bool {
		if ast.IsFunctionLike(node) {
			return false
		}
		if node.Kind == ast.KindAwaitExpression ||
			node.Kind == ast.KindForOfStatement && node.AsForInOrOfStatement().AwaitModifier != nil {
			return true
		}
		return node.ForEachChild(awaits)
	}
	return file.ForEachChild(awaits)
}

func (lowering *lowering) placeholderOptional(of *checker.Type) bool {
	return lowering.includesUndefined(of) || lowering.includesNull(of)
}

// Only a placeholder compared with literal null gets the ruling's loose
// nullish comparison. General coercing equality retains its refusal.
func (lowering *lowering) placeholderNullishTest(written *ast.Node) bool {
	if written == nil {
		return false
	}
	node := written
	if node.Kind != ast.KindBinaryExpression {
		node = node.Parent
	}
	if node == nil || node.Kind != ast.KindBinaryExpression {
		return false
	}
	binary := node.AsBinaryExpression()
	if binary.OperatorToken.Kind != ast.KindEqualsEqualsToken &&
		binary.OperatorToken.Kind != ast.KindExclamationEqualsToken {
		return false
	}
	left, right := ast.SkipParentheses(binary.Left), ast.SkipParentheses(binary.Right)
	return left.Kind == ast.KindNullKeyword && lowering.placeholderReadOrigin(right) != "" ||
		right.Kind == ast.KindNullKeyword && lowering.placeholderReadOrigin(left) != ""
}

func (lowering *lowering) placeholderKey(symbol *ast.Symbol) string {
	if symbol == nil || len(symbol.Declarations()) == 0 {
		return ""
	}
	declaration := symbol.Declarations()[0]
	return lowering.program.Where(declaration) + ":" + symbol.Name()
}

func (lowering *lowering) placeholderSymbolOrigin(symbol *ast.Symbol) string {
	return lowering.result.PlaceholderSources[lowering.placeholderKey(symbol)]
}

func (lowering *lowering) placeholderOrigin(node *ast.Node) string {
	if node == nil {
		return ""
	}
	return lowering.placeholderSymbolOrigin(lowering.symbol(ast.SkipParentheses(node)))
}

// notePlaceholderSlots' answer, PlaceholderSources and PlaceholderViews, reads only the checker and the
// program, unless a type mapper is in force (placeholderOptional reaches concrete) or a caller kept a slot
// (slotType reads slots.explicit). The latent census makes a fresh lowering for each of its units, and each
// walked every module of the program again: 22% of the tsc entry census's CPU (#6xt6p1f). So a census run
// hands its lowerings one placeholderSlotCache, and a lowering under neither takes a copy of the answer the
// first such lowering over its checker and program walked.

// placeholderSlotCache is notePlaceholderSlots' answer for each checker and program a run's lowerings
// walked under no type mapper and no kept slot. Production makes none and walks; the latent census makes
// one a run (lower.go.txt's latentRun, units.go.txt's latentFullSelected), which state_copy shares. A run
// lowers one unit at a time, so it takes no lock.
type placeholderSlotCache struct {
	answers map[placeholderSlotKey]placeholderSlotAnswer
}

// placeholderSlotKey is what the answer is a function of. A run asks the program for a checker per file,
// and the program holds those checkers itself, so the key keeps nothing alive the program doesn't.
type placeholderSlotKey struct {
	checker *checker.Checker
	program *load.Program
}

// placeholderSlotAnswer is one walk's two maps, which no lowering holds: each takes clones of them.
type placeholderSlotAnswer struct {
	sources ir.SortedMap[string, string]
	views   ir.SortedMap[string, string]
}

// placeholderSlotWalks, when a test sets it, counts the walks notePlaceholderSlots makes, so a pin holds a
// run's lowerings to one walk per checker and program. It's nil outside those tests.
var placeholderSlotWalks atomic.Pointer[atomic.Int64]

// placeholderSlotCompare, set only by tests, walks the program again beside every answer taken from the
// cache and panics where the two differ (placeholderSlotsCompared). Tests that set it aren't parallel, and
// no parallel test runs beside a sequential one.
var placeholderSlotCompare atomic.Bool

// notePlaceholderSlots fills PlaceholderSources and PlaceholderViews once a lowering: a copy of the cached
// answer where this lowering may take one, else its own walk.
func (lowering *lowering) notePlaceholderSlots() {
	// The refusal pass is also used independently of IR construction.
	if lowering.result == nil {
		lowering.result = &ir.Program{}
	}
	if lowering.result.PlaceholderSources != nil {
		return
	}
	// A type mapper or a kept slot can give this lowering an answer of its own, so it walks, and neither
	// reads the cache nor fills it. Nothing calls this under either today, so the guard is held by a pin alone.
	if lowering.placeholderSlots == nil || lowering.typeMapper != nil || len(lowering.slots.explicit) != 0 {
		lowering.walkPlaceholderSlots()
		return
	}
	key := placeholderSlotKey{checker: lowering.checker, program: lowering.program}
	if answer, found := lowering.placeholderSlots.answers[key]; found {
		if placeholderSlotCompare.Load() {
			lowering.placeholderSlotsCompared(answer)
		}
		// Clones, since a lowering writes its own maps and every later lowering's copy comes from these.
		lowering.result.PlaceholderSources, lowering.result.PlaceholderViews = maps.Clone(
			answer.sources,
		), maps.Clone(answer.views)
		return
	}
	lowering.walkPlaceholderSlots()
	if lowering.placeholderSlots.answers == nil {
		lowering.placeholderSlots.answers = map[placeholderSlotKey]placeholderSlotAnswer{}
	}
	lowering.placeholderSlots.answers[key] = placeholderSlotAnswer{
		sources: maps.Clone(lowering.result.PlaceholderSources),
		views:   maps.Clone(lowering.result.PlaceholderViews),
	}
}

// placeholderSlotsCompared walks the program into a scratch result beside an answer taken from the cache,
// and panics where the fresh maps aren't the cached ones. The lowering goes on from the cached answer, as
// it would without the comparison.
func (lowering *lowering) placeholderSlotsCompared(answer placeholderSlotAnswer) {
	outer := lowering.result
	lowering.result = &ir.Program{}
	lowering.walkPlaceholderSlots()
	walked := placeholderSlotAnswer{
		sources: lowering.result.PlaceholderSources,
		views:   lowering.result.PlaceholderViews,
	}
	lowering.result = outer
	var differences []string
	if !maps.Equal(answer.sources, walked.sources) {
		differences = append(differences, "PlaceholderSources: only cached "+
			placeholderSlotsOnly(answer.sources, walked.sources)+
			", only fresh "+
			placeholderSlotsOnly(walked.sources, answer.sources))
	}
	if !maps.Equal(answer.views, walked.views) {
		differences = append(differences, "PlaceholderViews: only cached "+
			placeholderSlotsOnly(answer.views, walked.views)+
			", only fresh "+
			placeholderSlotsOnly(walked.views, answer.views))
	}
	if len(differences) != 0 {
		// Invariant: an answer is cached under the checker and program it was walked over, and the walk reads
		// nothing else, so a fresh walk finds the same slots; a difference is a cache keyed wrong.
		panic(
			"placeholder slot comparison (#6xt6p1f): the cached answer for this checker and program " +
				"isn't a fresh walk's; " +
				strings.Join(differences, "; "),
		)
	}
}

// placeholderSlotsOnly is every entry of one map that the other lacks or holds with another value, as
// key=value, sorted.
func placeholderSlotsOnly(one, other ir.SortedMap[string, string]) string {
	entries := []string{}
	for key, value := range one {
		if held, found := other[key]; !found || held != value {
			entries = append(entries, key+"="+value)
		}
	}
	sort.Strings(entries)
	return "[" + strings.Join(entries, " ") + "]"
}

// walkPlaceholderSlots walks every module of the program for its placeholder slots, into l.result.
// The transfer graph is conservative across branches and loops. A copied local
// never loses its origin when another path writes it. Readiness still proves
// individual writes using the existing CFG; every remaining use as T is checked.
func (lowering *lowering) walkPlaceholderSlots() {
	if counter := placeholderSlotWalks.Load(); counter != nil {
		counter.Add(1)
	}
	lowering.result.PlaceholderSources = map[string]string{}
	lowering.result.PlaceholderViews = map[string]string{}
	type transfer struct {
		to   string
		from *ast.Node
	}
	var transfers []transfer
	var views []transfer
	// A destructured name's transfer: the field it's read from (placeholderBindingField).
	type fieldTransfer struct {
		to    string
		field *ast.Symbol
	}
	var fieldTransfers []fieldTransfer
	inferred := map[string]bool{}
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if ast.IsPartOfTypeNode(node) {
			return false
		}
		var target *ast.Node
		var value *ast.Node
		switch node.Kind {
		case ast.KindVariableDeclaration:
			target, value = node.Name(), node.AsVariableDeclaration().Initializer
			if ast.IsIdentifier(target) {
				key := lowering.placeholderKey(lowering.symbol(target))
				inferred[key] = node.AsVariableDeclaration().Type == nil ||
					lowering.placeholderOptional(lowering.checker.GetTypeOfSymbol(lowering.symbol(target)))
				if value != nil {
					transfers = append(transfers, transfer{key, value})
				}
			} else if target.Kind == ast.KindObjectBindingPattern &&
				node.AsVariableDeclaration().Type == nil &&
				value != nil {
				// const { parent } = node is const parent = node.parent (#s59xxn3): each plain name the pattern
				// reads a field into is a slot of the field's placeholder, its read flowing unset and its first
				// use checked. A typed pattern, a default or a nested pattern stays checked at the binding.
				destructured := lowering.checker.GetTypeAtLocation(value)
				for _, binding := range target.AsBindingPattern().Elements.Nodes {
					if field := lowering.placeholderBindingField(binding, destructured); field != nil {
						key := lowering.placeholderKey(lowering.symbol(binding.Name()))
						inferred[key] = true
						fieldTransfers = append(fieldTransfers, fieldTransfer{key, field})
					}
				}
			}
		case ast.KindPropertyDeclaration:
			target, value = node.Name(), node.AsPropertyDeclaration().Initializer
			key := lowering.placeholderKey(lowering.symbol(target))
			inferred[key] = lowering.placeholderOptional(lowering.checker.GetTypeOfSymbol(lowering.symbol(target)))
			if value != nil {
				transfers = append(transfers, transfer{key, value})
			}
		case ast.KindParameter:
			target, value = node.Name(), node.AsParameterDeclaration().Initializer
		case ast.KindCallExpression:
			if signature := lowering.checker.GetResolvedSignature(node); signature != nil {
				parameters := signature.Parameters()
				for index, argument := range nodesOf(node.AsCallExpression().Arguments) {
					if index < len(parameters) &&
						lowering.placeholderOptional(lowering.checker.GetTypeOfSymbol(parameters[index])) {
						key := lowering.placeholderKey(parameters[index])
						inferred[key] = true
						transfers = append(transfers, transfer{key, argument})
					}
				}
			}
		case ast.KindPropertyAssignment:
			target, value = node.Name(), node.AsPropertyAssignment().Initializer
			key := lowering.placeholderKey(lowering.symbol(target))
			inferred[key] = lowering.placeholderOptional(lowering.checker.GetTypeOfSymbol(lowering.symbol(target)))
			transfers = append(transfers, transfer{key, value})
		case ast.KindBinaryExpression:
			binary := node.AsBinaryExpression()
			if binary.OperatorToken.Kind == ast.KindEqualsToken {
				target, value = ast.SkipParentheses(binary.Left), binary.Right
				if ast.IsIdentifier(target) || target.Kind == ast.KindPropertyAccessExpression {
					if target.Kind == ast.KindPropertyAccessExpression {
						// An any-valued receiver has no declared property symbol. It cannot carry a placeholder slot.
						if symbol := lowering.symbol(target); symbol != nil {
							key := lowering.placeholderKey(symbol)
							inferred[key] = lowering.placeholderOptional(lowering.checker.GetTypeOfSymbol(symbol))
						}
					}
					transfers = append(transfers, transfer{lowering.placeholderKey(lowering.symbol(target)), value})
				}
			}
		}
		if node.Kind == ast.KindObjectLiteralExpression {
			properties := node.AsObjectLiteralExpression().Properties.Nodes
			if len(properties) > 0 && properties[0].Kind == ast.KindSpreadAssignment {
				source := lowering.checker.GetNonNullableType(
					lowering.checker.GetTypeAtLocation(properties[0].AsSpreadAssignment().Expression),
				)
				target := lowering.checker.GetTypeAtLocation(node)
				for _, field := range lowering.checker.GetPropertiesOfType(target) {
					if from := lowering.checker.GetPropertyOfType(
						source,
						field.Name(),
					); from != nil && len(from.Declarations()) > 0 {
						views = append(views, transfer{lowering.placeholderKey(field), from.Declarations()[0].Name()})
					}
				}
			}
		}
		if node.Parent != nil && ast.IsExpression(node) && !ast.IsDeclarationName(node) && !ast.IsPartOfTypeNode(node) {
			if targetType := lowering.slotType(node); targetType != nil {
				sourceType := lowering.checker.GetTypeAtLocation(node)
				if sourceType.Flags()&checker.TypeFlagsObject != 0 && targetType.Flags()&checker.TypeFlagsObject != 0 {
					for _, field := range lowering.checker.GetPropertiesOfType(targetType) {
						if source := lowering.checker.GetPropertyOfType(
							sourceType,
							field.Name(),
						); source != nil && len(source.Declarations()) > 0 {
							views = append(
								views,
								transfer{lowering.placeholderKey(field), source.Declarations()[0].Name()},
							)
						}
					}
				}
			}
		}
		if target != nil && lowering.uninitializedInitializer(value) {
			key := lowering.placeholderKey(lowering.symbol(target))
			if key != "" && lowering.result.PlaceholderSources[key] == "" {
				lowering.result.PlaceholderSources[key] = sourceExpression(target)
			}
		}
		return node.ForEachChild(visit)
	}
	for _, file := range lowering.program.CompilerProgram().GetSourceFiles() {
		if !load.IsLibrary(file) && !load.IsPrelude(file) {
			visit(file.AsNode())
		}
	}
	var origins func(*ast.Node) string
	origins = func(written *ast.Node) string {
		if written == nil {
			return ""
		}
		node := ast.SkipParentheses(written)
		if node.Kind == ast.KindConditionalExpression {
			conditional := node.AsConditionalExpression()
			if origin := origins(conditional.WhenTrue); origin != "" {
				return origin
			}
			return origins(conditional.WhenFalse)
		}
		if node.Kind == ast.KindAsExpression {
			return origins(node.AsAsExpression().Expression)
		}
		if ast.IsIdentifier(node) || node.Kind == ast.KindPropertyAccessExpression {
			return lowering.placeholderReadOrigin(node)
		}
		return ""
	}
	for changed := true; changed; {
		changed = false
		for _, edge := range views {
			if edge.to == "" ||
				lowering.result.PlaceholderSources[edge.to] != "" ||
				lowering.result.PlaceholderViews[edge.to] != "" {
				continue
			}
			if origin := origins(edge.from); origin != "" {
				lowering.result.PlaceholderViews[edge.to] = origin
				changed = true
			}
		}
		for _, edge := range transfers {
			if edge.to == "" || lowering.result.PlaceholderSources[edge.to] != "" || !inferred[edge.to] {
				continue
			}
			if origin := origins(edge.from); origin != "" {
				lowering.result.PlaceholderSources[edge.to] = origin
				changed = true
			}
		}
		for _, edge := range fieldTransfers {
			if edge.to == "" || lowering.result.PlaceholderSources[edge.to] != "" || !inferred[edge.to] {
				continue
			}
			// The field's own placeholder, or the one a view of it holds, as placeholderDestructuredRead reads it.
			origin := lowering.placeholderSymbolOrigin(edge.field)
			if origin == "" {
				origin = lowering.result.PlaceholderViews[lowering.placeholderKey(edge.field)]
			}
			if origin != "" {
				lowering.result.PlaceholderSources[edge.to] = origin
				changed = true
			}
		}
	}
}

// placeholderBindingField is the field a declaration's object pattern reads into binding when the binding can
// be a placeholder slot as a plain name is (#s59xxn3): a plain name at the pattern's top level, with no default
// and no rest, read from a field destructured names, by an identifier or a string. Anything else is nil.
func (lowering *lowering) placeholderBindingField(binding *ast.Node, destructured *checker.Type) *ast.Symbol {
	if binding.Kind != ast.KindBindingElement || binding.Name() == nil || !ast.IsIdentifier(binding.Name()) {
		return nil
	}
	element := binding.AsBindingElement()
	if element.DotDotDotToken != nil || element.Initializer != nil {
		return nil
	}
	field := binding.Name().Text()
	if element.PropertyName != nil {
		if !ast.IsIdentifier(element.PropertyName) && element.PropertyName.Kind != ast.KindStringLiteral {
			return nil
		}
		field = element.PropertyName.Text()
	}
	return lowering.checker.GetPropertyOfType(destructured, field)
}

// placeholderAllowsUnset is deliberately narrower than acceptsUndefined: a
// template or a container element is a use as T, even when Node tolerates it.
func (lowering *lowering) placeholderAllowsUnset(original *ast.Node) bool {
	return lowering.unsetAllowed(original, lowering.placeholderOptional)
}

// unsetAllowed is whether original, the read of a slot that may be unset, is a test of it or flows into a slot whose
// type admits takes an unset value for.
func (lowering *lowering) unsetAllowed(original *ast.Node, admits func(*checker.Type) bool) bool {
	if comparedWithUndefined(original) || lowering.placeholderNullishTest(original.Parent) {
		return true
	}
	node := original
	for node.Parent != nil &&
		(node.Parent.Kind == ast.KindParenthesizedExpression || node.Parent.Kind == ast.KindAsExpression) {
		node = node.Parent
	}
	parent := node.Parent
	if parent == nil {
		return false
	}
	switch parent.Kind {
	case ast.KindPropertyAccessExpression:
		// The receiver of a ?. is a presence test (Adamic.md#nullability.placeholder-honest-unset): the ?. reads
		// undefined where the placeholder is still unset, as Node does (#0d56xpd). Only ?. exactly: a plain read
		// through the placeholder is a use as T, checked.
		if lowering.placeholderChainObject(original) {
			return true
		}
	case ast.KindIfStatement:
		return parent.AsIfStatement().Expression == node
	case ast.KindWhileStatement:
		return parent.AsWhileStatement().Expression == node
	case ast.KindDoStatement:
		return parent.AsDoStatement().Expression == node
	case ast.KindTypeOfExpression:
		return true
	case ast.KindPrefixUnaryExpression:
		return parent.AsPrefixUnaryExpression().Operator == ast.KindExclamationToken
	case ast.KindConditionalExpression:
		if parent.AsConditionalExpression().Condition == node {
			return true
		}
		return lowering.unsetAllowed(parent, admits)
	case ast.KindBinaryExpression:
		binary := parent.AsBinaryExpression()
		if binary.OperatorToken.Kind == ast.KindEqualsToken &&
			binary.Right == node &&
			ast.SkipParentheses(binary.Left).Kind == ast.KindElementAccessExpression {
			return false
		}
		if binary.Left == node && (binary.OperatorToken.Kind == ast.KindQuestionQuestionToken ||
			binary.OperatorToken.Kind == ast.KindAmpersandAmpersandToken ||
			binary.OperatorToken.Kind == ast.KindBarBarToken) {
			return true
		}
		if binary.OperatorToken.Kind == ast.KindEqualsToken &&
			binary.Right == node &&
			lowering.placeholderOrigin(binary.Left) != "" {
			return true
		}
		if binary.OperatorToken.Kind == ast.KindAmpersandAmpersandToken ||
			binary.OperatorToken.Kind == ast.KindBarBarToken {
			return lowering.unsetAllowed(parent, admits)
		}
	case ast.KindVariableDeclaration:
		return parent.AsVariableDeclaration().Initializer == node && lowering.placeholderOrigin(parent.Name()) != ""
	case ast.KindPropertyAssignment:
		return parent.AsPropertyAssignment().Initializer == node && lowering.placeholderOrigin(parent.Name()) != ""
	case ast.KindCallExpression:
		callee := ast.SkipParentheses(parent.AsCallExpression().Expression)
		if callee.Kind == ast.KindPropertyAccessExpression {
			receiver := lowering.checker.GetNonNullableType(
				lowering.checker.GetTypeAtLocation(callee.AsPropertyAccessExpression().Expression),
			)
			if lowering.isArrayType(receiver) || lowering.isLibraryType(receiver, "Map", "Set") {
				switch callee.Name().Text() {
				case "set", "add", "push", "unshift", "splice", "fill":
					return false
				}
			}
		}
	case ast.KindArrayLiteralExpression, ast.KindSpreadElement:
		return false
	}
	contextual := lowering.slotType(node)
	return contextual != nil && admits(contextual)
}

// placeholderChainObject reports whether node, a placeholder's read, is the receiver a property access
// tests with its ?., through parentheses and assertions, and holds an object when it's set (#0d56xpd). The
// read is the placeholder's storage, a union that may hold undefined or null, which placeholderRead hands
// the ?. as the nullable object pointer it tests. A receiver of any other representation keeps its checked
// use, as before. The ?. is questionDot's: a guarded chain's step runs as a plain read (#cdpxjmb), and so
// keeps the placeholder's check.
func (lowering *lowering) placeholderChainObject(node *ast.Node) bool {
	at := node
	for at.Parent != nil &&
		(at.Parent.Kind == ast.KindParenthesizedExpression || at.Parent.Kind == ast.KindAsExpression) {
		at = at.Parent
	}
	access := at.Parent
	if access == nil ||
		access.Kind != ast.KindPropertyAccessExpression ||
		access.AsPropertyAccessExpression().Expression != at ||
		!lowering.questionDot(access) {
		return false
	}
	present, known := lowering.representation(
		lowering.checker.GetNonNullableType(lowering.checker.GetTypeAtLocation(node)),
	)
	return known && present == ir.Object
}

func (lowering *lowering) placeholderRead(node *ast.Node, value ir.Expression, origin string) ir.Expression {
	if lowering.placeholderAllowsUnset(node) {
		if !lowering.placeholderChainObject(node) {
			return value
		}
		// An unset placeholder reads undefined at the ?., and a set one is the object it holds. A storage
		// that isn't a union has no undefined for the ?. to test, so it keeps the placeholder's check below
		// and fails closed (Lower's should on #0d56xpd); placeholderStorage makes every one a union today.
		if value.Type() == ir.Union {
			return lowering.optionalNullableObject(value)
		}
	}
	use := "use as T"
	at := node
	for at.Parent != nil && at.Parent.Kind == ast.KindParenthesizedExpression {
		at = at.Parent
	}
	if parent := at.Parent; parent != nil {
		switch parent.Kind {
		case ast.KindPropertyAccessExpression, ast.KindElementAccessExpression:
			use = "property read"
		case ast.KindCallExpression:
			use = "argument"
			if parent.AsCallExpression().Expression == at {
				use = "call"
			}
		case ast.KindReturnStatement:
			use = "return"
		case ast.KindVariableDeclaration, ast.KindBinaryExpression, ast.KindPropertyAssignment:
			use = "assignment"
		case ast.KindArrayLiteralExpression:
			use = "container element"
		}
	}
	of, known := lowering.representation(lowering.checker.GetNonNullableType(lowering.checker.GetTypeAtLocation(node)))
	if !known {
		of = ir.Union
	}
	checkArm := false
	if symbol := lowering.symbol(node); symbol != nil {
		declared, _ := lowering.representation(
			lowering.checker.GetNonNullableType(lowering.checker.GetTypeOfSymbol(symbol)),
		)
		checkArm = declared == ir.Union && of != ir.Union
		if checkArm && (of == ir.Weak || of.IsTypedArray()) {
			lowering.holdUnlowerable(
				lowering.notYet(node, "a placeholder narrowing without a present-arm storage check"),
			)
		}
	}
	return ir.PlaceholderUse{
		Value:    value,
		Origin:   origin,
		Use:      use,
		Path:     sourceExpression(node),
		Where:    lowering.program.Where(node),
		CheckArm: checkArm,
		Of:       of,
	}
}

func placeholderProven(value ir.Expression, program *ir.Program, ready []bool, fields map[fieldReadiness]int) bool {
	if value == nil {
		return false
	}
	switch typed := value.(type) {
	case ir.Read:
		return program.Locals[typed.Local].Placeholder != "" && ready != nil && ready[typed.Local]
	case ir.Property:
		if local, ok := readinessObject(typed.Object); ok {
			if slot, found := fields[fieldReadiness{local, typed.Name}]; found {
				return ready[slot]
			}
		}
		return false
	case ir.Box:
		return placeholderProven(typed.Value, program, ready, fields)
	case ir.MaybeOf:
		return typed.Value != nil
	case ir.Undefined, ir.Null:
		return false
	case ir.PlaceholderUse:
		return true // Its checked boundary produces T or stops.
	case ir.Conditional:
		return placeholderProven(typed.WhenTrue, program, ready, fields) &&
			placeholderProven(typed.WhenNot, program, ready, fields)
	case ir.Coalesce:
		return typed.Panic != nil || placeholderProven(typed.Fallback, program, ready, fields)
	default:
		// Every other expression is proven when its type can't be missing, tested below.
	}
	return !value.Type().IsMaybe() && value.Type() != ir.Union
}

// placeholderUseValue is use's value as the program reads it: the value itself where every road to it set the
// slot, or one that stops with the slot's message where one might not have.
//
// Mutates: program is the program being finished, whose PlaceholderChecks and Strings this adds the use's check
// and message to.
func placeholderUseValue(
	use ir.PlaceholderUse,
	program *ir.Program,
	ready []bool,
	fields map[fieldReadiness]int,
) ir.Expression {
	proven := placeholderProven(use.Value, program, ready, fields)
	status := "checked"
	if proven {
		status = "proven"
	}
	program.PlaceholderChecks = append(
		program.PlaceholderChecks,
		ir.PlaceholderCheck{Origin: use.Origin, Use: use.Use, Path: use.Path, Where: use.Where, Status: status},
	)
	armMessage := "placeholder '" + use.Origin + "' has the wrong present arm at " + use.Use + " via " + use.Path
	if use.CheckArm {
		program.PlaceholderChecks = append(program.PlaceholderChecks, ir.PlaceholderCheck{
			Origin: use.Origin,
			Use:    "present arm at " + use.Use,
			Path:   use.Path,
			Where:  use.Where,
			Status: "checked",
		})
	}
	presentValue := func(value ir.Expression) ir.Expression {
		if value.Type() == ir.Union && use.Of != ir.Union {
			return ir.Narrow{Value: value, To: use.Of, Checked: use.CheckArm, Message: armMessage}
		}
		return value
	}
	if proven {
		if use.Value.Type().IsMaybe() {
			return ir.Unwrap{Value: use.Value, Proven: true}
		}
		return presentValue(use.Value)
	}
	message := "placeholder '" + use.Origin + "' is unset at " + use.Use + " via " + use.Path
	index := len(program.Strings)
	program.Strings = append(program.Strings, message)
	return presentValue(
		ir.Coalesce{Value: use.Value, Panic: ir.StringConstant{Index: index}, Of: use.Value.Type().Present()},
	)
}

// Structural views preserve the source slot's optional storage but do not make
// the target's ordinary T fields legal destinations for an unset write.
func (lowering *lowering) placeholderReadOrigin(node *ast.Node) string {
	if origin := lowering.placeholderOrigin(node); origin != "" {
		return origin
	}
	return lowering.result.PlaceholderViews[lowering.placeholderKey(lowering.symbol(node))]
}
