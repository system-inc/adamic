package lower

import (
	"fmt"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/internal/fresh"
)

// findCycles refuses the first cycle-capable slot that isn't declared Weak and has a write that isn't
// proven not to close a cycle (lowering_fresh.go), or returns nil. A first-link lowering gathers every finding
// of the run instead (cycleFinder.stop), and each run of it starts from the state the first did
// (findCyclesFromStart).
func (lowering *lowering) findCycles(modules []*ast.SourceFile) error {
	if counter := findCyclesRuns.Load(); counter != nil {
		counter.Add(1)
	}
	lowering.findCyclesFromStart()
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
	finder := lowering.cycleDiscovery(modules)
	if lowering.firstLinkTraps {
		finder.gathered = &firstLinkFindings{}
	}
	if finder.deepest != nil {
		where := finder.deepestAt
		if where == nil && len(modules) > 0 {
			where = modules[0].AsNode()
		}
		// The walk stopped at the bound, so what it would have met past it is judged by a run again.
		if stop := lowering.notYet(
			where,
			"finding cycles through a type that instantiates itself deeper at each level ("+
				lowering.checker.TypeToString(finder.deepest)+
				")",
		); finder.stop(stop, true) {
			return stop
		}
	}
	// Program membership changes ownership only after every ordinary graph check passes.
	if graphTypesError := finder.graphTypes(modules); graphTypesError != nil {
		return graphTypesError
	}
	if jsonReferenceReachError := finder.jsonReferenceReach(); jsonReferenceReachError != nil {
		return jsonReferenceReachError
	}
	// A delegate is held by the Apple object it's handed to, a slot no declaration shows and no write
	// can be proven fresh into, since Apple keeps it past the call: one that can reach back to its
	// holder is a cycle.
	for _, hold := range lowering.delegateHolds {
		if lowering.firstLinkSkips(hold.node) {
			continue
		}
		if finder.reaches(hold.delegate, cycleNode{proven: hold.holder}) {
			holder := lowering.checker.TypeToString(hold.holder)
			refusal := &Refused{
				Where: lowering.program.Where(hold.node),
				What: lowering.checker.TypeToString(hold.delegate) +
					", handed to Apple as a delegate the " +
					holder +
					" holds from then on, which can reach back to that " +
					holder +
					": a cycle reference counting can't free",
				Fix: "hold the " +
					holder +
					" weakly where the delegate reaches it (Weak<" +
					holder +
					">, import type { Weak } from 'adamic:memory/Weak'), or keep the delegate apart from what it's the delegate of (adamic/cycle-capable)",
			}
			if finder.stop(refusal, false) {
				return refusal
			}
		}
	}
	for local, declared := range lowering.result.Locals {
		if !declared.Captured || declared.Global {
			continue
		}
		proven, node := lowering.localTypes[local], lowering.localNodes[local]
		if lowering.firstLinkSkips(node) {
			continue
		}
		if proven == nil || node == nil || finder.weak(proven) || !finder.appleObject(proven) {
			continue
		}
		if finder.reaches(proven, cycleNode{cell: local + 1}) && !lowering.closedFrameInput(local) {
			kind := ""
			if declared.Function >= 0 && lowering.result.Functions[declared.Function].Async {
				kind = "async frame capture cycle: "
			}
			fix := "remove the captured strong back-reference, use a module function declaration that captures nothing, or declare the variable Weak<...> and keep the function somewhere strong (adamic/cycle-capable)"
			if apple := finder.present(proven); finder.appleObject(proven) {
				// An Apple object a closure handed to Apple captures (a label an action sets): Apple may
				// hold the closure through what the object holds.
				fix = "capture it weakly, const " +
					declared.Name +
					"Held: Weak<" +
					apple +
					"> = " +
					declared.Name +
					" (import type { Weak } from 'adamic:memory/Weak'), and keep it somewhere strong, as its superview does a view; or keep it in a module-level constant, which nothing frees (adamic/cycle-capable)"
			}
			refusal := &Refused{
				Where: lowering.program.Where(node),
				What: kind +
					"'" +
					declared.Name +
					"', a variable a function value captures and can be reached from what it holds, so the function holds the variable and the variable holds the function: a cycle reference counting can't free",
				Fix: fix,
			}
			if finder.stop(refusal, false) {
				return refusal
			}
		}
	}
	// The tail runs in a gathered run too. resolveCountTypes reads nothing a trap changes, and writes only where
	// nothing is written yet, so a run again writes the same; checkLazyViewReads and the two Node ABIs judge the
	// IR, which a trap only takes code from, and each ends at its first finding, so a run again judges past it.
	// resolveCountTypes stops where the checker's relation budget is spent partway through its targets, which ends
	// the lowering, or in a first link is findCycles' stop past the spent budget (firstLinkPass) (#wavembw).
	if lowering.programDiscovery {
		if resolveCountTypesError := lowering.resolveCountTypes(modules); resolveCountTypesError != nil {
			return resolveCountTypesError
		}
		lowering.programPlan = lowering.selectProgramMembership(finder, modules)
		if checkLazyViewReadsError := lowering.checkLazyViewReads(); checkLazyViewReadsError != nil &&
			finder.stop(checkLazyViewReadsError, true) {
			return checkLazyViewReadsError
		}
		// The plan was made on a program whose findings aren't trapped yet, so a run again makes it on the program
		// with them trapped.
		if finder.gathered != nil && len(finder.gathered.stops) != 0 {
			finder.gathered.rerun = true
		}
		return finder.findings()
	}
	if resolveCountTypesError := lowering.resolveCountTypes(modules); resolveCountTypesError != nil {
		return resolveCountTypesError
	}
	if nodeProcessStorageAbiError := lowering.nodeProcessStorageAbi(
		modules,
	); nodeProcessStorageAbiError != nil && finder.stop(nodeProcessStorageAbiError, true) {
		return nodeProcessStorageAbiError
	}
	nodeFileSystemDirectoryClosureAbiError := lowering.nodeFileSystemDirectoryClosureAbi()
	if nodeFileSystemDirectoryClosureAbiError != nil && finder.stop(nodeFileSystemDirectoryClosureAbiError, true) {
		return nodeFileSystemDirectoryClosureAbiError
	}
	if checkLazyViewReadsError := lowering.checkLazyViewReads(); checkLazyViewReadsError != nil &&
		finder.stop(checkLazyViewReadsError, true) {
		return checkLazyViewReadsError
	}
	return finder.findings()
}

// cycleDiscovery is a finder that has met every type the program uses, by findCycles' walk of every module and
// every instantiation lowering made. shared_allocation_test.go builds one after lowering the same way, to hold
// the sweep's cuts to the checker.
func (lowering *lowering) cycleDiscovery(modules []*ast.SourceFile) *cycleFinder {
	finder := &cycleFinder{lowering: lowering, where: map[*checker.Type]*ast.Node{}}
	if len(modules) > 0 {
		finder.whereFallback = modules[0].AsNode()
	}
	for _, module := range modules {
		var visit ast.Visitor
		visit = func(node *ast.Node) bool {
			if ast.IsPartOfTypeNode(node) {
				return false
			}
			if lowering.firstLinkSkips(node) {
				return false
			}
			finder.libraryIteratorMade(node)
			finder.looseEntry(node)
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
	return finder
}
