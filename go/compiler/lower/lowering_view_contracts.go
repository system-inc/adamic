package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
	"reflect"
)

// Family adapters build child descriptors through the shared lazy builder.
type viewContractBuilder func(*checker.Type) (ir.ViewContractId, error)
type viewContractHook func(*lowering, *ast.Node, *checker.Type, viewContractBuilder) (ir.ViewContractId, error)

// Reserved for the array adapter carried by compiler/views-v4.
// This base routes array descriptors through unionAggregateContract first.
var viewArrayContractHook viewContractHook

// Reserved attachment point for V4 standalone callable contracts.
// Current callable obligations are recorded lazily before strict construction.
var viewCallableContractHook viewContractHook

func (lowering *lowering) strictViewContract(node *ast.Node, target *checker.Type) (ir.ViewContractId, error) {
	if lowering.result.ViewContractTypes == nil {
		lowering.result.ViewContractTypes = map[int]ir.ViewContractId{}
	}
	if id := lowering.result.ViewContractTypes[int(target.Id())]; id != 0 {
		return id, nil
	}
	if target.Flags()&checker.TypeFlagsUndefined != 0 || lowering.phantomUndefined(target) {
		id := ir.ViewContractId(len(lowering.result.ViewContracts) + 1)
		lowering.result.ViewContracts = append(
			lowering.result.ViewContracts,
			ir.ViewContract{Kind: ir.ViewUndefined, Name: "undefined", Undefined: true, Of: ir.Object},
		)
		lowering.result.ViewContractTypes[int(target.Id())] = id
		return id, nil
	}
	if target.Flags()&checker.TypeFlagsNull != 0 {
		id := ir.ViewContractId(len(lowering.result.ViewContracts) + 1)
		lowering.result.ViewContracts = append(
			lowering.result.ViewContracts,
			ir.ViewContract{Kind: ir.ViewNull, Name: "null", Null: true, Of: ir.Object},
		)
		lowering.result.ViewContractTypes[int(target.Id())] = id
		return id, nil
	}
	if target.Flags()&checker.TypeFlagsNonPrimitive != 0 {
		id := ir.ViewContractId(len(lowering.result.ViewContracts) + 1)
		lowering.result.ViewContractTypes[int(target.Id())] = id
		lowering.result.ViewContracts = append(
			lowering.result.ViewContracts,
			ir.ViewContract{Kind: ir.ViewObject, Name: "object", Of: ir.Union},
		)
		return id, nil
	}
	build := func(child *checker.Type) (ir.ViewContractId, error) { return lowering.viewContract(node, child) }
	// Retain the strict adapter boundary for the array lane on compiler/views-v4.
	if target.Flags()&checker.TypeFlagsObject != 0 && (lowering.isArrayType(target) || checker.IsTupleType(target)) {
		if viewArrayContractHook == nil {
			return 0, lowering.notYet(node, "an array checked-view contract")
		}
		return viewArrayContractHook(lowering, node, target, build)
	}
	if lowering.callableViewContract(target) {
		if viewCallableContractHook == nil {
			return 0, &Refused{
				Where: lowering.program.Where(node),
				What:  "a checked view with a callable contract",
				Fix:   "prove the callable body rather than asserting its signature",
			}
		}
		return viewCallableContractHook(lowering, node, target, build)
	}

	represented := target
	if base := lowering.phantomBase(target); base != nil {
		represented = base
	}
	of, known := lowering.representation(represented)
	// representation() knows an object intersection only when every field is a scalar
	// (objectIntersection). A plain one is an object whatever its fields hold, so its contract takes
	// that from its members, each held as an object, and its fields from its refined properties.
	if !known && represented == target && lowering.plainObjectIntersection(target) {
		of, known = ir.Object, true
		for _, member := range target.Types() {
			if held, isKnown := lowering.representation(member); !isKnown || held != ir.Object {
				known = false
			}
		}
	}
	if !known {
		return 0, lowering.notYet(node, "checked-view representation for "+lowering.checker.TypeToString(target))
	}
	contract := ir.ViewContract{
		Undefined: lowering.includesUndefined(target),
		Name:      lowering.checker.TypeToString(target),
		Of:        of,
	}
	if isClassInstance(target) {
		if declaration := lowering.classNodeFor(target); declaration != nil {
			contract.Nominal = lowering.program.Where(declaration) + ":" + contract.Name
			contract.NominalBases = lowering.viewNominalBases(target, map[*checker.Type]bool{})
		}
	}
	if target.Flags()&checker.TypeFlagsUndefined != 0 || lowering.phantomUndefined(target) {
		contract.Kind = ir.ViewUndefined
	} else if interfaceScalar(represented) && of != ir.Union {
		contract.Kind = ir.ViewScalar
		contract.Allowed = lowering.viewContractLiterals(represented)
	} else {
		contract.Kind = ir.ViewObject
	}

	id := ir.ViewContractId(len(lowering.result.ViewContracts) + 1)
	lowering.result.ViewContracts = append(lowering.result.ViewContracts, contract)
	lowering.result.ViewContractTypes[int(target.Id())] = id

	if contract.Kind == ir.ViewObject || (contract.Kind == ir.ViewUnion && of == ir.Object) {
		for _, property := range lowering.checker.GetPropertiesOfType(target) {
			// A field whose contract can't be built is the field's own, unsupported, and its siblings keep
			// their checks (#rgrtt32). Only the object's own representation, judged above, is the whole type's.
			child, buildError := build(lowering.checker.GetTypeOfSymbol(property))
			if buildError != nil {
				var unbuiltFieldContractError error
				if child, unbuiltFieldContractError = lowering.unbuiltFieldContract(
					lowering.checker.GetTypeOfSymbol(property),
					buildError,
				); unbuiltFieldContractError != nil {
					return 0, unbuiltFieldContractError
				}
			}

			contract.Fields = append(contract.Fields, ir.ViewFieldContract{
				Name:     property.Name(),
				Contract: child,
				Optional: property.Flags()&ast.SymbolFlagsOptional != 0,
				Readonly: lowering.checker.IsReadonlySymbol(property),
			})
		}
	}

	lowering.result.ViewContracts[int(id)-1] = contract
	return id, nil
}

