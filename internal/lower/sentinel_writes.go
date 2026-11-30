package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/internal/ir"
)

type sentinelSite struct {
	site, declaration *ast.Node
	view              *checker.Type
}

type sentinelObligation struct {
	site, declaration, leaf *ast.Node
	view                    *checker.Type
	refusal                 error
}

func (l *lowering) noteSentinel(obligation sentinelObligation) {
	key := sentinelSite{site: obligation.site, declaration: obligation.declaration, view: obligation.view}
	if l.sentinelSites[key] {
		return
	}
	if l.sentinelSites == nil {
		l.sentinelSites = map[sentinelSite]bool{}
	}
	l.sentinelSites[key] = true
	l.sentinelObligations = append(l.sentinelObligations, obligation)
}

func (l *lowering) sentinelDeclaration(leaf *ast.Node) *ast.Node {
	symbol := l.valueSymbol(leaf)
	if symbol == nil || len(symbol.Declarations) != 1 {
		return nil
	}
	declaration := symbol.Declarations[0]
	if declaration.Kind != ast.KindVariableDeclaration {
		return nil
	}
	list := declaration.Parent
	if list.Kind != ast.KindVariableDeclarationList || list.Flags&ast.NodeFlagsConst == 0 ||
		list.Parent.Kind != ast.KindVariableStatement || list.Parent.Parent.Kind != ast.KindSourceFile {
		return nil
	}
	initializer := declaration.Initializer()
	if initializer == nil {
		return nil
	}
	initializer = ast.SkipParentheses(initializer)
	for initializer.Kind == ast.KindAsExpression {
		proven := l.checker.GetTypeAtLocation(initializer)
		if !l.isArrayType(proven) || l.elementTypeOfArray(proven).Flags()&checker.TypeFlagsNever == 0 {
			return nil
		}
		initializer = ast.SkipParentheses(initializer.AsAsExpression().Expression)
	}
	if initializer.Kind != ast.KindArrayLiteralExpression || len(initializer.AsArrayLiteralExpression().Elements.Nodes) != 0 {
		return nil
	}
	return declaration
}

// sentinelWriteReceiver is the array a write node changes, and whether that receiver can't be told
// apart from an ordinary array, so the write counts as reaching anything. A typed array is left out: an
// ordinary array allocation never becomes a typed array's storage. Any other receiver an array write
// holds some other way fails closed. A property store counts only on an array receiver, its length.
func sentinelWriteReceiver(node any) (receiver ir.Expression, unknown bool) {
	switch write := node.(type) {
	case ir.ArrayPush:
		receiver = write.Array
	case ir.ArraySplice:
		receiver = write.Array
	case ir.ArraySort:
		receiver = write.Array
	case ir.ArrayReverse:
		receiver = write.Array
	case ir.ArrayFill:
		receiver = write.Array
	case ir.ArrayPop:
		receiver = write.Array
	case ir.SetIndex:
		receiver = write.Array
	case ir.SetProperty:
		if write.Object != nil && write.Object.Type() == ir.Array {
			return write.Object, false
		}
		return nil, false
	}
	switch {
	case receiver == nil, receiver.Type().IsTypedArray():
		return nil, false
	case receiver.Type() != ir.Array:
		return nil, true
	}
	return receiver, false
}

type sentinelWriteRefusal struct {
	original error
	reason   string
}

func (r *sentinelWriteRefusal) Error() string { return r.original.Error() }
func (r *sentinelWriteRefusal) Unwrap() error { return r.original }

// sentinelAwaitingReason is what an obligated site counts under wherever checkSentinelWrites can't judge it: in
// the latent census, whose units lower alone (stage3/census/latent/lower.go.txt's latentAwaitSentinel), and in a
// first link, whose trapped units are stubs that make no writes. There the site is neither clear nor refused until
// a whole-program run judges it (Adamic's ruling of Nov 30, #k8ed1f2).
const sentinelAwaitingReason = "awaiting the whole-program sentinel write check"

