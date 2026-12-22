package lower

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// stopWhereNode is the why of a stop whose where is a node's: Program.Where of the node it met, which lies in the
// unit holding the node.
const stopWhereNode = "a node's where"

// stopWhereRecorded is the why of a stop whose where lowering recorded as it lowered the node: a checked view
// read's ViewWhere, or an IR use's or check's Where, each Program.Where of that node.
const stopWhereRecorded = "a node's where, recorded as lowering met the node"

// stopWherePosition is the why of a stop at a comment directive's position in a module's text, file:line:col as
// Program.Where writes a node's: a triple-slash reference, a suppression directive or a checking pragma, each in a
// comment, in no unit, as the refusal scan finds it, before any body lowers.
const stopWherePosition = "a comment directive's position, as Program.Where writes one: in no unit"

// stopWhereOrFile is the why of a function with a stop at a node's where, or at one lowering recorded, but at the
// file alone, or no site, where it kept no node: that stop is unplaced, so a first-link lowering records a Gap and
// the pass's judgment abandoned (TrapJudgmentsAbandoned) until the stop takes its where through stopWhere.
const stopWhereOrFile = "a node's where, but the file alone where lowering kept no node: a Gap there"

// stopWhereFile is the why of a function whose stops name the file alone: each is unplaced, so a first-link
// lowering records a Gap and the pass's judgment abandoned (TrapJudgmentsAbandoned) until the stop takes its
// where through stopWhere.
const stopWhereFile = "the file alone: a Gap"

// stopWhereProgram is the why of a stop that names the whole program, never a unit: the checker's relation budget
// spent, which countTypeTargets returns from findCycles (#wavembw). A first-link lowering never places it:
// firstLinkPass reads the budget spent before it takes the pass's stop, and abandons the pass on the budget's own row,
// so no Gap is made of it (TestCountTypeTargetsFirstLinkStopsAtTheSpentBudget).
const stopWhereProgram = "the whole program, the relation budget spent: firstLinkPass abandons on the budget before placing it"

