package lower

import (
	"fmt"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// graphFlows works backwards from graph views to the allocations that can supply
// them. Local assignments and function results are joined across all paths; this
// is a may-flow proof, not an execution or a choice of one conditional branch.
// Negative IDs name allocation sites in this IR, independently of fresh checker
// identities. They select the existing allocation emission without runtime work.
// follow classifies every IR expression by graphFlowRules (graph_flow_classes.go), and a graph
// value through one the plan doesn't follow is NotYet at the site that demanded it, never a leak.
// collect takes every local-writing field by graphLocalWrites, and a demanded local some node writes
// with a value collect doesn't follow is NotYet at the local the same way (#hny64km). An argument
// passed to a function value whose targets are Unknown is followed too, quietly: it plans what it
// reaches and never stops (#41vb71c). One whose every type can't reach a graph type (mayReachGraph)
// holds no graph value and isn't followed (#x490w4a).
func (finder *cycleFinder) graphFlows() error {
	program := finder.lowering.result
	next := 0
	program.Main = graphStatementSites(program.Main, &next)
	for index := range program.Functions {
		program.Functions[index].Body = graphStatementSites(program.Functions[index].Body, &next)
	}
	// Every node holds one site id more now, which a run again of findCycles drops (findCyclesFromStart).
	finder.lowering.resultSitings++

	// Positive nodes are locals, then function results, then generator functions' yields.
	resultNode := func(function int) int { return len(program.Locals) + function + 1 }
	yieldNode := func(function int) int { return len(program.Locals) + len(program.Functions) + function + 1 }
	sources := map[int][]ir.Expression{}
	// unknownWriter is each local some node writes with a value collect doesn't follow
	// (graphUnknownWriters), by node: a demand of one stops rather than plans only its other writers.
	unknownWriter := map[int]string{}
	wanted := map[int]bool{}
	queue := []int{}
	demand := func(node int) {
		if !wanted[node] {
			wanted[node] = true
			queue = append(queue, node)
		}
	}
	// A quiet demand plans and never stops. It runs once every graph-typed demand has, so a node
	// already followed for its type isn't followed again.
	quietlyWanted := map[int]bool{}
	quietQueue := []int{}
	demandQuietly := func(node int) {
		if !wanted[node] && !quietlyWanted[node] {
			quietlyWanted[node] = true
			quietQueue = append(quietQueue, node)
		}
	}
	for local, proven := range finder.lowering.localTypes {
		if finder.graphType(proven) {
			demand(local + 1)
		}
	}
	for local, types := range finder.lowering.localAlso {
		for _, proven := range types {
			if finder.graphType(proven) {
				demand(local + 1)
			}
		}
	}
	// A graphDemand is what asked for a graph value: a positive node, or a write site's slot. A stop
	// is reported where it is.
	type graphDemand struct{ node, site int }
	type graphPending struct {
		expression ir.Expression
		at         graphDemand
	}
	pending := []graphPending{}
	// quietly is every argument passed to a function value whose targets are Unknown: no parameter it
	// reaches has it as a source, so it's demanded at the call (#41vb71c), unless it holds no graph
	// value. mayHold says whether an argument lowering numbered id can: it named no types for it, or one
	// of the types argumentTypes keeps for it can reach a graph type (#x490w4a).
	quietly := []ir.Expression{}
	judged := map[*checker.Type]bool{}
	mayHold := func(id int) bool {
		if id <= 0 || id > len(finder.lowering.argumentTypes) || len(finder.lowering.argumentTypes[id-1]) == 0 {
			return true
		}
		for _, proven := range finder.lowering.argumentTypes[id-1] {
			if finder.mayReachGraph(proven, judged) {
				return true
			}
		}
		return false
	}
	// Site retains the checker view of the actual slot being written. slotType is that slot's type,
	// or nil, and slot says whether it's a graph type.
	slotType := func(site int, name string, argument int) *checker.Type {
		if site <= 0 || site > len(finder.lowering.writeSites) {
			return nil
		}
		holder := finder.lowering.writeSites[site-1].holder
		if holder == nil {
			return nil
		}
		if name != "" {
			for _, field := range finder.fields(holder) {
				if finder.lowering.cycleFieldMatches(holder, field.Name(), name) {
					return finder.lowering.checker.GetTypeOfSymbol(field)
				}
			}
			return nil
		}
		arguments := finder.graphArguments(holder)
		if argument < len(arguments) {
			return arguments[argument]
		}
		return nil
	}
	slot := func(site int, name string, argument int) bool {
		return finder.graphType(slotType(site, name, argument))
	}
	// recordSlot is the value type of the record a write site writes into, or nil when its holder isn't
	// a record (#1vb0x5s).
	recordSlot := func(site int) *checker.Type {
		if site <= 0 || site > len(finder.lowering.writeSites) {
			return nil
		}
		return finder.lowering.recordElement(finder.lowering.writeSites[site-1].holder)
	}
	// A counted aggregate can have graph-typed fields/elements. Seed those
	// initializer slots individually, rather than promoting its whole payload.
	returns := map[int]*checker.Type{}
	for symbol, index := range finder.lowering.functions {
		signatures := finder.lowering.checker.GetSignaturesOfType(
			finder.lowering.checker.GetTypeOfSymbol(symbol),
			checker.SignatureKindCall,
		)
		if len(signatures) > 0 {
			returns[index] = finder.lowering.checker.GetReturnTypeOfSignature(signatures[0])
		}
	}
	for _, closure := range finder.lowering.closureRecords {
		signatures := finder.lowering.checker.GetSignaturesOfType(closure.proven, checker.SignatureKindCall)
		if len(signatures) > 0 {
			returns[closure.function] = finder.lowering.checker.GetReturnTypeOfSignature(signatures[0])
		}
	}
	var members func(ir.Expression, *checker.Type, graphDemand)
	members = func(expression ir.Expression, proven *checker.Type, at graphDemand) {
		if expression == nil || proven == nil || finder.weak(proven) {
			return
		}
		if finder.graphType(proven) {
			pending = append(pending, graphPending{expression, at})
		}
		switch value := expression.(type) {
		case ir.ObjectLiteral:
			for _, field := range finder.fields(proven) {
				for _, initializer := range value.Fields {
					if finder.lowering.cycleFieldMatches(proven, field.Name(), initializer.Name) {
						members(initializer.Value, finder.lowering.checker.GetTypeOfSymbol(field), at)
					}
				}
			}
		case ir.ArrayLiteral:
			arguments := finder.graphArguments(proven)
			if len(arguments) > 0 {
				for _, element := range value.Elements {
					members(element, arguments[0], at)
				}
			}
		case ir.MapNew:
			// A new Map's entries are written into it as it's made (#dnb0yhj, s1).
			arguments := finder.graphArguments(proven)
			if len(arguments) == 2 {
				for _, entry := range value.Entries {
					members(entry[0], arguments[0], at)
					members(entry[1], arguments[1], at)
				}
			}
		case ir.RecordLiteral:
			// A new record's entries are written into it as it's made, each by the value type of the record
			// it's held as, every record arm's of a union; its spread's values were planned where they were
			// stored (#1vb0x5s).
			for _, element := range finder.recordElements(proven) {
				for _, entry := range value.Entries {
					members(entry.Value, element, at)
				}
			}
		case ir.Conditional:
			members(value.WhenTrue, proven, at)
			members(value.WhenNot, proven, at)
		default:
			// Every other expression makes no literal whose members this seeds.
		}
	}
	collect := func(body []ir.Statement, function int) {
		walk(body, func(node any) bool {
			graphUnknownWriters(node, unknownWriter)
			switch node := node.(type) {
			case ir.Declare:
				members(node.Value, finder.lowering.localTypes[node.Local], graphDemand{node: node.Local + 1})
				sources[node.Local+1] = append(sources[node.Local+1], node.Value)
			case ir.Assign:
				members(node.Value, finder.lowering.localTypes[node.Local], graphDemand{node: node.Local + 1})
				sources[node.Local+1] = append(sources[node.Local+1], node.Value)
			case ir.Return:
				at := graphDemand{}
				if function >= 0 {
					at.node = resultNode(function)
					sources[at.node] = append(sources[at.node], node.Value)
				}
				members(node.Value, returns[function], at)
			case ir.Yield:
				// A generator's step is the value its body yields (GeneratorNext's rule).
				if function >= 0 {
					sources[yieldNode(function)] = append(sources[yieldNode(function)], node.Value)
				}
			case ir.Call:
				for _, target := range program.CallTargets(node) {
					if target < 0 || target >= len(program.Functions) {
						continue
					}
					for index, parameter := range program.Functions[target].Parameters {
						if index < len(node.Arguments) {
							sources[parameter+1] = append(sources[parameter+1], node.Arguments[index])
						}
					}
				}
			case ir.CallClosure:
				targets := program.ClosureTargets(node)
				if targets.Unknown {
					// A spread argument is its array, the operand followed here like any other, and its id is 0.
					for index, argument := range node.Arguments {
						if index >= len(node.ArgumentTypeIds) || mayHold(node.ArgumentTypeIds[index]) {
							quietly = append(quietly, argument)
						}
					}
					break
				}
				for _, target := range targets.Functions {
					for index, parameter := range program.Functions[target].Parameters {
						if index < len(node.Arguments) {
							sources[parameter+1] = append(sources[parameter+1], node.Arguments[index])
						}
					}
				}
			case ir.ArrayReduce:
				// The callback is handed Initial as its first accumulator and the array itself; its
				// elements were planned where they were stored.
				if program.ClosureTargets(node).Unknown {
					if mayHold(node.InitialTypeId) {
						quietly = append(quietly, node.Initial)
					}
					if mayHold(node.ArrayTypeId) {
						quietly = append(quietly, node.Array)
					}
				}
			// A slot write is seeded through members, as a declaration's value is, so a literal written
			// there seeds its own graph-typed parts too: new Map's entries among them (#dnb0yhj, s1).
			// A SetProperty or a SetIndex whose holder is a record writes its value into the record's table,
			// by the record's value type. Neither does today: a record's writes are RecordCall's and
			// RecordCoalesce's below, and the entries form's SetProperty{Record} is refused in a graph
			// program with its ObjectLiteral{Record} (graphAdoptionBoundary).
			case ir.SetProperty:
				proven := slotType(node.Site, node.Name, 0)
				if proven == nil {
					proven = recordSlot(node.Site)
				}
				members(node.Value, proven, graphDemand{site: node.Site})
			case ir.SetIndex:
				proven := slotType(node.Site, "", 0)
				if proven == nil {
					proven = recordSlot(node.Site)
				}
				members(node.Value, proven, graphDemand{site: node.Site})
			// A record's writes store into its table, the runtime taking what they store into a graph
			// record's region (runtime record.c's take_in): set's and defineHidden's value, Arguments[2],
			// and ??='s Value, each demanded at its write site by the record's value type, as a Map's value
			// is (#1vb0x5s). A record's delete stores nothing. Object.assign never takes a record target (it
			// stops, lowering_records.go's recordObjectCallArguments), and no other library call writes one.
			case ir.RecordCall:
				if (node.Method == "set" || node.Method == "defineHidden") && len(node.Arguments) == 3 {
					members(node.Arguments[2], recordSlot(node.Site), graphDemand{site: node.Site})
				}
			case ir.RecordCoalesce:
				members(node.Value, recordSlot(node.Site), graphDemand{site: node.Site})
			case ir.ArrayPush:
				members(node.Value, slotType(node.Site, "", 0), graphDemand{site: node.Site})
			// fill in place and splice's inserted items write into the array as a push does (#dnb0yhj,
			// s2 and s3). A new array's fill is the array, which follow enters when it's demanded.
			case ir.ArrayFill:
				if node.Array != nil {
					members(node.Value, slotType(node.Site, "", 0), graphDemand{site: node.Site})
				}
			case ir.ArraySplice:
				for _, item := range node.Items {
					members(item, slotType(node.Site, "", 0), graphDemand{site: node.Site})
				}
			// A for-of binding over an array literal is each of its elements, the binding's sources as
			// an assignment's value would be (#dnb0yhj, s5). Over anything else, an element was stored
			// by a write this seeds where it was made. A pattern's locals aren't sources here:
			// graphUnknownWriters takes them (graphLocalWrites).
			case ir.ForOf:
				if literal, isLiteral := node.Iterable.(ir.ArrayLiteral); isLiteral && node.Pattern == nil {
					sources[node.Local+1] = append(sources[node.Local+1], literal.Elements...)
				}
			case ir.MapSet:
				if slot(node.Site, "", 0) {
					pending = append(pending, graphPending{node.Key, graphDemand{site: node.Site}})
				}
				if slot(node.Site, "", 1) {
					pending = append(pending, graphPending{node.Value, graphDemand{site: node.Site}})
				}
			case ir.SetAdd:
				if slot(node.Site, "", 0) {
					pending = append(pending, graphPending{node.Value, graphDemand{site: node.Site}})
				}
			}
			return true
		})
	}
	collect(program.Main, -1)
	for index, function := range program.Functions {
		collect(function.Body, index)
	}
	// where is a demand's place in the source: the write, the local's declaration, or the function's.
	where := func(at graphDemand) string {
		if at.site > 0 {
			return finder.lowering.writeSiteWhere(at.site)
		}
		var node *ast.Node
		switch locals, functions := len(program.Locals), len(program.Functions); {
		case at.node > 0 && at.node <= locals:
			node = finder.lowering.localNodes[at.node-1]
		case at.node > locals && at.node <= locals+functions:
			node = finder.lowering.functionNodes[at.node-locals-1]
		case at.node > locals+functions && at.node <= locals+2*functions:
			node = finder.lowering.functionNodes[at.node-locals-functions-1]
		}
		if node == nil {
			return program.Source
		}
		return finder.lowering.program.Where(node)
	}
	// The stop reported is the least by place and words, so it doesn't hang on map order.
	var stopped *NotYet
	stop := func(at graphDemand, what string) {
		failure := &NotYet{Where: where(at), What: what}
		if stopped == nil ||
			failure.Where < stopped.Where ||
			failure.Where == stopped.Where && failure.What < stopped.What {
			stopped = failure
		}
	}
	var follow func(ir.Expression, graphDemand, bool)
	follow = func(expression ir.Expression, at graphDemand, quiet bool) {
		if expression == nil {
			return
		}
		step := graphFlowStepOf(expression, program)
		if step.stop && quiet {
			return
		}
		if step.stop {
			stop(at, fmt.Sprintf("a graph value through %T the plan doesn't follow", expression))
			return
		}
		if step.planned {
			program.GraphTypes[step.site] = true
		}
		ask := demand
		if quiet {
			ask = demandQuietly
		}
		for _, operand := range step.sources.operands {
			follow(operand, at, quiet)
		}
		for _, local := range step.sources.locals {
			ask(local + 1)
		}
		for _, function := range step.sources.results {
			ask(resultNode(function))
		}
		for _, function := range step.sources.yields {
			ask(yieldNode(function))
		}
	}
	for _, each := range pending {
		follow(each.expression, each.at, false)
	}
	for len(queue) > 0 {
		node := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		// A graph value may reach this local through a writer collect doesn't follow, so planning its
		// sources alone would leave that value unplanned. A quiet demand never stops, as follow's doesn't.
		if what, unknown := unknownWriter[node]; unknown {
			stop(graphDemand{node: node}, what)
		}
		for _, expression := range sources[node] {
			follow(expression, graphDemand{node: node}, false)
		}
	}
	for _, argument := range quietly {
		follow(argument, graphDemand{}, true)
	}
	for len(quietQueue) > 0 {
		node := quietQueue[len(quietQueue)-1]
		quietQueue = quietQueue[:len(quietQueue)-1]
		for _, expression := range sources[node] {
			follow(expression, graphDemand{node: node}, true)
		}
	}
	if stopped != nil {
		return stopped
	}
	return nil
}

// graphType is whether graphTypes selected a type, or a member of its union or intersection. A
// Weak<Target> holds nothing, so it's never one.
func (finder *cycleFinder) graphType(proven *checker.Type) bool {
	if proven == nil || finder.weak(proven) {
		return false
	}
	if finder.lowering.result.GraphTypes[int(proven.Id())] {
		return true
	}
	if proven.Flags()&(checker.TypeFlagsUnion|checker.TypeFlagsIntersection) != 0 {
		for _, member := range proven.Types() {
			if finder.graphType(member) {
				return true
			}
		}
	}
	return false
}

// mayReachGraph is whether a value of a type can reach a value of a graph type, by what the cycle
// finder says a type holds (reachLinks): its fields and a value it may really be (shapeCandidates), an
// array's, a tuple's, a Map's or a Set's type arguments, a record's values, and an index signature's
// values besides. It's false only for a type every part of which is a scalar (graphReachScalar), or a
// union or an intersection of such. Anything it can't see to the end of reaches one, failing closed:
// a nil type, any, unknown, a type parameter or another instantiable type, object, a symbol, a type
// over any or a type parameter (template), a function value, which holds what it captured, a Promise,
// which holds its reactions, a method an interface or a literal declares, which may be a closure, and
// a captured cell or an Apple class reached through one. A class's own methods are its prototype's,
// holding nothing of the instance, so its fields alone are its parts (cycle_finder.go's fields). judged keeps
// each answer: a type asked about, and every type a type that reaches none reached, since a part of it
// reaches none either (#x490w4a).
//
// Mutates: judged is the caller's memo of answers, kept across every type it asks about.
func (finder *cycleFinder) mayReachGraph(proven *checker.Type, judged map[*checker.Type]bool) bool {
	if proven == nil {
		return true
	}
	if reaches, known := judged[proven]; known {
		return reaches
	}
	visited := map[cycleNode]bool{}
	queue := []cycleNode{{proven: proven}}
	reaches := false
	for len(queue) != 0 && !reaches {
		node := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		if visited[node] {
			continue
		}
		visited[node] = true
		if node.proven == nil {
			// A captured cell or an Apple class holds what this doesn't judge.
			reaches = true
			break
		}
		if prior, known := judged[node.proven]; known {
			reaches = prior
			continue
		}
		flags := node.proven.Flags()
		switch {
		case finder.weak(node.proven):
			// A Weak holds nothing.
		case finder.graphType(node.proven):
			reaches = true
		case flags&(checker.TypeFlagsUnion|checker.TypeFlagsIntersection) != 0:
			for _, member := range node.proven.Types() {
				queue = append(queue, cycleNode{proven: member})
			}
		case flags&graphReachScalar != 0:
		case flags&checker.TypeFlagsObject == 0 ||
			finder.template(node.proven) ||
			finder.isFunction(node.proven) ||
			finder.lowering.isLibraryType(node.proven, "Promise"):
			reaches = true
		default:
			queue = append(queue, finder.reachLinks(node)...)
			for _, info := range finder.lowering.checker.GetIndexInfosOfType(node.proven) {
				queue = append(queue, cycleNode{proven: info.ValueType()})
			}
			if finder.lowering.isArrayType(node.proven) || checker.IsTupleType(node.proven) ||
				finder.lowering.isLibraryType(
					node.proven,
					"Map",
					"ReadonlyMap",
					"Set",
					"ReadonlySet",
					"MapIterator",
					"SetIterator",
				) || finder.lowering.recordElement(node.proven) != nil {
				continue
			}
			for _, property := range finder.lowering.checker.GetPropertiesOfType(node.proven) {
				if graphReachMethod(property) {
					reaches = true
					break
				}
				// An accessor's value is what reachLinks' fields leave out; a class method holds nothing.
				if property.Flags()&ast.SymbolFlagsMethod == 0 {
					queue = append(queue, cycleNode{proven: finder.lowering.checker.GetTypeOfSymbol(property)})
				}
			}
		}
	}
	judged[proven] = reaches
	if !reaches {
		for node := range visited {
			if node.proven != nil {
				judged[node.proven] = false
			}
		}
	}
	return reaches
}
