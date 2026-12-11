# graphFlows' exhaustive follow: mutants (#y7wexf5)

Each mutant is one exact edit on this pass's commit, applied alone, then reverted. "Witness" is a test in
go/tests/oracle/graph_regions_test.go running a fixture in go/tests/oracle/testdata/graph_regions/ through
graphOracleWitness: Node agreement, the sanitized build, the JavaScript backend, the leak check, then the counted
build's balance. "Guard" is go/compiler/lower/graph_flow_classified_test.go.

## 1. ArraySort's arm made silent: toSorted's copy goes unplanned

File: go/compiler/lower/graph_flow_classes.go

Old:

```go
toSorted's copy is the ArraySlice inside", sources: graphFlowOperands(func(sort ir.ArraySort) []ir.Expression { return []ir.Expression{sort.Array} })},
```

New:

```go
toSorted's copy is the ArraySlice inside"},
```

Expected: TestGraphOracleGraphRegionsFlowToSorted leaks (the copy is counted, held by `a` and holding `b`, a cycle
through a counted array, as at main: Memory's 3 of 10 frees). The guard reds too: a wrapper that names no sources,
and TestGraphFlowSteps' "toSorted's sort enters its copy".

## 2. ArrayReverse's arm made silent: toReversed's copy goes unplanned

File: go/compiler/lower/graph_flow_classes.go

Old:

```go
toReversed's copy is the ArraySlice inside", sources: graphFlowOperands(func(reverse ir.ArrayReverse) []ir.Expression { return []ir.Expression{reverse.Array} })},
```

New:

```go
toReversed's copy is the ArraySlice inside"},
```

Expected: TestGraphOracleGraphRegionsFlowToReversed leaks (Memory's 2 of 9 at main). The guard reds as in 1.

## 3. Coalesce's arm made silent: groupBy's buckets go unplanned

File: go/compiler/lower/graph_flow_classes.go

Old:

```go
groupBy's bucket ?? [] plans the literal, never an existing bucket", sources: graphFlowOperands(func(coalesce ir.Coalesce) []ir.Expression {
		return []ir.Expression{coalesce.Value, coalesce.Fallback}
	})},
```

New:

```go
groupBy's bucket ?? [] plans the literal, never an existing bucket"},
```

Expected: TestGraphOracleGraphRegionsFlowGroupBy leaks (the bucket literal is counted, held by the planned map and
holding `b`; Memory's 5 of 15 at main). The guard reds as in 1, and on TestGraphFlowSteps' groupBy row.

## 4. The Coalesce join adopted: groupBy's bucket ?? [] planned as the join, not its arm

File: go/compiler/native/emitter_branches.go, the end of coalesce.

Old:

```go
	nativeEmitter.indent--
	nativeEmitter.line("}")
	if coalesce.Of.IsReference() {
		nativeEmitter.owned = append(nativeEmitter.owned, result)
	}
	return result
}
```

New:

```go
	nativeEmitter.indent--
	nativeEmitter.line("}")
	if coalesce.Of == ir.Array && len(nativeEmitter.program.GraphTypes) != 0 {
		nativeEmitter.line("%s = adamic_graph_adopt(%s, sizeof *%s);", result, result, result)
	}
	if coalesce.Of.IsReference() {
		nativeEmitter.owned = append(nativeEmitter.owned, result)
	}
	return result
}
```

Expected: TestGraphOracleGraphRegionsFlowGroupBy panics with "compiler bug: graph adoption needs a new allocation"
(runtime graph_regions.c:104) at the first element: the join is the literal its own plan already adopted, or an
existing bucket, a member, and adamic_graph_adopt takes neither. The mutant calls adamic_graph_adopt, the primitive
Memory named, on purpose: the emitter's own adoptGraph calls adamic_graph_adopt_owned, which returns a value that's
already a member unchanged (graph_regions.c:292), so adopting the join through it would pass silently whenever the
join holds a member. That's a runtime leniency, not a plan the guard can see; it's why the rule is that a wrapper is
never adopted, held by the class, not by the runtime.

## 5. RecordCall marked can't hold: Object.values' array goes unplanned

File: go/compiler/lower/graph_flow_classes.go

Old:

```go
	reflect.TypeFor[ir.RecordCall](): {class: graphFlowPlanned, why:
```

New:

```go
	reflect.TypeFor[ir.RecordCall](): {class: graphFlowCannotHold, why:
```

Expected: TestGraphOracleGraphRegionsFlowRecordValues leaks (the values array is counted, held by `a` and holding
`b`; Memory's 6 of 13 at main). The guard reds too: RecordCall carries GraphTypes and isn't planned, and a can't-hold
class names sources.

IteratorNext marked can't hold (its class is stops) has no witness that lowers to leak through: Memory's row 12
(a held IteratorResult<Node>) stops earlier, refused as an inherited library member read as an own field. Until that
stop lifts, the mutant shows only as TestGraphFlowSteps' "an iterator's result stops" going red.

## 6. The default arm made silent

File: go/compiler/lower/graph_flow_classes.go, graphFlowStepOf.

Old:

```go
		// The default arm: a type no rule names is a stop, never a silent return.
		return graphFlowStep{stop: true}
```

New:

```go
		// The default arm: a type no rule names is a stop, never a silent return.
		return graphFlowStep{}
```

Expected: TestGraphFlowFollowsEveryExpression reds: "an unclassified expression's step is {...}, want a stop".

## 7. A rule dropped: an IR type left unclassified

File: go/compiler/lower/graph_flow_classes.go. Delete the ArraySort line (the one mutant 1 edits).

Expected: TestGraphFlowFollowsEveryExpression reds: "ir.ArraySort isn't classified for graph flow", and
TestGraphOracleGraphRegionsFlowToSorted stops at lowering, "a graph value through ir.ArraySort the plan doesn't
follow yet", at sortedByName, whose result is demanded, rather than leaking.

## 8. The values or entries array retained before its adoption

File: go/compiler/native/emitter_records.go, the end of the values and entries case.

Old:

```go
		nativeEmitter.adoptGraph(result, "sizeof *"+result, graph)
```

New:

```go
		nativeEmitter.line("adamic_retain(%s);", result)
		nativeEmitter.adoptGraph(result, "sizeof *"+result, graph)
```

Expected: TestRecordGraphArraysAdoptedUnretained (go/compiler/native/record_graph_emission_test.go) reds, "the record
array ... is retained before it's adopted", for the values array (a record's entries stops in a graph program, so its
source makes no entries array; see 9). Run, the planned
witnesses would panic too: adoptGraph emits adamic_graph_adopt_owned (native graph_regions.go:12), which is lenient
only for a value that's already a member (graph_regions.c:292) and hands a fresh array to adamic_graph_adopt, which
refuses an allocation whose count isn't 1 (graph_regions.c:104). So TestGraphOracleGraphRegionsFlowRecordValues
fails with "compiler bug: graph adoption needs a new allocation" as well.

## 9. Entries pairs left counted

File: go/compiler/native/emitter_records.go, inside the entries walk.

Old:

```go
				nativeEmitter.adoptGraph(pair, fmt.Sprintf("adamic_object_allocation_size(%s)", pair), graph)
```

New: the line deleted.

Moot while a record's entries stops in a graph program, and it has no witness. The plan adopts each pair only
through the entries array, so a pair read out and stored alone stayed counted and leaked, freeing 7 of 16 (Memory's
e3 on #y7wexf5), and graphAdoptionBoundary stops a record's entries over elements a cycle could run through
(TestGraphOracleGraphRegionsRecordEntriesStop). Entries still lowers only over cycle-inert elements, whose array and
pairs no graph type selects, so no lowering program reaches the pair plan. #dps0kp6, Memory's road of planning pairs
by their tuple type, lifts the stop and gives this mutant its witness back: TestRecordGraphArraysAdoptedUnretained
red on "the entries array ...'s pairs aren't adopted as they're made", and flow_record_entries.a leaking.

## 10. An argument to a function value whose targets are Unknown left undemanded (#41vb71c)

File: go/compiler/lower/graph_flow.go, collect's CallClosure case.

Old:

```go
				if targets.Unknown {
					// A spread argument is its array, the operand followed here like any other, and its id is 0.
					for index, argument := range node.Arguments {
						if index >= len(node.ArgumentTypeIds) || mayHold(node.ArgumentTypeIds[index]) {
							quietly = append(quietly, argument)
						}
					}
					break
				}
```

New:

```go
				if targets.Unknown {
					break
				}
```

Expected: TestGraphOracleGraphRegionsFlowUnknownArgument (flow_unknown_argument.a, Memory's f3) leaks again, frees
5 of 14 as at main: the toSorted copy passed to `g` is never demanded, since `g`'s targets are Unknown and its
parameter has no Declare, and the callee's `a.kids.push(x)` holds the counted copy inside the cycle. The three
controls (flow_unknown_result.a, flow_unknown_reduce.a, flow_unknown_map.a) stay green: their copies are results,
planned at their Returns.

## 11. Every argument to a function value whose targets are Unknown taken to reach a graph type (#x490w4a)

File: go/compiler/lower/graph_flow.go, mayReachGraph.

Old:

```go
	if proven == nil {
		return true
	}
	if reaches, known := judged[proven]; known {
```

New:

```go
	return true
	if proven == nil {
		return true
	}
	if reaches, known := judged[proven]; known {
```

Expected: TestGraphFlowScalarArgumentsUnplanned reds on both of flow_unknown_scalar_arguments.a's allocations, the
fresh `{ depth, flags }` and `[i & 3, i & 5]` planned into a graph region as at main, which Performance measured 22%
slower on its tsc-shaped loop; TestMayReachGraph reds on every row that reaches none. The witness itself stays green:
planning more is retention, never a leak.

## 12. An argument judged by its own type alone (#x490w4a)

File: go/compiler/lower/graph_flow.go, argumentTypeID.

Old:

```go
	if slot := lowering.slotType(argument); slot != nil {
		keep(lowering.concrete(slot))
	}
```

New:

```go
	if slot := lowering.slotType(argument); slot != nil {
		_ = slot
	}
```

Expected: TestGraphFlowWiderParameterPlanned reds, its `{ n: undefined }` passed as a `Holder` whose `n` is a
`Node | undefined` left counted: its own type holds nothing, and the parameter's, through which the callee can write a
graph pointer into it, is no longer asked. Measured unplanned under this mutant by J-y8sw1eq's probe. The leak that
plan would let through, the literal written a graph pointer through a wider optional field and stored in the cycle,
can't be built today: lowering stops the write into the optional field (#avybwv1). TestGraphFlowUnknownArgumentSlotPlanned
stays green: its `[]` is a `never[]` that graphTypes relates to `Node[]` and selects a graph type itself.