// stopWhereAllowed is each function a judging pass reaches whose stops name their where without stopWhere, by file
// and name, with how many and why: every other stop it makes takes its where through stopWhere (#nxb3xh1).
var stopWhereAllowed = []struct {
	function string
	stops    int
	why      string
}{
	{"lowering_ambient.go ambientRefusal", 1, stopWhereNode},
	{"lowering_ambient.go referenceRefusal", 1, stopWherePosition},
	{"lowering_any_members.go refuseAnyMember", 1, stopWhereNode},
	{"lowering_arguments_length.go argumentsRefusal", 3, stopWhereNode},
	{"lowering_brand_mint.go brandMintRefusal", 1, stopWhereNode},
	{"lowering_callback_widening.go adaptArrayCallbackForType", 1, stopWhereNode},
	{"lowering_cast.go castRoadValue", 1, stopWhereNode},
	{"lowering_cast_kind_union.go kindUnionCast", 1, stopWhereNode},
	{"lowering.go checkedClassCast", 1, stopWhereNode},
	{"lowering.go intersectionViewTarget", 1, stopWhereNode},
	{"lowering_cast_stop.go castStop", 3, stopWhereNode},
	{"lowering_census_small.go censusOverload", 3, stopWhereNode},
	{"lowering_class.go construct", 1, stopWhereNode},
	{"lowering_class.go instantiate", 1, stopWhereNode},
	{"lowering_class.go useOfThis", 3, stopWhereNode},
	{"lowering_class_features.go objectKeys", 1, stopWhereNode},
	{"lowering_class_generic_calls.go nominalTypeArguments", 1, stopWhereNode},
	{"lowering_class_inheritance.go checkMemberOverrides", 1, stopWhereNode},
	{"lowering_class_inheritance.go classDestructuredView", 1, stopWhereNode},
	{"lowering_class_inheritance.go initializerReads", 2, stopWhereNode},
	{"lowering_class_inheritance.go nominalViewRefusal", 1, stopWhereNode},
	{"lowering_class_static.go staticClassDeclaration", 1, stopWhereNode},
	{"lowering_class_static.go staticInitializationReads", 4, stopWhereNode},
	{"lowering_collections.go destructuredField", 1, stopWhereNode},
	{"lowering_cycles.go findCycles", 2, stopWhereNode},
	{"cycle_finder.go slotsOf", 6, stopWhereNode},
	{"lowering_destructure_view.go refuseIncompatibleDestructuredView", 1, stopWhereNode},
	{"lowering_detached_own.go detachedOwnCall", 1, stopWhereNode},
	{"lowering_detached_own.go detachedOwnRefusal", 1, stopWhereNode},
	{"lowering.go notYet", 1, stopWhereNode},
	{"lowering_element_access_fields.go refuseViewElementReads", 1, stopWhereNode},
	{"lowering_entries_provenance.go enumerationDescriptors", 2, stopWhereNode},
	{"lowering_entries_records.go enumerationDescriptorRefusal", 2, stopWhereNode},
	{"lowering_enum_flags.go flagWriteRefusal", 1, stopWhereNode},
	{"lowering_enumeration_accessor_reach.go checkEnumerationReachViews", 1, stopWhereNode},
	{"lowering_enums.go enumFields", 2, stopWhereNode},
	{"lowering_enums.go enumObjectView", 1, stopWhereNode},
	{"lowering_enums.go enumRefusal", 5, stopWhereNode},
	{"lowering_enums.go enumSwitch", 2, stopWhereNode},
	{"lowering_expression.go unparenthesizedValue", 1, stopWhereNode},
	{"lowering_first_link_refusals.go firstLinkRefuse", 2, stopWherePosition},
	{"lowering_from.go arrayFrom", 1, stopWhereNode},
	{"lowering_function_expando.go functionExpandoRefusal", 1, stopWhereNode},
	{"lowering_function_rulings.go functionAnnotations", 1, stopWhereNode},
	{"lowering_function_rulings.go functionCallRefusal", 1, stopWhereNode},
	{"lowering_generic.go instantiateFunctionSignature", 2, stopWhereNode},
	{"lowering_generic.go refuseInstantiatedMutation", 1, stopWhereNode},
	{"lowering_generic_spread_copy_reads.go checkGenericSpreadCopyReads", 2, stopWhereOrFile},
	{"lowering_generic_void_reads.go refuseGenericVoidReads", 1, stopWhereNode},
	{"cycle_finder_graph_flow.go graphFlows", 1, stopWhereOrFile},
	{"cycle_finder.go judgeRecordSlots", 1, stopWhereFile},
	{"cycle_finder_graph_types.go graphAdoptionBoundary", 2, stopWhereOrFile},
	{"cycle_finder_graph_types.go graphTypes", 3, stopWhereNode},
	{"lowering_host_bindings.go hostBindingGlobalThisRefusal", 1, stopWhereNode},
	{"lowering_host_bindings.go hostBindingRefusal", 1, stopWhereNode},
	{"lowering_interface_cast.go interfaceCast", 1, stopWhereNode},
	{"lowering_interface_cast.go legacyView", 3, stopWhereNode},
	{"lowering_widening_sites.go literalSetterRefusal", 1, stopWhereNode},
	{"lowering_widening_slots.go refuseElementWidening", 1, stopWhereNode},
	{"lowering_widening_slots.go refuseFieldWidening", 2, stopWhereNode},
	{"lowering_widening_sites.go wideningRefusal", 4, stopWhereNode},
	{"lowering_iteration.go planIteration", 1, stopWhereNode},
	{"lowering_iteration_consume.go destructureIterator", 1, stopWhereNode},
	{"lowering_kept_check_downcast.go keptCheckDowncastRefusal", 1, stopWhereNode},
	{"lowering_known_gaps.go knownLoweringGap", 1, stopWhereNode},
	{"lowering_library_for_in.go forIn", 1, stopWhereNode},
	{"lowering_library_function_expressions.go closureExpression", 1, stopWhereNode},
	{"lowering_library_json_decode.go jsonDecodeSchema", 1, stopWhereNode},
	{"lowering_library_json_decode.go jsonSchemaType", 2, stopWhereNode},
	{"lowering_library_json_stringify.go jsonCall", 1, stopWhereNode},
	{"lowering_library_method_values.go delayedArrayWritesFit", 1, stopWhereNode},
	{"lowering_library_node_fs_file.go nodeFsFile", 1, stopWhereNode},
	{"lowering_library_object.go objectAssignCallableSourceRefusal", 2, stopWhereNode},
	{"lowering_library_object.go objectCallArguments", 1, stopWhereNode},
	{"lowering_library_spread.go librarySpreadRefusal", 1, stopWhereNode},
	{"lowering_locals.go variables", 2, stopWhereNode},
	{"cycle_finder_loose_slots.go looseCellWrite", 1, stopWhereFile},
	{"cycle_finder_loose_slots.go looseEntryStop", 2, stopWhereFile},
	{"lowering.go relationOverflowStop", 1, stopWhereProgram},
	{"lowering_merge_refusal.go classMergeRefusal", 1, stopWhereNode},
	{"lowering_moves.go moveRefused", 1, stopWhereNode},
	{"lowering_namespace_value.go namespaceValueMember", 1, stopWhereNode},
	{"lowering_namespaces.go namespaceRefusal", 2, stopWhereNode},
	{"lowering_never_refused.go neverExpression", 3, stopWhereNode},
	{"lowering_never_refused.go refuseAnyValue", 1, stopWhereNode},
	{"lowering_new_class_value.go newClassValue", 1, stopWhereNode},
	{"lowering_object.go arrayElementType", 1, stopWhereNode},
	{"lowering_library_methods.go arrayReduce", 1, stopWhereNode},
	{"lowering_library_methods.go arraySort", 1, stopWhereNode},
	{"lowering_library_methods.go arrayVisit", 2, stopWhereNode},
	{"lowering_object.go objectLiteral", 2, stopWhereNode},
	{"lowering_property.go property", 1, stopWhereNode},
	{"lowering_property.go propertyRead", 1, stopWhereNode},
	{"lowering_optional_widening.go optionalWideningRefusal", 1, stopWhereNode},
	{"lowering_overload_callback_use.go overloadCallbackUse", 1, stopWhereNode},
	{"lowering_overload_parse_tree_node.go overloadNodeTestCall", 1, stopWhereNode},
	{"lowering_overload_phantom_result.go overloadPhantomResult", 1, stopWhereNode},
	{"parallel_proof.go capture", 2, stopWhereNode},
	{"lowering_parallel.go checkParallelMap", 3, stopWhereNode},
	{"parallel_proof.go effect", 1, stopWhereNode},
	{"parallel_proof.go function", 2, stopWhereNode},
	{"lowering_phantom_array_presence.go phantomPresenceRefused", 1, stopWhereNode},
	{"lowering_phantom_brands.go phantomRefusal", 3, stopWhereNode},
	{"lowering_placeholder.go placeholderResetRefusal", 1, stopWhereNode},
	{"lowering_predicates.go predicateArgumentProof", 1, stopWhereNode},
	{"lowering_predicates.go predicateOptionalFieldRefusal", 1, stopWhereNode},
	{"predicate_flow_proof.go refused", 1, stopWhereNode},
	{"lowering_predicates_proof.go predicateFailure", 1, stopWhereOrFile},
	{"lowering_predicates_proof.go predicateTagDomainRefusal", 1, stopWhereNode},
	{"lowering_program_region.go programAllocation", 1, stopWhereFile},
	{"lowering_program_region.go selectProgramMembership", 1, stopWhereFile},
	{"lowering_promise_into_void.go refusePromiseDiscard", 1, stopWhereNode},
	{"lowering_promise_into_void.go refusePromiseIntoVoid", 1, stopWhereNode},
	{"lowering_prototype.go objectPrototypeCallArguments", 3, stopWhereNode},
	{"lowering_prototype.go prototypeRead", 2, stopWhereNode},
	{"lowering_proven_relations.go provenRelation", 1, stopWhereNode},
	{"lowering_records.go deleteRefusal", 1, stopWhereNode},
	{"lowering_records.go recordAccess", 1, stopWhereNode},
	{"lowering_records.go recordKey", 1, stopWhereNode},
	{"lowering_records.go recordLiteral", 2, stopWhereNode},
	{"lowering_records.go recordLiteralRead", 1, stopWhereNode},
	{"lowering_records_declared_delete.go recordDeclaredDeleteRefusal", 1, stopWhereNode},
	{"lowering_records_declared_keys.go declaredKeyBinding", 2, stopWhereNode},
	{"lowering_records_declared_keys.go declaredKeyRefusal", 2, stopWhereNode},
	{"lowering_records_declared_keys.go declaredKeyWrite", 1, stopWhereNode},
	{"lowering_records_divergence.go recordDivergenceRefusal", 4, stopWhereNode},
	{"lowering_refusals.go asyncGeneratorRefusal", 1, stopWhereNode},
	{"lowering_refusals.go methodValueStop", 1, stopWhereNode},
	{"lowering_refusals.go operatorRefusal", 1, stopWhereNode},
	{"lowering_refusals.go refuse", 2, stopWherePosition},
	{"lowering_refusals.go syntaxRefusal", 1, stopWhereNode},
	{"lowering_statements.go expressionStatement", 1, stopWhereNode},
	{"lowering_statements.go statement", 2, stopWhereNode},
	{"lowering_tsgo.go tsgo", 1, stopWhereNode},
	{"lowering_union_writes.go unionSlotWrite", 2, stopWhereNode},
	{"lowering_unset_let.go unsetLetRefusal", 1, stopWhereNode},
	{"lowering_unknown.go inProperty", 1, stopWhereNode},
	{"lowering_view_arrays.go checkViewArrays", 3, stopWhereOrFile},
	{"lowering_view_callable_producers.go callableProducerViewRefusal", 3, stopWhereRecorded},
	{"lowering_view_contracts.go strictViewContract", 1, stopWhereNode},
	{"lowering_view_lazy.go judgeCheckedViewReads", 8, stopWhereOrFile},
	{"lowering_view_lazy.go unemittableCheckedViewRead", 5, stopWhereRecorded},
	{"lowering_view_logical_writes.go checkViewLogicalWrites", 1, stopWhereOrFile},
	{"lowering_view_widened.go checkViewWidenedReads", 2, stopWhereRecorded},
	{"lowering_void_containers.go refuseVoidContainerRead", 1, stopWhereNode},
	{"lowering_void_discards.go voidDiscards", 1, stopWhereFile},
	{"lowering_void_reads.go refuseVoidRead", 1, stopWhereNode},
	{"lowering_void_widening.go refuseVoidWidening", 1, stopWhereNode},
	{"worker_environment_rules.go refused", 1, stopWhereNode},
	{"worker_environment_rules.go kvRefused", 1, stopWhereNode},
}

