package lower

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
)

// A predicate parameter forwarded where the program takes a narrowing predicate (#jqf1drp, on the road
// Adamic.md#narrowing.predicate-as-value ruled for #vdt9f1q): tsc's getFirstJSDocTag takes `predicate: (tag: JSDocTag)
// => tag is T` and hands it to core.ts's find, whose narrowing overload's result believes every true answer while its
// implementation holds the callback as a plain boolean one, so nothing there checks the claim. The
// parameter proves nothing, since whatever its caller passed is behind it, so in .ts it's passed as a
// checked closure, built at the pass site: it calls the parameter's value and, when it answers true,
// checks the argument against the parameter's own claim before it hands true on, so a lie stops loudly
// there. Its body is checkedPredicateValueBody's, the forwarder's own. The false side is the walk's
// (predicate_false_flow.go), which the parameter's checked claim already turns on. In .a the argument stays
// refused (predicateArgumentProof). A proof that every function the closure can call checks or proves its
// claim (ClosureTargets) would erase the check; it's a later step, and nothing here assumes it's absent.

// predicateParameterArgument is the parameter declaration argument names, when argument is a predicate
// parameter read as a value: a plain parameter, neither optional, defaulted nor a rest, never assigned,
// written as a function type whose claim names one of its parameters and a type. nil otherwise. An optional
// one could hold undefined, which a closure made around it would hide.
func (lowering *lowering) predicateParameterArgument(argument *ast.Node) *ast.Node {
	if argument.Kind != ast.KindIdentifier {
		return nil
	}
	symbol := lowering.symbol(argument)
	if symbol == nil || len(symbol.Declarations()) != 1 || lowering.assignedSymbol(symbol) {
		return nil
	}
	parameter := symbol.Declarations()[0]
	if parameter.Kind != ast.KindParameter ||
		parameter.AsParameterDeclaration().QuestionToken != nil ||
		parameter.AsParameterDeclaration().DotDotDotToken != nil ||
		parameter.Initializer() != nil {
		return nil
	}
	written := parameter.Type()
	if written == nil ||
		written.Kind != ast.KindFunctionType ||
		written.Type() == nil ||
		written.Type().Kind != ast.KindTypePredicate {
		return nil
	}
	claim := written.Type().AsTypePredicateNode()
	if claim.AssertsModifier != nil ||
		claim.Type == nil ||
		claim.ParameterName == nil ||
		claim.ParameterName.Kind != ast.KindIdentifier {
		return nil
	}
	return parameter
}

// checkedPredicateParameterSite is whether parameter, a predicate parameter (predicateParameterArgument)
// passed for contract, is passed as its checked closure: its own claim is a checked claim in .ts
// (checkedFunctionTypeClaim), and contract is the program's, or lib's Array or ReadonlyArray filter's
// (libraryFilterContract). Any other library contract is called inside the library, and a forward to it
// keeps its refusal (Lower's must, lowering_predicates_function_type.go).
func (lowering *lowering) checkedPredicateParameterSite(contract, parameter *ast.Node) bool {
	file := ast.GetSourceFileOfNode(contract)
	return (!load.IsLibrary(file) && !load.IsPrelude(file) || libraryFilterContract(contract)) &&
		lowering.checkedFunctionTypeClaim(parameter.Type().Type())
}

// libraryFilterContract is whether contract is the claim on the predicate parameter of lib's Array or
// ReadonlyArray filter (#ea4d18v, tsc's getAllJSDocTags at utilitiesPublic.ts:1289). Lower's must keeps a
// library contract's argument proven because the library calls it where nothing checks the answer, and a
// checked closure is the one argument that checks its own: every true answer it hands filter has passed the
// parameter's claim at run time. And filter returns an array it makes, never the one it was handed, so its
// narrower result is no wider array seen narrower (Adamic.md#classes.delayed-library-methods governs that, and
// core.ts's own filter stays refused under it). Library find, every and the rest keep their refusal; each is its own
// ruling.
func libraryFilterContract(contract *ast.Node) bool {
	function := contract.Parent
	if function == nil || function.Kind != ast.KindFunctionType {
		return false
	}
	parameter := function.Parent
	if parameter == nil || parameter.Kind != ast.KindParameter {
		return false
	}
	method := parameter.Parent
	if method == nil ||
		method.Kind != ast.KindMethodSignature ||
		method.Name() == nil ||
		method.Name().Text() != "filter" {
		return false
	}
	declaration := method.Parent
	if declaration == nil ||
		declaration.Kind != ast.KindInterfaceDeclaration ||
		!load.IsLibrary(ast.GetSourceFileOfNode(declaration)) {
		return false
	}
	name := declaration.Name().Text()
	return name == "Array" || name == "ReadonlyArray"
}

