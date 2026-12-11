package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
	"strconv"
)

// All members are interned before a union can supply a read certificate.
func buildUnionReadContract(
	lowering *lowering,
	node *ast.Node,
	target *checker.Type,
	build viewContractBuilder,
) (ir.ViewContractId, error) {
	if of, known := lowering.representation(target); known && of == ir.Closure {
		return lowering.prepareUntaggedCallableUnionRead(node, target)
	}
	lowering.prepareUntaggedStructuralRead(node, target, &untaggedStructuralWalk{seen: map[*checker.Type]bool{}})
	id, internMixedUnionViewContractError := internMixedUnionViewContract(lowering, node, target, build)
	if internMixedUnionViewContractError != nil {
		return 0, internMixedUnionViewContractError
	}
	contract := lowering.result.ViewContracts[id-1]
	contract.Undefined = lowering.includesUndefined(target)
	contract.Null = lowering.includesNull(target)
	for _, member := range contract.Members {
		child := lowering.result.ViewContracts[member-1]
		if child.Kind == ir.ViewArray && child.Unsupported != "" {
			contract.Unsupported = "array element contract: " + child.Name
		}
	}
	if mutableViewArrayContract(lowering.result, id, map[ir.ViewContractId]bool{}) {
		contract.Unsupported = "mutable array"
	}
	if contract.Of == ir.Object {
		for _, field := range lowering.checker.GetPropertiesOfType(target) {
			// As strictViewContract's field loop: a field whose contract can't be built is the field's own.
			child, buildError := build(lowering.checker.GetTypeOfSymbol(field))
			if buildError != nil {
				var unbuiltFieldContractError error
				if child, unbuiltFieldContractError = lowering.unbuiltFieldContract(
					lowering.checker.GetTypeOfSymbol(field),
					buildError,
				); unbuiltFieldContractError != nil {
					return 0, unbuiltFieldContractError
				}
			}
			contract.Fields = append(contract.Fields, ir.ViewFieldContract{
				Name:     field.Name(),
				Contract: child,
				Optional: field.Flags()&ast.SymbolFlagsOptional != 0,
				Readonly: lowering.checker.IsReadonlySymbol(field),
			})
		}
		lowering.result.ViewContracts[id-1] = contract
		if contract.Unsupported == "" && !lowering.supportsUntaggedRead(contract) {
			contract.Unsupported = "untagged object union"
		}
	}
	lowering.result.ViewContracts[id-1] = contract
	return id, nil
}

// Union members need an element/position graph even before array consumers
// land. No standalone array consumer or dictionary adapter is registered here.
func (lowering *lowering) unionAggregateContract(node *ast.Node, target *checker.Type) (ir.ViewContractId, error) {
	if id := lowering.result.ViewContractTypes[int(target.Id())]; id != 0 {
		return id, nil
	}
	id := ir.ViewContractId(len(lowering.result.ViewContracts) + 1)
	contract := ir.ViewContract{Name: lowering.checker.TypeToString(target)}
	lowering.result.ViewContractTypes[int(target.Id())] = id
	lowering.result.ViewContracts = append(lowering.result.ViewContracts, contract)
	if checker.IsTupleType(target) {
		contract.Kind = ir.ViewObject
		contract.Of = ir.Object
		contract.FixedTuple = true
		for position, element := range lowering.checker.GetTypeArguments(target) {
			child, viewContractError := lowering.viewContract(node, element)
			if viewContractError != nil {
				return 0, viewContractError
			}
			flags := target.TargetTupleType().ElementFlags()
			if flags[position] != checker.ElementFlagsRequired {
				return 0, lowering.notYet(node, "a variable tuple checked-view contract")
			}
			contract.Tuple = append(contract.Tuple, child)
			contract.Fields = append(contract.Fields, ir.ViewFieldContract{
				Name:     strconv.Itoa(position),
				Contract: child,
				Readonly: target.TargetTupleType().IsReadonly(),
			})
		}
	} else {
		contract.Kind = ir.ViewArray
		contract.ArrayReadonly = lowering.isLibraryType(target, "ReadonlyArray")
		contract.Unsupported = "array element contract"
		if !contract.ArrayReadonly {
			contract.Unsupported = "mutable array"
		}
		contract.Of = ir.Array
		element := lowering.viewArrayElementType(target)
		if element == nil {
			return 0, lowering.notYet(node, "an unavailable array union element")
		}
		// Every array a view holds is made here. One whose element the key's pre-pass didn't see
		// fails the key closed (viewElementKey).
		if key := lowering.elementKey; key != nil && !key.every && !key.viewed[element] {
			key.misses = append(key.misses, contract.Name)
		}
		child, viewContractError := lowering.viewContract(node, element)
		if viewContractError != nil {
			return 0, viewContractError
		}
		contract.Element = child
		if contract.ArrayReadonly && elementContractCheckable(lowering.result, child, map[ir.ViewContractId]bool{}) {
			contract.Unsupported = ""
		}
	}
	lowering.result.ViewContracts[id-1] = contract
	return id, nil
}

// Only registered, complete union reads bypass the pre-existing slot refusal.
// The backend must run that certificate before returning the read value.
func (lowering *lowering) unionReadCertificate(node *ast.Node, of ir.Type) bool {
	if of != ir.Union {
		return false
	}
	symbol := lowering.checker.GetSymbolAtLocation(node.Name())
	if symbol == nil {
		return false
	}
	id := lowering.result.ViewContractTypes[int(lowering.checker.GetTypeOfSymbol(symbol).Id())]
	if id <= 0 || int(id) > len(lowering.result.ViewContracts) {
		return false
	}
	contract := lowering.result.ViewContracts[id-1]
	return contract.Kind == ir.ViewUnion && contract.Unsupported == "" && len(contract.Members) != 0
}
