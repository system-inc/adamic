package lower

import (
	"errors"
	"os/exec"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
)

// Each mutant of the guarded-array certificate removes one of its conditions on #ytagqs5, or one part of road
// B's checked reads on #y533kt6, and the pin that holds it goes red. lowered marks a pin that stops a program,
// which under the mutant must lower outright ("got <nil>"), so its red is the condition's alone and not a stop
// some other road says, and words, when set, are what the pin must say in its red.
// Two conditions have no mutant, since no guard of the certificate's is the only one holding their rows
// (probe J-mh34cmy): condition 2's lying test stops at its own check, which predicateArguments and the
// checked forwarder hold (TestVisitNodesCertificateLyingTestStopsAtItsCheck), and condition 4's getter is
// stopped as well by refuseReachedContractGetters (TestVisitNodesCertificateGetterStops).
type visitNodesMutation struct {
	name, file, before, after, pin string
	rows                           []string
	lowered                        bool
	words                          string
}

var visitNodesMutations = []visitNodesMutation{
	// Condition 3: the guard read from any earlier statement of the block, not the one right before.
	{
		"Adjacent",
		"go/compiler/lower/lowering_overload_certificate_visit_nodes.go",
		"\treturn lowering.overloadGuardedLoop(implementation, guarded, test, statements[position-1], local)\n",
		"\tfor _, earlier := range statements[:position] {\n\t\tif lowering.overloadGuardedLoop(implementation, guarded, test, earlier, local) {\n\t\t\treturn true\n\t\t}\n\t}\n\treturn false\n",
		"TestVisitNodesCertificateLoopShape",
		[]string{"a_statement_between"},
		true,
		"",
	},
	// Condition 5: overloadCertificateSameHeld's NodeArray arm dropped, so a NodeArray is no collection it reads.
	{
		"Storage",
		"go/compiler/lower/lowering_overload_certificate_array.go",
		"\tif storedNodeArray || readNodeArray {\n",
		"\tif false && (storedNodeArray || readNodeArray) {\n",
		"TestVisitNodesCertificateStorage",
		nil,
		false,
		"",
	},
	// Condition 6: the undefined arm's return taken anywhere in its branch, not only first.
	{
		"FirstStatement",
		"go/compiler/lower/lowering_overload_certificate_visit_nodes.go",
		"len(block.Statements.Nodes) == 0 ||\n\t\t\tblock.Statements.Nodes[0] != statement {",
		"len(block.Statements.Nodes) == 0 {",
		"TestVisitNodesCertificateUndefinedArm",
		[]string{"a_statement_before_the_return"},
		true,
		"",
	},
	// #3cee4gb's refusal of a delayed mutator on a readonly receiver dropped, the certificate's condition 7
	// until road B.
	{
		"DelayedMutator",
		"go/compiler/lower/lowering_library_method_values.go",
		"\tif !delayedArrayLeavesReceiver[name] {\n",
		"\tif false && !delayedArrayLeavesReceiver[name] {\n",
		"TestVisitNodesCertificateDelayedMutatorStops",
		nil,
		true,
		"",
	},
	// Road B: the keyed check dropped from viewArrayElementCheck, so every handout reads raw.
	{
		"ReadHook",
		"go/compiler/lower/lowering_view_arrays.go",
		"\tif check, overloadGuardedElementCheckError := lowering.overloadGuardedElementCheck(\n\t\tnode,\n\t\tsource,\n\t); overloadGuardedElementCheckError != nil || check != nil {\n",
		"\tif check, overloadGuardedElementCheckError := lowering.overloadGuardedElementCheck(node, source); false && (overloadGuardedElementCheckError != nil || check != nil) {\n",
		"TestVisitNodesReadsCheckEveryHandout",
		[]string{
			"index",
			"at",
			"for-of",
			"forEach",
			"map",
			"filter",
			"find",
			"findIndex",
			"some",
			"every",
			"reduce",
			"values_in_a_for-of",
			"entries_in_a_for-of",
			"a_for-of_destructuring_an_object",
			"forEach_destructuring_its_parameter",
			"map_destructuring_its_parameter",
		},
		false,
		"",
	},
	// Road B: forEach's and the other visits' check dropped.
	{
		"VisitHandout",
		"go/compiler/lower/lowering_library_methods.go",
		"\tvisit.ElementCheck, viewArrayElementCheckError = lowering.viewArrayElementCheck(\n\t\tnode,\n\t\tast.SkipParentheses(node.AsCallExpression().Expression).AsPropertyAccessExpression().Expression,\n\t)\n",
		"\tvisit.ElementCheck, viewArrayElementCheckError = nil, nil\n",
		"TestVisitNodesReadsCheckEveryHandout",
		[]string{"forEach", "filter", "find", "findIndex", "some", "every", "forEach_destructuring_its_parameter"},
		false,
		"",
	},
	// Road B: the for-of's check dropped, for an identifier and for an object pattern alike, which main lowers on
	// the plain array road since 2485b9df (#rm22wzv).
	{
		"ForOfHandout",
		"go/compiler/lower/lowering_for_of.go",
		"\t\tlowered.ElementCheck, viewArrayElementCheckError = lowering.viewArrayElementCheck(node, iterated)\n",
		"\t\tlowered.ElementCheck, viewArrayElementCheckError = nil, nil\n",
		"TestVisitNodesReadsCheckEveryHandout",
		[]string{"for-of", "a_for-of_destructuring_an_object"},
		false,
		"",
	},
	// Road B, Language's must: the key's type parameter, any and unknown clause dropped, and firstOf's own T
	// goes unkeyed. TestVisitNodesReadsCheckAGenericReader stays green under it, since its read is lowered at
	// the instance's Identifier (J-j38fstr, probe J-rs8wcgq).
	{
		"GenericClause",
		"go/compiler/lower/lowering_overload_certificate_visit_nodes_reads.go",
		"\tif element.Flags()&(checker.TypeFlagsAny|checker.TypeFlagsUnknown) != 0 ||\n\t\tlowering.mentionsTypeParameter(element, map[*checker.Type]bool{}) {\n\t\treturn true\n\t}\n",
		"\tif false {\n\t\treturn true\n\t}\n",
		"TestVisitNodesReadsKeyATypeParameter",
		nil,
		false,
		"want firstOf's own T keyed by the key's type parameter clause, got it unkeyed",
	},
	// Road B: a claim whose TOut is a type parameter kept out of the key, so its call misses the key.
	{
		"KeyMiss",
		"go/compiler/lower/lowering_overload_certificate_visit_nodes_reads.go",
		"\t\treturn overloadGuardedReadClaim{base: base}, true\n",
		"\t\treturn overloadGuardedReadClaim{}, false\n",
		"TestVisitNodesReadsServeAGenericCall",
		nil,
		false,
		"",
	},
	// Road B: no claim served by its reads, so every call stops at the certificate.
	{
		"MembershipOnly",
		"go/compiler/lower/lowering_overload_certificate_visit_nodes_reads.go",
		"\tif !elementContractCheckable(lowering.result, id, map[ir.ViewContractId]bool{}) ||\n\t\t!overloadGuardedMembershipOnly(lowering.result, id, map[ir.ViewContractId]bool{}) {\n\t\treturn false, nil\n",
		"\tif id != 0 || true {\n\t\treturn false, nil\n",
		"TestVisitNodesCertificateLowers",
		nil,
		false,
		"",
	},
	// Road B: a claim the certificate can't name taken as named, so the intersection's call stops later, in
	// other words.
	{
		"Named",
		"go/compiler/lower/lowering_overload_certificate_visit_nodes.go",
		"\tif !named {\n",
		"\tif false && !named {\n",
		"TestVisitNodesReadsUnnamedClaimStops",
		nil,
		false,
		"",
	},
	// Road B: the escapes answer nothing, so a comparator, a Set and flatMap's callback take keyed elements
	// unread.
	{
		"Escape",
		"go/compiler/lower/lowering_overload_certificate_visit_nodes_reads.go",
		"\tif len(lowering.overloadGuardedReadKeyOf().claims) == 0 {\n\t\treturn nil\n\t}\n",
		"\tif true {\n\t\treturn nil\n\t}\n",
		"TestVisitNodesReadsEscapesStop",
		[]string{"a_comparator", "the_Set_constructor", "flatMap"},
		true,
		"",
	},
	// Road B: a union of arrays holding different element types stops whatever they are, as before J-7pmm509,
	// and the union with no keyed element stops.
	// Road B, Adamic's ruling: a keyed read whose contract isn't membership-only stops as before it, so the
	// whole-contract read's honest row stops.
	{
		"WholeContract",
		"go/compiler/lower/lowering_overload_certificate_visit_nodes_reads.go",
		"\t\tif accessor := lowering.overloadGuardedAccessor(id); accessor != \"\" {\n",
		"\t\tif accessor := lowering.overloadGuardedAccessor(id); true || accessor != \"\" {\n",
		"TestVisitNodesReadsCheckAWholeContract",
		[]string{"honest"},
		false,
		"",
	},
	// Road B, Adamic's getter condition: an accessor the contract's types declare passed over.
	{
		"GetterDeclared",
		"go/compiler/lower/lowering_overload_certificate_visit_nodes_reads.go",
		"\t\tif accessor := lowering.overloadGuardedAccessor(id); accessor != \"\" {\n",
		"\t\tif accessor := lowering.overloadGuardedAccessor(id); false && accessor != \"\" {\n",
		"TestVisitNodesReadsWholeContractGetterStops",
		[]string{"an_interface_getter"},
		true,
		"",
	},
	// Road B, Adamic's getter condition: a field named like an accessor in the program passed over. The getter
	// rows' object literal named text is held by refuseReachedContractGetters (class_accessors.go:286 at main
	// 8ba0d981) before road B is asked, and the class row by the union member contract V3 can't build, so this
	// mutant reds the label row alone, and GetterDeclared the interface row.
	{
		"GetterNamed",
		"go/compiler/lower/lowering_overload_certificate_visit_nodes_reads.go",
		"\t\tif name := overloadGuardedContractReads(\n\t\t\tlowering.result,\n\t\t\tread.contract,\n\t\t\towned,\n\t\t\tmap[ir.ViewContractId]bool{},\n\t\t); name != \"\" {\n",
		"\t\tif name := overloadGuardedContractReads(lowering.result, read.contract, owned, map[ir.ViewContractId]bool{}); false && name != \"\" {\n",
		"TestVisitNodesReadsWholeContractGetterStops",
		[]string{"an_object_literal_getter"},
		true,
		"",
	},
	// Road B: a union's members tsc reduced to never kept, so their field-less contracts stop the honest read.
	{
		"NeverMember",
		"go/compiler/lower/lowering_overload_certificate_visit_nodes_reads.go",
		"\t\t\tnever = never && reducedNeverIntersection(target)\n",
		"\t\t\tnever = false && reducedNeverIntersection(target)\n",
		"TestVisitNodesReadsDropNeverMembers",
		[]string{"honest"},
		false,
		"",
	},
	// Road B: a union member with no field taken as a match, so the read holding Blank lowers.
	{
		"FieldlessMatch",
		"go/compiler/lower/lowering_overload_certificate_visit_nodes_reads.go",
		"\t\tif fieldless := overloadGuardedFieldless(lowering.result, id, map[ir.ViewContractId]bool{}); fieldless != \"\" {\n",
		"\t\tif fieldless := overloadGuardedFieldless(lowering.result, id, map[ir.ViewContractId]bool{}); false && fieldless != \"\" {\n",
		"TestVisitNodesReadsFieldlessMemberStops",
		nil,
		true,
		"",
	},
	{
		"MixedUnkeyed",
		"go/compiler/lower/lowering_overload_certificate_visit_nodes_reads.go",
		"\t\t\treturn nil, false\n\t\t}\n\t}\n",
		"\t\t\treturn nil, true\n\t\t}\n\t}\n",
		"TestVisitNodesReadsMixedUnion",
		[]string{"no_keyed_element"},
		false,
		"",
	},
	// Road B: a union's keyed element passed over, so the union holding an Identifier[] reads it unchecked.
	{
		"MixedKeyed",
		"go/compiler/lower/lowering_overload_certificate_visit_nodes_reads.go",
		"\t\t\t\tif lowering.overloadGuardedKeyed(lowering.concrete(element)) {\n",
		"\t\t\t\tif false && lowering.overloadGuardedKeyed(lowering.concrete(element)) {\n",
		"TestVisitNodesReadsMixedUnion",
		[]string{"a_keyed_element"},
		true,
		"",
	},
}