// viewStaticsAdmitted is whether a class constructor may stand for contract's object (#s03ndgw). A field
// Object's prototype names (toString, constructor and the rest, and the __proto__ family the library
// doesn't declare, objectPrototypeName) leaves it false. So does an optional field Function's interface
// names (call, apply, bind, name, length, prototype and the rest), asked of the checker by name with
// GetPropertyOfType, which finds Object's members too: a class that doesn't declare it reads Function's
// on Node, where an absent optional field would read undefined. A required one is admitted: the run time
// walk (view_unions_untagged.c's static_own_slot, readiness.go's adamicViewStaticField) finds it only as
// a data static a class on the chain wrote, and name, length and prototype only as the class's own, so
// Function's own never stands in for it. A field whose finished contract is missing, unknown or
// unsupported, an unsupported contract, one with no field, or a library without Function to ask leaves
// it false.
//
// An optional field named like a public static method any class in the program declares leaves it false
// too (staticMethodNames, #24kvb6k). Native's walk reads a static method's name as absent, since a class
// keeps its methods by index with no name, so the field would read undefined where Node reads the method
// (J-d31s28f). It's broader than Node's per-class read on purpose: an unrelated class's static method of
// that name stops the view too, so no run-time state is added and both backends stop alike. An accessor
// isn't named here: the walk refuses one on the class's chain, and lowering stops a getter a checked
// contract names.
func (lowering *lowering) viewStaticsAdmitted(contract ir.ViewContract) bool {
	function := lowering.checker.GetGlobalSymbol("Function", ast.SymbolFlagsInterface, nil)
	if function == nil || contract.Unsupported != "" || len(contract.Fields) == 0 {
		return false
	}
	functionType := lowering.checker.GetDeclaredTypeOfSymbol(function)
	for _, field := range contract.Fields {
		if field.Contract <= 0 || int(field.Contract) > len(lowering.result.ViewContracts) {
			return false
		}
		if held := lowering.result.ViewContracts[field.Contract-1]; held.Kind == ir.ViewUnknown ||
			held.Unsupported != "" {
			return false
		}
		if lowering.objectPrototypeName(field.Name) || field.Optional &&
			(lowering.staticMethodNames[field.Name] ||
				lowering.checker.GetPropertyOfType(functionType, field.Name) != nil) {
			return false
		}
	}
	return true
}