// checkedPredicateParameterPassed is whether node, a name read as a value, is a predicate parameter passed
// as a call's argument where predicateArguments admits it as its checked closure: the call's parameter
// there claims a predicate that isn't checked at the calls through it (predicateContract,
// checkedFunctionTypeClaim), and checkedPredicateParameterSite holds. It reads predicateArguments' own
// contract, so lowering builds the closure exactly where the proof admitted the argument for one.
func (lowering *lowering) checkedPredicateParameterPassed(node *ast.Node) bool {
	parameter := lowering.predicateParameterArgument(node)
	if parameter == nil {
		return false
	}
	argument := node
	for argument.Parent != nil && argument.Parent.Kind == ast.KindParenthesizedExpression {
		argument = argument.Parent
	}
	call := argument.Parent
	// A slot a caller set (slotSet) is the argument's parameter, not the resolved signature's, so the
	// contract isn't read from the signature there, and the parameter isn't passed as a checked closure.
	if call == nil || call.Kind != ast.KindCallExpression || lowering.slotSet(argument) {
		return false
	}
	index := slices.Index(call.AsCallExpression().Arguments.Nodes, argument)
	if index < 0 {
		return false
	}
	signature := lowering.checker.GetResolvedSignature(call)
	if signature == nil || index >= len(signature.Parameters()) {
		return false
	}
	contract := predicateContract(signature.Parameters()[index])
	return contract != nil &&
		!lowering.checkedFunctionTypeClaim(contract) &&
		lowering.checkedPredicateParameterSite(contract, parameter)
}

// checkedPredicateParameterValue is value, node's read, as the argument it's passed as: the checked
// closure when node is a predicate parameter passed where checkedPredicateParameterPassed says, and value
// itself otherwise. The closure is made as bind makes a bound function (lowering_function_bind.go): a factory call
// at the pass site takes the parameter's value into a captured cell of its own, which the closure reads,
// so the cell takes part in the cycle proof, and the closure is recorded with the parameter's type, so
// every call through a function type it can stand for counts it among its targets. It takes the
// parameters the parameter's function type takes, calls the value with them, and checks the claimed one
// against the claim on a true answer, in the words "predicate parameter <name> passed at <site>". It's no
// call site, so PredicateChecks doesn't count it, as it doesn't count a forwarder.
func (lowering *lowering) checkedPredicateParameterValue(node *ast.Node, value ir.Expression) (ir.Expression, error) {
	if value.Type() != ir.Closure || !lowering.checkedPredicateParameterPassed(node) {
		return value, nil
	}
	proven := lowering.concrete(lowering.checker.GetTypeAtLocation(node))
	signatures := lowering.checker.GetSignaturesOfType(proven, checker.SignatureKindCall)
	if len(signatures) != 1 {
		return nil, lowering.notYet(
			node,
			"a predicate parameter passed as a checked closure without one call signature",
		)
	}
	claim := predicateOfSignature(lowering.checker, signatures[0])
	if claim == nil || claim.Kind() != checker.TypePredicateKindIdentifier || claim.Type() == nil {
		return nil, lowering.notYet(node, "a checked predicate without a reifiable target")
	}
	parameters := signatures[0].Parameters()
	index := int(claim.ParameterIndex())
	if index < 0 || index >= len(parameters) {
		return nil, lowering.notYet(node, "a checked predicate on a missing argument")
	}
	maker := len(lowering.result.Functions)
	lowering.result.Functions = append(
		lowering.result.Functions,
		ir.Function{Name: "checked_predicate_parameter_factory", Returns: ir.Closure},
	)
	wrapper := len(lowering.result.Functions)
	lowering.result.Functions = append(
		lowering.result.Functions,
		ir.Function{Name: "checked_predicate_parameter", Closure: true, Returns: ir.Boolean},
	)
	captured := len(lowering.result.Locals)
	lowering.result.Locals = append(
		lowering.result.Locals,
		ir.Local{Name: "checked_predicate", Type: ir.Closure, Function: maker, Captured: true},
	)
	lowering.noteLocal(captured, proven, node)
	function := lowering.result.Functions[wrapper]
	function.Source.Role = "checked_predicate_parameter"
	function.Environment = []int{captured}
	local := func(name string, of ir.Type) int {
		index := len(lowering.result.Locals)
		lowering.result.Locals = append(lowering.result.Locals, ir.Local{Name: name, Type: of, Function: wrapper})
		return index
	}
	arguments := []ir.Expression{}
	for _, parameter := range parameters {
		if len(parameter.Declarations()) > 0 &&
			parameter.Declarations()[0].Kind == ast.KindParameter &&
			parameter.Declarations()[0].AsParameterDeclaration().DotDotDotToken != nil {
			return nil, lowering.notYet(
				node,
				"a predicate parameter passed as a checked closure whose function type takes a rest",
			)
		}
		of, known := lowering.bindParameterType(parameter)
		if !known {
			return nil, lowering.notYet(
				node,
				"a predicate parameter passed as a checked closure taking a parameter without a value representation",
			)
		}
		taken := local("argument", of)
		function.Parameters = append(function.Parameters, taken)
		arguments = append(arguments, ir.Read{Local: taken, Of: of})
	}
	call := ir.CallClosure{
		Closure:      ir.Read{Local: captured, Of: ir.Closure},
		Arguments:    arguments,
		FunctionType: int(proven.Id()),
		Returns:      ir.Boolean,
	}
	source := lowering.checker.GetTypeOfSymbol(parameters[index])
	where := lowering.program.Where(node)
	sourceName, targetName := lowering.checker.TypeToString(source), lowering.checker.TypeToString(claim.Type())
	body, checkedPredicateValueBodyError := lowering.checkedPredicateValueBody(
		node,
		node,
		call,
		arguments[index],
		source,
		claim.Type(),
		false,
		local,
		func(
			branch string,
		) string {
			return fmt.Sprintf(
				"predicate parameter %s passed at %s, %s branch: source %s, target %s",
				node.Text(),
				where,
				branch,
				sourceName,
				targetName,
			)
		},
	)
	if checkedPredicateValueBodyError != nil {
		return nil, checkedPredicateValueBodyError
	}
	function.Body = body
	lowering.result.Functions[wrapper] = function
	lowering.closureRecords = append(
		lowering.closureRecords,
		closureRecord{proven: proven, function: wrapper, node: node},
	)
	if lowering.instance != nil {
		lowering.instance.templates = append(
			lowering.instance.templates,
			template{closure: wrapper, proven: lowering.checker.GetTypeAtLocation(node), isClosure: true},
		)
	}
	made, programAllocationError := lowering.programAllocation(node, ir.MakeClosure{Function: wrapper})
	if programAllocationError != nil {
		return nil, programAllocationError
	}
	lowering.result.Functions[maker].Parameters = []int{captured}
	lowering.result.Functions[maker].Body = []ir.Statement{ir.Return{Value: made}}
	if lowering.predicateParametersBuilt == nil {
		lowering.predicateParametersBuilt = map[*ast.Node]bool{}
	}
	lowering.predicateParametersBuilt[node] = true
	return ir.Call{Function: maker, Arguments: []ir.Expression{value}, Returns: ir.Closure}, nil
}