// A judging pass's stop names where it lies through stopWhere, which in a first-link lowering never names the file
// alone, so the lowering places it in a unit and traps that unit, where a stop naming only the file was a Gap that gave
// up the rest of the pass: checkAccessorSpreads and checkRangeUnionReads did on tsc (#nxb3xh1). The judging passes are
// what lower.go hands firstLinkPass with rewrites false, read from its AST, and a pass's reach is every function
// of the package it calls, or hands on as a value, transitively, by name alone, so a name two functions share
// brings both in. The test fails on a NotYet or a Refused made in that reach whose Where isn't a call of
// stopWhere, outside stopWhereAllowed, and on an allowance whose count no longer holds. By name alone, the
// cycle finder's template brings in lowering's, which lowers a template literal, so the reach is nearly the whole
// package, and the allowance holds body lowering's own stops, each at its node, beside the passes' stops that
// still name the file alone.
// Mutant: checkRangeUnionReads' Where put back to l.result.Source; this goes red.
func TestJudgingPassStopsNameTheirWhereThroughStopWhere(test *testing.T) {
	test.Parallel()
	entries, readDirectoryError := os.ReadDir(".")
	if readDirectoryError != nil {
		test.Fatal(readDirectoryError)
	}
	type declared struct {
		key  string
		file *ast.File
		body *ast.BlockStmt
	}
	files := token.NewFileSet()
	functions := map[string][]declared{}
	sources := map[string][]byte{}
	imports := map[*ast.File]map[string]bool{}
	var lowerFile *ast.File
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		source, readError := os.ReadFile(entry.Name())
		if readError != nil {
			test.Fatal(readError)
		}
		file, parseFileError := parser.ParseFile(files, entry.Name(), source, 0)
		if parseFileError != nil {
			test.Fatal(parseFileError)
		}
		sources[entry.Name()] = source
		if entry.Name() == "lower.go" {
			lowerFile = file
		}
		imports[file] = map[string]bool{}
		for _, spec := range file.Imports {
			path, unquoteError := strconv.Unquote(spec.Path.Value)
			if unquoteError != nil {
				test.Fatal(unquoteError)
			}
			name := path[strings.LastIndexByte(path, '/')+1:]
			if spec.Name != nil {
				name = spec.Name.Name
			}
			imports[file][name] = true
		}
		for _, declaration := range file.Decls {
			function, isFunction := declaration.(*ast.FuncDecl)
			if !isFunction || function.Body == nil {
				continue
			}
			functions[function.Name.Name] = append(
				functions[function.Name.Name],
				declared{key: entry.Name() + " " + function.Name.Name, file: file, body: function.Body},
			)
		}
	}
	if lowerFile == nil {
		test.Fatal("no lower.go to read the judging passes from")
	}
	// named is the name an expression gives a function of the package, by an identifier or a selector, or "" for
	// another package's.
	named := func(file *ast.File, expression ast.Expr) string {
		switch expression := expression.(type) {
		case *ast.Ident:
			return expression.Name
		case *ast.SelectorExpr:
			if qualifier, isIdent := expression.X.(*ast.Ident); isIdent && imports[file][qualifier.Name] {
				return ""
			}
			return expression.Sel.Name
		}
		return ""
	}
	reached := map[string]bool{}
	var queue []string
	reach := func(name string) {
		if _, declares := functions[name]; declares && !reached[name] {
			reached[name] = true
			queue = append(queue, name)
		}
	}
	calls := func(file *ast.File, node ast.Node) {
		ast.Inspect(node, func(node ast.Node) bool {
			if call, isCall := node.(*ast.CallExpr); isCall {
				reach(named(file, call.Fun))
				for _, argument := range call.Args {
					reach(named(file, argument))
				}
			}
			return true
		})
	}
	passes := map[string]bool{}
	ast.Inspect(lowerFile, func(node ast.Node) bool {
		call, isCall := node.(*ast.CallExpr)
		if !isCall || named(lowerFile, call.Fun) != "firstLinkPass" || len(call.Args) != 4 {
			return true
		}
		if rewrites, isIdent := call.Args[1].(*ast.Ident); !isIdent || rewrites.Name != "false" {
			return true
		}
		if name, isLiteral := call.Args[0].(*ast.BasicLit); isLiteral {
			passes[strings.Trim(name.Value, `"`)] = true
		}
		if run, isLiteral := call.Args[3].(*ast.FuncLit); isLiteral {
			calls(lowerFile, run.Body)
		} else {
			reach(named(lowerFile, call.Args[3]))
		}
		return true
	})
	for _, pass := range []string{"checkAccessorSpreads", "checkRangeUnionReads", "checkViewWidenedReads"} {
		if !passes[pass] || !reached[pass] {
			test.Fatalf(
				"%s isn't read as a judging pass from lower.go (passes %v), so the walk below proves nothing",
				pass,
				slices.Sorted(maps.Keys(passes)),
			)
		}
	}
	for len(queue) > 0 {
		name := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		for _, function := range functions[name] {
			calls(function.file, function.body)
		}
	}
	counted := map[string]int{}
	wheres := map[string][]string{}
	for name := range reached {
		for _, function := range functions[name] {
			ast.Inspect(function.body, func(node ast.Node) bool {
				literal, isLiteral := node.(*ast.CompositeLit)
				if !isLiteral {
					return true
				}
				if kind, isIdent := literal.Type.(*ast.Ident); !isIdent ||
					kind.Name != "NotYet" && kind.Name != "Refused" {
					return true
				}
				where := "no Where"
				for _, element := range literal.Elts {
					field, isField := element.(*ast.KeyValueExpr)
					if !isField {
						continue
					}
					if key, isKey := field.Key.(*ast.Ident); !isKey || key.Name != "Where" {
						continue
					}
					if call, isCall := field.Value.(*ast.CallExpr); isCall &&
						named(function.file, call.Fun) == "stopWhere" {
						return true
					}
					start, end := files.Position(field.Value.Pos()), files.Position(field.Value.End())
					where = string(sources[start.Filename][start.Offset:end.Offset])
				}
				counted[function.key]++
				wheres[function.key] = append(wheres[function.key], where)
				return true
			})
		}
	}
	allowed := map[string]int{}
	for _, allowance := range stopWhereAllowed {
		if _, twice := allowed[allowance.function]; twice || allowance.why == "" {
			test.Errorf("%s is allowed twice, or with no why", allowance.function)
		}
		allowed[allowance.function] = allowance.stops
	}
	var wrong []string
	keys := maps.Clone(allowed)
	maps.Copy(keys, counted)
	for _, key := range slices.Sorted(maps.Keys(keys)) {
		if counted[key] != allowed[key] {
			wrong = append(wrong, key+
				": "+
				strconv.Itoa(counted[key])+
				" stops whose Where isn't stopWhere's ("+
				strings.Join(wheres[key], "; ")+
				"), allowed "+
				strconv.Itoa(allowed[key]))
		}
	}
	if len(wrong) > 0 {
		test.Errorf(
			"a judging pass reaches stops whose Where isn't stopWhere's, which may place in no unit and leave the pass's judgment abandoned; give each its where through l.stopWhere (lowering_stop_where.go), or allow it in stopWhereAllowed with why:\n%s",
			strings.Join(wrong, "\n"),
		)
	}
}