// sentinelStopSite is the obligation's site for stopWhere, as every judging pass's stop is placed: the node the
// original refusal was raised at, else the refusal's own where.
func sentinelStopSite(obligation sentinelObligation) stopSite {
	return stopSite{node: obligation.site, where: firstLinkStopSite(obligation.refusal), function: -1, statement: -1}
}

// sentinelWhere is the obligation's where, for the latent census's awaiting row (lower.go.txt).
func (l *lowering) sentinelWhere(obligation sentinelObligation) string {
	return l.stopWhere(sentinelStopSite(obligation))
}

// checkSentinelWrites keeps one premise: no write ever reaches the shared array's allocation, which is also
// what tsc's own `=== emptyArray` identity checks depend on. Writes are found by the allocation graph's reach,
// an unknown reach counted as a write. Three write roads can't lower on main today, each stopping at its own
// NotYet before any write (Language's s01 to s03 on #k8ed1f2): a destructuring target `[counts[0]] = ...`, a
// for-of head `for (counts[0] of ...)`, and `Object.assign(array, ...)`. Lifting any of them asks first whether
// this pass sees its write.
func (l *lowering) checkSentinelWrites() error {
	if len(l.sentinelObligations) == 0 {
		return nil
	}
	// A first link's trapped units are stubs, so a write they held is gone from the IR, and no verdict here
	// would be proof: each site is reported as awaiting, a row that traps no unit, and nothing is judged.
	if l.firstLinkTraps {
		awaiting := map[string]bool{}
		for _, obligation := range l.sentinelObligations {
			stop := &NotYet{Where: l.stopWhere(sentinelStopSite(obligation)), What: sentinelAwaitingReason}
			if awaiting[stop.Where] {
				continue
			}
			awaiting[stop.Where] = true
			l.firstLinkProgramStop("checkSentinelWrites", stop)
		}
		return nil
	}
	if assignAllocationSites(l.result) {
		l.resultSitings++
	}
	graph := l.flowGraph(l.result)
	writes := map[int]bool{}
	contents := map[int][]ir.Expression{}
	unknownWrite := false
	var escapes []ir.Expression
	collect := func(node any) bool {
		receiver, unknown := sentinelWriteReceiver(node)
		unknownWrite = unknownWrite || unknown
		if receiver != nil {
			reaches := graph.ReachingAllocations(receiver)
			unknownWrite = unknownWrite || reaches.Unknown
			for _, site := range reaches.Sites {
				writes[site] = true
				contents[site] = append(contents[site], sentinelArrayStoredValues(node)...)
			}
		}
		escapes = append(escapes, sentinelUntrackedArguments(l.result, node)...)
		return true
	}
	walk(l.result.Main, collect)
	for index, function := range l.result.Functions {
		if graph.running[index] {
			walk(function.Body, collect)
		}
	}
	// An export between modules of the same program stays inside the whole-program graph.
	for _, export := range l.result.Exports {
		if export.Function < 0 {
			escapes = append(escapes, ir.Read{Local: export.Local, Of: ir.Closure})
			continue
		}
		escapes = append(escapes, graph.sources[graph.resultNode(export.Function)]...)
	}
	escaped, unknownEscape := sentinelEscapes(graph, escapes, contents)
	for _, obligation := range l.sentinelObligations {
		local, ok := l.locals[l.symbol(obligation.declaration.Name())]
		reason := "sentinel initializer has no unique allocation"
		if ok && l.result.Locals[local].Global {
			reaches := graph.ReachingAllocations(ir.Read{Local: local, Of: ir.Array})
			if !reaches.Unknown && len(reaches.Sites) == 1 && sentinelEmptyAllocation(graph, reaches.Sites[0]) {
				site := reaches.Sites[0]
				switch {
				case writes[site]:
					reason = "array write reaches sentinel allocation"
				case unknownWrite:
					reason = "array write receiver is unknown"
				case escaped[site] || unknownEscape:
					reason = "array may leave the program"
				default:
					continue
				}
			}
		}
		return &sentinelWriteRefusal{original: obligation.refusal, reason: reason}
	}
	return nil
}