// finishViewStaticsAdmitted sets StaticsAdmitted on every contract once the table is finished, after
// lowering's last pass, so viewStaticsAdmitted reads each field's settled contract. Set inside a
// contract's own field loop, a field whose contract is a back edge to an ancestor still being built
// would read that ancestor's placeholder, and stay true once the ancestor was made Unknown or
// Unsupported. It's an object's (strictViewContract) or an object union's (buildUnionReadContract,
// which StaticsAdmittedReceiver reads for a write), never a fixed tuple's, whose positions no class
// constructor holds.
func (lowering *lowering) finishViewStaticsAdmitted() {
	for index, contract := range lowering.result.ViewContracts {
		object := contract.Kind == ir.ViewObject && !contract.FixedTuple
		union := contract.Kind == ir.ViewUnion && contract.Of == ir.Object
		lowering.result.ViewContracts[index].StaticsAdmitted = (object || union) &&
			lowering.viewStaticsAdmitted(contract)
	}
}

func (lowering *lowering) viewContractLiterals(target *checker.Type) []ir.ViewLiteral {
	// A whole numeric enum admits numbers outside its declared members, a one-member enum's included.
	if lowering.tagHoldsAnyNumber(target) {
		return nil
	}
	if target.Flags()&checker.TypeFlagsUnion != 0 {
		var allowed []ir.ViewLiteral
		for _, member := range target.Types() {
			if member.Flags()&checker.TypeFlagsUndefined != 0 {
				continue
			}
			values := lowering.viewContractLiterals(member)
			if len(values) == 0 {
				return nil
			}
			allowed = append(allowed, values...)
		}
		return allowed
	}
	flags := target.Flags()
	switch {
	case flags&checker.TypeFlagsStringLiteral != 0:
		value, ok := target.AsLiteralType().Value().(string)
		if ok {
			return []ir.ViewLiteral{{Of: ir.String, String: value}}
		}
	case flags&checker.TypeFlagsNumberLiteral != 0:
		value := reflect.ValueOf(target.AsLiteralType().Value())
		if value.Kind() == reflect.Float64 {
			return []ir.ViewLiteral{{Of: ir.Number, Number: value.Float()}}
		}
	case flags&checker.TypeFlagsBooleanLiteral != 0:
		return []ir.ViewLiteral{{Of: ir.Boolean, Boolean: lowering.checker.TypeToString(target) == "true"}}
	}
	return nil
}

// viewNominalBases names every class target extends, each as its declaration's place and its type.
//
// Mutates: seen is the walk's set of types already named, shared with every call it makes so a base reached
// two ways is named once.
func (lowering *lowering) viewNominalBases(target *checker.Type, seen map[*checker.Type]bool) []string {
	if seen[target] {
		return nil
	}
	seen[target] = true
	var names []string
	for _, base := range lowering.classBases(target) {
		if declaration := lowering.classNodeFor(base); declaration != nil {
			names = append(names, lowering.program.Where(declaration)+":"+lowering.checker.TypeToString(base))
			names = append(names, lowering.viewNominalBases(base, seen)...)
		}
	}
	return names
}