// visitNodesMutantBinary builds the named mutant's test binary, a product.
func visitNodesMutantBinary(test *testing.T, name string) string {
	test.Helper()
	for _, visitNodesMutation := range visitNodesMutations {
		if visitNodesMutation.name == name {
			return build_cache.GoTestMutated(
				test,
				"",
				"visit-nodes-"+visitNodesMutation.name+".test",
				"./go/compiler/lower",
				nil,
				[]build_cache.Mutation{
					{File: visitNodesMutation.file, Before: visitNodesMutation.before, After: visitNodesMutation.after},
				},
			)
		}
	}
	test.Fatalf("no visit-nodes mutant %s", name)
	return ""
}
func TestProduct_VisitNodesAdjacentMutant(test *testing.T) {
	test.Parallel()
	visitNodesMutantBinary(test, "Adjacent")
}
func TestProduct_VisitNodesStorageMutant(test *testing.T) {
	test.Parallel()
	visitNodesMutantBinary(test, "Storage")
}
func TestProduct_VisitNodesFirstStatementMutant(test *testing.T) {
	test.Parallel()
	visitNodesMutantBinary(test, "FirstStatement")
}
func TestProduct_VisitNodesDelayedMutatorMutant(test *testing.T) {
	test.Parallel()
	visitNodesMutantBinary(test, "DelayedMutator")
}
func TestProduct_VisitNodesReadHookMutant(test *testing.T) {
	test.Parallel()
	visitNodesMutantBinary(test, "ReadHook")
}
func TestProduct_VisitNodesVisitHandoutMutant(test *testing.T) {
	test.Parallel()
	visitNodesMutantBinary(test, "VisitHandout")
}
func TestProduct_VisitNodesForOfHandoutMutant(test *testing.T) {
	test.Parallel()
	visitNodesMutantBinary(test, "ForOfHandout")
}
func TestProduct_VisitNodesGenericClauseMutant(test *testing.T) {
	test.Parallel()
	visitNodesMutantBinary(test, "GenericClause")
}
func TestProduct_VisitNodesKeyMissMutant(test *testing.T) {
	test.Parallel()
	visitNodesMutantBinary(test, "KeyMiss")
}
func TestProduct_VisitNodesMembershipOnlyMutant(test *testing.T) {
	test.Parallel()
	visitNodesMutantBinary(test, "MembershipOnly")
}
func TestProduct_VisitNodesEscapeMutant(test *testing.T) {
	test.Parallel()
	visitNodesMutantBinary(test, "Escape")
}
func TestProduct_VisitNodesNamedMutant(test *testing.T) {
	test.Parallel()
	visitNodesMutantBinary(test, "Named")
}
func TestProduct_VisitNodesMixedUnkeyedMutant(test *testing.T) {
	test.Parallel()
	visitNodesMutantBinary(test, "MixedUnkeyed")
}
func TestProduct_VisitNodesMixedKeyedMutant(test *testing.T) {
	test.Parallel()
	visitNodesMutantBinary(test, "MixedKeyed")
}
func TestProduct_VisitNodesWholeContractMutant(test *testing.T) {
	test.Parallel()
	visitNodesMutantBinary(test, "WholeContract")
}
func TestProduct_VisitNodesGetterDeclaredMutant(test *testing.T) {
	test.Parallel()
	visitNodesMutantBinary(test, "GetterDeclared")
}
func TestProduct_VisitNodesGetterNamedMutant(test *testing.T) {
	test.Parallel()
	visitNodesMutantBinary(test, "GetterNamed")
}
func TestProduct_VisitNodesNeverMemberMutant(test *testing.T) {
	test.Parallel()
	visitNodesMutantBinary(test, "NeverMember")
}
func TestProduct_VisitNodesFieldlessMatchMutant(test *testing.T) {
	test.Parallel()
	visitNodesMutantBinary(test, "FieldlessMatch")
}

