package lower

import (
	"fmt"
	"maps"
	"slices"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/internal/fresh"
)

func (lowering *lowering) scanFindCycles(modules []*ast.SourceFile) error {
	// Generated frame/Promise/reaction layouts are IR identities, never checker declarations.
	// Only their runtime-owned protocol edges are exempt. Source types, including a class
	// called adamic_async_frame, continue through slotsOf with no name-based escape hatch.
	if lowering.result.HasAsync() {
		for _, generated := range lowering.result.Generated {
			if !fresh.RuntimeBreaksCycles(generated) {
				return fmt.Errorf("lower: unaudited generated cycle identity")
			}
		}
	}
	finder := &scanCycleFinder{lowering: lowering, where: map[*checker.Type]*ast.Node{}}
	for _, module := range modules {
		var visit ast.Visitor
		visit = func(node *ast.Node) bool {
			if ast.IsPartOfTypeNode(node) {
				return false
			}
			finder.libraryIteratorMade(node)
			switch {
			case node.Kind == ast.KindObjectLiteralExpression:
				// A literal is what a value may really be, and nothing is written through its own
				// type: it's seen as the type it's written into, or kept in a variable whose type
				// is used where it's declared.
				finder.shape(lowering.checker.GetTypeAtLocation(node), node)
			case node.Kind == ast.KindArrayLiteralExpression ||
				node.Kind == ast.KindCallExpression ||
				node.Kind == ast.KindNewExpression:
				// A value just made, by a literal, a call or new, is written through only once it's
				// kept somewhere, and where it's kept has a type of its own, used there. Until then
				// it's what a value may really be.
				finder.made(lowering.checker.GetTypeAtLocation(node), node)
			case ast.IsIdentifier(node) ||
				node.Kind == ast.KindThisKeyword ||
				node.Kind == ast.KindPropertyAccessExpression ||
				node.Kind == ast.KindElementAccessExpression:
				// Where a value is named or reached, and so where a write can go through its type.
				if ast.IsIdentifier(node) && !ast.IsDeclarationName(node) && !ast.IsExpressionNode(node) {
					break
				}
				finder.use(lowering.checker.GetTypeAtLocation(node), node)
			}
			return node.ForEachChild(visit)
		}
		module.AsNode().ForEachChild(visit)
	}
	// Every instantiation lowering made, Box<Node> inside Maker<Node> included, which the source may
	// never write.
	for _, proven := range lowering.instantiated {
		finder.use(proven, lowering.classNodeFor(proven))
	}
	// Program membership changes ownership only after every ordinary graph check passes.
	if graphTypesError := finder.graphTypes(modules); graphTypesError != nil {
		return graphTypesError
	}
	// JSON admission is a post-check added after the frozen cycle algorithm. Use its
	// independently collected shapes and graph result without replacing that algorithm.
	json := &cycleFinder{lowering: lowering, shapes: finder.shapes, shaped: finder.shaped}
	if jsonReferenceReachError := json.jsonReferenceReach(); jsonReferenceReachError != nil {
		return jsonReferenceReachError
	}
	if resolveCountTypesError := lowering.resolveCountTypes(modules); resolveCountTypesError != nil {
		return resolveCountTypesError
	}
	if lowering.programDiscovery {
		lowering.programPlan = lowering.scanSelectProgramMembership(finder, modules)
	}
	return lowering.checkLazyViewReads()
}