func sentinelEmptyAllocation(graph *allocationFlowGraph, site int) bool {
	literal, ok := graph.projectionIndex().arrays[site]
	return ok && len(literal.Elements) == 0
}

func sentinelArrayStoredValues(node any) []ir.Expression {
	switch write := node.(type) {
	case ir.ArrayPush:
		return []ir.Expression{write.Value}
	case ir.ArraySplice:
		return write.Items
	case ir.ArrayFill:
		return []ir.Expression{write.Value}
	case ir.SetIndex:
		return []ir.Expression{write.Value}
	}
	return nil
}

func sentinelEscapes(graph *allocationFlowGraph, roots []ir.Expression, contents map[int][]ir.Expression) (map[int]bool, bool) {
	escaped := map[int]bool{}
	if len(roots) == 0 {
		return escaped, false
	}
	// Allocation sites are negative. Give each modeled escaping closure its own positive site.
	graph.entry = func(value ir.Expression) int {
		switch closure := value.(type) {
		case ir.MakeClosure:
			return closure.Function + 1
		case ir.BoundClosure:
			return closure.Function + 1
		}
		return 0
	}
	defer func() {
		graph.entry = nil
		graph.projectionReads = nil
	}()
	graph.projectionReads = nil
	index := graph.projectionIndex()
	queue := append([]ir.Expression(nil), roots...)
	unknown := false
	for len(queue) > 0 {
		value := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		if value == nil || value.Type() != ir.Union && (!value.Type().IsReference() || value.Type() == ir.String || value.Type().IsTypedArray()) {
			continue
		}
		reaches := graph.ReachingAllocations(value)
		if reaches.Unknown && !(len(reaches.Reasons) == 1 && reaches.Reasons[0] == noReachingAllocation) {
			unknown = true
		}
		for _, site := range reaches.Sites {
			if escaped[site] {
				continue
			}
			escaped[site] = true
			if site > 0 {
				function := site - 1
				for _, local := range graph.program.Functions[function].Environment {
					queue = append(queue, ir.Read{Local: local, Of: graph.program.Locals[local].Type})
				}
				queue = append(queue, graph.sources[graph.resultNode(function)]...)
				continue
			}
			if literal, ok := index.records[site]; ok {
				for _, field := range literal.Fields {
					queue = append(queue, field.Value)
				}
				queue = append(queue, literal.Spread)
			}
			if literal, ok := index.arrays[site]; ok {
				queue = append(queue, literal.Elements...)
				for _, field := range literal.Metadata {
					queue = append(queue, field.Value)
				}
			}
			for _, values := range index.stores[site] {
				queue = append(queue, values...)
			}
			queue = append(queue, contents[site]...)
			for _, values := range index.opaqueSources {
				queue = append(queue, values...)
			}
		}
	}
	return escaped, unknown
}

func sentinelUntrackedArguments(program *ir.Program, node any) []ir.Expression {
	switch call := node.(type) {
	case ir.Call:
		targets := program.CallTargets(call)
		if len(targets) == 0 {
			return call.Arguments
		}
		for _, target := range targets {
			if program.Functions[target].Foreign != nil {
				return call.Arguments
			}
		}
	case ir.CallClosure:
		targets := program.ClosureTargets(call)
		if targets.Unknown {
			return append([]ir.Expression{call.Closure}, call.Arguments...)
		}
		for _, target := range targets.Functions {
			if program.Functions[target].Foreign != nil {
				return call.Arguments
			}
		}
	case ir.NodeFSFile:
		return call.Arguments
	case ir.NodeHostCall:
		return call.Arguments
	case ir.NodeBufferCall:
		return call.Arguments
	case ir.ProcessCall:
		return call.Arguments
	}
	return nil
}