// checkCheckedPredicateParameters stops a predicate parameter's checked closure wherever a function it can
// call observes its argument count, collects a rest or declares more parameters than the closure passes:
// the closure passes on the arguments its function type names, which can be fewer than its caller passed
// (find passes an index the claim's type may not name), as checkBoundArguments stops a bound function. A
// value assignable to the type may declare more, `(shape: Shape, index?: number) => shape is Circle`,
// and Node hands it find's index where the closure would leave it undefined. Forwarding the whole
// argument list is the later fix. And every parameter predicateArgumentProof admitted for its closure
// that lowering lowered must have been passed as one, whatever road lowering took to the argument: one
// lowered another way would hand the program's narrowing predicate the parameter raw, so it stops there,
// the first in the source first. Only the lowered regions count (walkLoweredRegions): the contracts pass
// admits every call in every module, but a body lowering never lowers, such as an uncalled generic
// forwarder's, passes nothing at all, so stopping it would stop a program with no hazard in it. It runs
// once FunctionTypeTargets is known.
func (lowering *lowering) checkCheckedPredicateParameters(modules []*ast.SourceFile) error {
	unbuilt := []*ast.Node{}
	lowering.walkLoweredRegions(modules, func(node *ast.Node) {
		if lowering.firstLinkSkips(node) {
			return
		}
		if lowering.predicateParametersAdmitted[node] && !lowering.predicateParametersBuilt[node] {
			unbuilt = append(unbuilt, node)
		}
	})
	if len(unbuilt) > 0 {
		first := slices.MinFunc(unbuilt, func(left, right *ast.Node) int {
			return cmp.Or(strings.Compare(
				string(ast.GetSourceFileOfNode(left).FileName()),
				string(ast.GetSourceFileOfNode(right).FileName()),
			), cmp.Compare(left.Pos(), right.Pos()))
		})
		return lowering.notYet(
			first,
			"a predicate parameter admitted for its checked closure that lowering passed another way",
		)
	}
	for _, record := range lowering.closureRecords {
		if lowering.firstLinkSkips(record.node) {
			continue
		}
		function := lowering.result.Functions[record.function]
		if function.Source.Role != "checked_predicate_parameter" {
			continue
		}
		var found error
		walk(function.Body, func(node any) bool {
			if call, ok := node.(ir.CallClosure); ok {
				for _, target := range lowering.result.FunctionTypeTargets[call.FunctionType] {
					candidate := lowering.result.Functions[target]
					if candidate.ReadsArguments ||
						candidate.RestElement != 0 ||
						declaresBeyond(candidate, len(call.Arguments)) {
						found = lowering.notYet(
							record.node,
							"a predicate parameter passed as a checked closure, which may call a function that observes its argument count, collects rest arguments or declares more parameters than its type names",
						)
					}
				}
			}
			return found == nil
		})
		if found != nil {
			return found
		}
	}
	return nil
}