func (lowering *lowering) scanSelectProgramMembership(
	finder *scanCycleFinder,
	modules []*ast.SourceFile,
) *programMembership {
	// Observe allocation and contextual identities even where all writes passed the
	// fresh proof and the ordinary graph-region pass had no seeds (e.g. Weak trees).
	for _, module := range modules {
		var visit ast.Visitor
		visit = func(node *ast.Node) bool {
			if ast.IsPartOfTypeNode(node) {
				return false
			}
			if ast.IsExpressionNode(node) {
				finder.use(finder.lowering.checker.GetTypeAtLocation(node), node)
				if contextual := finder.lowering.checker.GetContextualType(
					node,
					checker.ContextFlagsNone,
				); contextual != nil {
					finder.use(contextual, node)
				}
			}
			return node.ForEachChild(visit)
		}
		module.AsNode().ForEachChild(visit)
	}
	for _, closure := range finder.lowering.closureRecords {
		finder.use(closure.proven, closure.node)
	}
	candidates := slices.Collect(maps.Keys(lowering.programCandidates))
	slices.SortFunc(candidates, func(left, right *checker.Type) int { return int(left.Id()) - int(right.Id()) })
	for _, proven := range candidates {
		finder.use(proven, lowering.programCandidates[proven])
	}
	for _, local := range slices.Sorted(maps.Keys(lowering.localTypes)) {
		proven := lowering.localTypes[local]
		if proven != nil {
			finder.use(proven, lowering.localNodes[local])
		}
	}
	selected := finder.programRegionSelection()
	program := finder.lowering.result
	program.ProgramTypes = ir.SortedMap[int, bool]{}
	for node := range selected {
		if node.proven != nil && !finder.weak(node.proven) && !finder.lowering.isLibraryType(node.proven, "Promise") {
			program.ProgramTypes[finder.lowering.cycleTypeId(node.proven)] = true
		}
		if node.cell != 0 {
			program.Locals[node.cell-1].ProgramRegion = true
		}
	}
	for _, closure := range finder.lowering.closureRecords {
		program.Functions[closure.function].ProgramRegion = program.ProgramTypes[int(closure.proven.Id())]
	}
	// Capture environments are indivisible allocations; retaining an extra sibling
	// costs retention, while treating an interior cell as independently freeable is unsafe.
	for changed := true; changed; {
		changed = false
		for index := range program.Functions {
			function := &program.Functions[index]
			for _, local := range function.Environment {
				if program.Locals[local].ProgramRegion && !function.ProgramRegion {
					function.ProgramRegion = true
					changed = true
				}
			}
			if function.ProgramRegion {
				for _, local := range function.Environment {
					if !program.Locals[local].ProgramRegion {
						program.Locals[local].ProgramRegion = true
						changed = true
					}
				}
			}
			frame := false
			for _, local := range function.FrameEnvironment {
				frame = frame || program.Locals[local].ProgramRegion
			}
			if frame {
				for _, local := range function.FrameEnvironment {
					if !program.Locals[local].ProgramRegion {
						program.Locals[local].ProgramRegion = true
						changed = true
					}
				}
			}
		}
	}
	for _, instance := range finder.lowering.instances {
		for _, local := range instance.thisLocals {
			for _, proven := range append(
				[]*checker.Type{finder.lowering.localTypes[local]},
				finder.lowering.localAlso[local]...,
			) {
				if proven != nil && program.ProgramTypes[int(proven.Id())] {
					program.Classes[instance.class-1].ProgramRegion = true
				}
			}
		}
	}
	for symbol, instance := range finder.lowering.statics {
		if program.ProgramTypes[int(finder.lowering.checker.GetTypeOfSymbol(symbol).Id())] {
			program.Classes[instance.class-1].ProgramRegion = true
		}
	}
	// Cached canonical closures cannot be moved after publication. Keep the ordinary
	// graph plan until their entire component can adopt before caching (06c).
	for _, function := range program.Functions {
		if function.ProgramRegion && function.NestedParent > 0 {
			program.ProgramTypes = ir.SortedMap[int, bool]{}
			for index := range program.Locals {
				program.Locals[index].ProgramRegion = false
			}
			for index := range program.Functions {
				program.Functions[index].ProgramRegion = false
			}
			for index := range program.Classes {
				program.Classes[index].ProgramRegion = false
			}
			selected = map[cycleNode]bool{}
			break
		}
	}
	plan := &programMembership{
		types:      program.ProgramTypes,
		cells:      map[int]bool{},
		functions:  map[int]bool{},
		classes:    map[int]bool{},
		identities: programAllocationIdentities(program),
	}
	for node := range selected {
		if node.proven != nil && finder.lowering.isLibraryType(node.proven, "Promise") {
			plan.refusal = &Refused{
				Where: lowering.result.Source,
				What:  "a Promise whose payload reaches a Program member",
				Fix:   "remove the captured strong back-reference or use Weak (adamic/cycle-capable)",
			}
		}
	}
	if len(plan.types) != 0 && plan.refusal == nil {
		plan.refusal = finder.graphAdoptionBoundary()
	}

	for index, x := range program.Locals {
		plan.cells[index] = x.ProgramRegion
	}
	for index, x := range program.Functions {
		plan.functions[index] = x.ProgramRegion
	}
	for index, x := range program.Classes {
		plan.classes[index+1] = x.ProgramRegion
	}
	return plan
}