func TestVisitNodesMutantsAreCaught(test *testing.T) {
	test.Parallel()
	for _, visitNodesMutation := range visitNodesMutations {
		test.Run(visitNodesMutation.name, func(test *testing.T) {
			test.Parallel()
			binary := visitNodesMutantBinary(test, visitNodesMutation.name)
			command := exec.CommandContext(
				test.Context(),
				binary,
				"-test.run",
				"^"+visitNodesMutation.pin+"$",
				"-test.count=1",
				"-test.v",
			)
			stdout, stderr, captureError := child_guard.Capture(test.Context(), command)
			var exit *exec.ExitError
			if !errors.As(captureError, &exit) || exit.ExitCode() != 1 {
				test.Fatalf(
					"%s mutant missed %s: %v\n%s\n%s",
					visitNodesMutation.name,
					visitNodesMutation.pin,
					captureError,
					stdout,
					stderr,
				)
			}
			for _, row := range visitNodesMutation.rows {
				if !strings.Contains(string(stdout), "--- FAIL: "+visitNodesMutation.pin+"/"+row+" ") {
					test.Fatalf(
						"%s mutant left %s/%s green:\n%s",
						visitNodesMutation.name,
						visitNodesMutation.pin,
						row,
						stdout,
					)
				}
			}
			if visitNodesMutation.lowered && !strings.Contains(string(stdout), "got <nil>") {
				test.Fatalf(
					"%s mutant turned %s red without lowering its program, so another road holds it:\n%s",
					visitNodesMutation.name,
					visitNodesMutation.pin,
					stdout,
				)
			}
			if visitNodesMutation.words != "" && !strings.Contains(string(stdout), visitNodesMutation.words) {
				test.Fatalf(
					"%s mutant turned %s red without its words %q, so another road holds it:\n%s",
					visitNodesMutation.name,
					visitNodesMutation.pin,
					visitNodesMutation.words,
					stdout,
				)
			}
			test.Logf("%s mutant caught by %s", visitNodesMutation.name, visitNodesMutation.pin)
		})
	}
}
