package oracle

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/lower"
)

// spreadCopyReadStop is the words a read of weight from c13's spread copy stops with (spreadCopyRead).
const spreadCopyReadStop = "stage 0 can't lower a read of weight from { ...built }, a spread's copy of a Sized instance, whose weight is a getter on its prototype: a spread copies own properties only, so the copy has no weight though its type says it does yet"

// spreadPrototypeRefusal is the words a .a spread of built, held as Source, is refused with when class,
// which reaches it, holds member on its prototype as a kind declared on holder, while Source declares member
// a field (checkSpreadPrototypeMembers).
func spreadPrototypeRefusal(class, member, kind, holder string) string {
	return spreadPrototypeRefusalOf("built", heldAs("Source", member, "a field"), class, member, kind, holder)
}

// spreadPrototypeRefusalOf is the words a .a spread of source is refused with when the type its copy is held
// as claims member as claim says, after "a spread of <source>, ".
func spreadPrototypeRefusalOf(source, claim, class, member, kind, holder string) string {
	inherited := ""
	if holder != class {
		inherited = ", inherited from " + holder
	}
	return "Adamic 0.1 refuses a spread of " +
		source +
		", " +
		claim +
		", while class " +
		class +
		", which may reach it, holds " +
		member +
		" as a " +
		kind +
		" on its prototype" +
		inherited +
		": a spread copies own properties only, so the copy has no " +
		member +
		" though its type says it does; copy the fields you mean explicitly, or declare " +
		member +
		" a field of " +
		holder
}

// heldAs is the claim of a copy held as its literal's contextual type, held, declaring member in form.
func heldAs(held, member, form string) string {
	return "whose copy is held as " + held + ", which declares " + member + " " + form
}

// heldArm is the claim of a copy held as a union, held, whose arm declares member in form.
func heldArm(held, arm, member, form string) string {
	return "whose copy is held as " + held + ", whose arm " + arm + " declares " + member + " " + form
}

// ownClaim is the claim of a copy held as its literal's own type, declaring member in form.
func ownClaim(member, form string) string {
	return "whose copy's own type declares " + member + " " + form
}

// genericClaim is how a spread of a T types its copy: as what T stands for, every member of it claimed.
func genericClaim(class, member string) string {
	return "whose copy's own type is T, which stands for " + class + " here, so the copy is typed with " + member
}

// A spread copies own properties only, so a class instance's prototype getter isn't in the copy, while the
// checker types the copy with it when the source is seen as a type declaring it (#7mjgxkc). Main read the
// slot the copy doesn't have: c13b printed garbage natively where Node prints undefined (ASan silent), and
// c13c stopped on a compiler bug. By Compiler's ruling (B) each now stops at compile time at the read,
// naming the field, the spread and the class, in .ts. c13 reads it after an untagged predicate that skips
// weight, since its source declares it (ruling 11, #4cvdkk3): the predicate's own view takes weight into its
// contract, so a getter of that name reaching it stops first, as the tagged c13t does on main.
// written_after writes the getter's name after the spread, where a copy laid out on Sized's data shape had no slot
// for it (main stopped its read on the same compiler bug, then stopped the literal), so finishAccessors makes it a
// SpreadWith literal and the write lands as the copy's own key, as Node's does (#vjvcnnj's write half,
// spreadWritesPassedGetter): it lowers and agrees. written_after_fields holds the layout seam Compiler named: the
// copy is read by label and count after the write and passed with built to one describe that reads all three, while
// an honest literal lays weight at slot 0 where spread_with appends it at 2, after Sized's public fields, which keep
// the plain copy's slots (object_spread.c), so a read by a stale offset would be a wrong value or an ASan report.
// own_field (the class's weight an own data field) and method (a class's method, which the checker drops from the
// spread's type) lower and agree with Node.
//
// In .a the spread itself is refused, by Adamic's amendment of ruling 91 (#vjvcnnj), when its source's type
// declares as a field a member a class reaching it holds on its prototype: c13b_a's getter, setter_a's setter,
// method_field_a's method seen as a function-typed field, and base_getter_a's getter on a base class, named
// through the subclass that reaches the spread. method_field_a reads only label, since a read of weigh through
// the view stops first, at the read, as a class method through a view that erases its prototype origin.
// own_field_a (an own data field of the name) and
// undeclared_getter_a (a getter the source's type doesn't declare) lower and agree with Node.
//
// Diagnostics' review of head 2 (#vjvcnnj) found two fail-opens and an over-refusal, each a row here. A
// spread of a T types its copy as T, so every member of the class T stands for is claimed, a method and an
// accessor included: generic_method_call_a printed 20 natively where Node throws, generic_method_typeof_a
// said function where Node says undefined, and generic_setter_a stopped on the compiler bug; each is refused
// now, as is generic_getter_a, which stopped at the read. A union view's names are each member's, not only
// those every member has: union_setter_a stopped on the compiler bug and union_getter_a at the read, and
// both are refused. optional_setter_a's view is Source | undefined, whose copy the checker makes partial, so
// it claims no name present and this rule passes it; its read then stops at Lower's read of a copy whose source
// may hide a program class (#r8mazrh, generic_spread_copy_reads.go), which fails closed. over_refusal_a's only producer
// is Plain, whose fields are own, so a closed world holding Sized's getter no longer refuses it, and its read stops as
// at the base, since spreadCopyRead judges the copy by its type alone. literal_with_class_a's producer is
// an object literal whose getter is its own, which a spread copies, so the rule passes it and the read stops
// as c13b's does, while literal_accessor_a reads only label from such a copy and lowers and agrees.
//
// By Adamic's ruling (1) on #vjvcnnj every form a view declares a member in counts, since a spread copies
// only own enumerable data and every prototype member the copy's type still claims is a lie about the copy:
// method_signature_a's weigh(): number, called on the copy, panicked uncatchably on both backends where Node
// throws, and method_signature_label_a, which reads only label, is refused by the same rule; interface_getter_a's
// get weight() signature stopped at the read. Each is refused.
//
// By her ruling (1b) what is judged is the type the copy is held as: the literal's contextual type where the
// expression's type is that context (a declared slot, a parameter, a return), else its own type, and a
// generic or unresolved context falls back to the own type. tree_peek_a's copy has no context, so its own
// type claims peek and it's refused, as review/agree's fxspptb_aa17d3c_spread_method, whose copy is returned
// as Plain, lowers. generic_partial_a's return Partial<T> mentions T, so it falls back to the own type, T,
// which claims every member of Real. union_held_a is held as Plain | Tree, refused on its Tree arm. Language's
// s01 to s05 attack the premise (#vjvcnnj), each held to what it does: s01's typeof v.peek stops earlier, as
// a presence test of a method, so s01_call, the same satisfies with v.peek() called, is the pin that its
// satisfies keeps the literal's own type, which claims peek, and is refused; s02's overload reads peek only
// through in, which is refused on its own; s03 destructures a copy held as Plain and lowers and agrees; s04
// widens a Plain to a type with an optional peek, which no-optional-widening refuses; and s05's callback
// returns into map's U, which the checker has resolved by the callback's own return, a concrete type that
// claims peek, so it's refused through its contextual type rather than the fallback: an over-refusal that
// fails closed, held so a later relaxation sees it.
//
// Diagnostics' re-read of head 2 found the same gap one level up: a return or an arrow body is held as its
// contextual type only when the function's return is annotated or the function itself is held, since under
// `satisfies` the function keeps its own type, whose return is the literal's own. satisfies_return_setter_a's
// make() is typed as Source, which claims weight, and natively it ended on the compiler bug, so it's refused.
// An assignment's value is held both ways, whose rows are go/compiler/lower's TestSpreadContextHeldAnswersByThePlace,
// and Language's s06 is the program that reaches it: its copy is assigned to p, held as Plain, which claims no
// peek, and the assignment's value is v, held as the literal's own type, which claims peek, so it's refused on
// the own type judged beside the target's. Natively v.peek() panicked uncatchably where Node throws (#vzx1ase).
// Where the assignment's value goes on to escape, through ||, an array element or an arrow's body (Language's
// attack on -16), the older rule in assignment_values.go holds it first: the value whose target writes Plain
// can't be read as the copy's own type. m7_a pins that rule's stop with tag mutable, so nothing else holds it.
// A name the literal writes after its spread is still judged: override_field_setter_a writes weight after a
// spread of a Sized, whose weight is a setter on its prototype, and past #k7g6f9h's spread_with lowering it
// still ends natively on the compiler bug where Node prints t number 5, so it stays refused until it lowers.
// Head 3 (#vjvcnnj, Compiler's acceptance with three holds) makes the .ts reads Node answers honestly lower:
// a read of a name some spread may pass over as a program class's accessor, where acceptsUndefined says the
// read is observed as it is, is read by name (spreadAccessorRead, go/compiler/lower/lowering_spread_accessor_reads.go).
// read_typeof, read_undefined, read_nullish and read_template are typeof, === undefined, the left of ?? and
// a template span over the copy, and read_setter_typeof the setter-only name under typeof; each lowers and
// agrees. read_both reads weight in one function called with a real Sized and with its copy, so a stop would
// meet that read and it's read by name, answering the getter's 20 for the one and undefined for the other (the
// getter branch dropped reds it). read_real reads a real Sized alone, which no stop meets, so it keeps main's
// read and answers 20 as on main, and read_flag a boolean getter's true beside its copy's undefined.
// read_literal reads a plain literal's own weight beside the copy's: only a read a stop would meet is read by name, so
// the literal's keeps main's read (TestSpreadAccessorReadKeepsMainsRead holds which road each takes). A string's
// undefined is a null string, which a consumer keyed on the checker's string reads as present, so read_title's string
// read stays stopped. String's argument doesn't reach acceptsUndefined, its contextual type being any, so
// read_string_argument, c13b and c13c still stop. Every read a consumer relies on as present stops as on main:
// read_parameter, read_local, read_plus, read_less, read_destructure and read_return at spreadCopyRead, read_narrowed's
// second read, after its typeof check (hold 3), there too, and read_setter_plain at the read of a copy whose source may
// hide a program class (#r8mazrh). read_map_size holds hold 2: a library instance seen through a type declaring its
// getter stops before any spread, so the name set holds only the program's classes' accessors. A getter a derived class
// inherits is read by name as its own is (probe J-dntx20r): read_inherited_typeof reads a copy of a Sized whose weight
// is Base's getter, and read_inherited_both reads it in one function called with a real Sized and with its copy, so the
// read by name runs the inherited getter for the one, 20, and answers undefined for the other; read_inherited_override
// adds a Base whose getter Sized overrides, 20 for the Base and 30 for the Sized. read_judged_getter is a swapped
// read the program-wide getter judgment stops (checkDynamicKeyedGetters, since Counter's total loops), and the
// stop names the read, its receiver as written and why it's read by name.
// Mutants: spreadCopyRead answering nil lowers c13b again (go/compiler/lower/spread_copy_reads.mutants.md),
// finishAccessors' routing of written_after dropped or widened reds the rows spread_prototype.mutants.md names, the
// .a refusal answering nil lowers the refused .a rows, the type parameter's arm answering false lowers the
// generic rows, the union walk dropped lowers the union rows, prototypeFree answering false refuses
// over_refusal_a, the accessor literal's clause dropped refuses literal_with_class_a and literal_accessor_a,
// the signature forms dropped lowers the rows whose claim is a method or getter signature, the contextual type
// judged even when generic lowers generic_partial_a, the satisfies target judged lowers s01_call_a and
// satisfies_return_setter_a, spreadReturnHeld answering held for any function lowers satisfies_return_setter_a, and
// alsoOwn always false lowers s06_a
// (go/compiler/lower/spread_prototype_members.mutants.md).
func TestSpreadPrototypeField(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, node, stop, refused string }{
		{
			"c13.ts",
			"number\ntarget undefined undefined\n",
			"c13.ts:14:5: stage 0 can't lower a getter in a checked field contract yet",
			"",
		},
		{"c13b.ts", "number\nundefined undefined\n", spreadCopyReadStop, ""},
		{"c13c.ts", "undefined undefined\n", spreadCopyReadStop, ""},
		{"c13b_a.a", "number\nundefined undefined\n", "", spreadPrototypeRefusal("Sized", "weight", "getter", "Sized")},
		{"own_field.ts", "number\nnumber 20\n", "", ""},
		{"written_after.ts", "number\nnumber 21\n", "", ""},
		{"written_after_fields.ts", "t 3\nt 3 21\nt 3 20\nh 1 2\n", "", ""},
		{"method.ts", "t\n", "", ""},
		{"setter_a.a", "undefined undefined\n", "", spreadPrototypeRefusal("Sized", "weight", "setter", "Sized")},
		{"method_field_a.a", "t\n", "", spreadPrototypeRefusalOf(
			"built",
			heldAs("Weighs", "weigh", "a field"),
			"Scale",
			"weigh",
			"method",
			"Scale",
		)},
		{"base_getter_a.a", "undefined undefined\n", "", spreadPrototypeRefusal("Sized", "weight", "getter", "Base")},
		{"own_field_a.a", "number\nnumber 20\n", "", ""},
		{"undeclared_getter_a.a", "t\n", "", ""},
		{
			"generic_method_call_a.a",
			"threw\n",
			"",
			spreadPrototypeRefusalOf("source", genericClaim("Scale", "weigh"), "Scale", "weigh", "method", "Scale"),
		},
		{
			"generic_method_typeof_a.a",
			"t undefined\n",
			"",
			spreadPrototypeRefusalOf("source", genericClaim("Scale", "weigh"), "Scale", "weigh", "method", "Scale"),
		},
		{
			"generic_setter_a.a",
			"undefined undefined\n",
			"",
			spreadPrototypeRefusalOf("source", genericClaim("Sized", "weight"), "Sized", "weight", "setter", "Sized"),
		},
		{
			"generic_getter_a.a",
			"undefined undefined\n",
			"",
			spreadPrototypeRefusalOf("source", genericClaim("Sized", "weight"), "Sized", "weight", "getter", "Sized"),
		},
		{
			"generic_partial_a.a",
			"t\n",
			"",
			spreadPrototypeRefusalOf("x", genericClaim("Real", "peek"), "Real", "peek", "method", "Real"),
		},
		{"union_setter_a.a", "undefined undefined\n", "", spreadPrototypeRefusalOf(
			"source",
			heldArm("Heavy | Light", "Heavy", "weight", "a field"),
			"Sized",
			"weight",
			"setter",
			"Sized",
		)},
		{"union_getter_a.a", "undefined undefined\n", "", spreadPrototypeRefusalOf(
			"source",
			heldArm("Heavy | Light", "Heavy", "weight", "a field"),
			"Sized",
			"weight",
			"getter",
			"Sized",
		)},
		{"union_held_a.a", "t\n", "", spreadPrototypeRefusalOf(
			"tree",
			heldArm("Plain | Tree", "Tree", "peek", "a method"),
			"Real",
			"peek",
			"method",
			"Real",
		)},
		{
			"optional_setter_a.a",
			"undefined undefined\n",
			"a read of weight from { ...source }, which may be a spread's copy",
			"",
		},
		{"over_refusal_a.a", "20\nnumber 2\n", spreadCopyReadStop, ""},
		{"literal_with_class_a.a", "20\nnumber 7\n", spreadCopyReadStop, ""},
		{"literal_accessor_a.a", "20\nl\n", "", ""},
		{"method_signature_a.a", "threw\n", "", spreadPrototypeRefusalOf(
			"built",
			heldAs("Weighs", "weigh", "a method"),
			"Scale",
			"weigh",
			"method",
			"Scale",
		)},
		{"method_signature_label_a.a", "t\n", "", spreadPrototypeRefusalOf(
			"built",
			heldAs("Weighs", "weigh", "a method"),
			"Scale",
			"weigh",
			"method",
			"Scale",
		)},
		{"interface_getter_a.a", "undefined undefined\n", "", spreadPrototypeRefusalOf(
			"built",
			heldAs("Source", "weight", "a getter"),
			"Sized",
			"weight",
			"getter",
			"Sized",
		)},
		{
			"tree_peek_a.a",
			"threw\n",
			"",
			spreadPrototypeRefusalOf("tree", ownClaim("peek", "a method"), "Real", "peek", "method", "Real"),
		},
		{
			"s01_a.a",
			"undefined\n",
			"s01_a.a:16:20: stage 0 can't lower a presence test of a method whose presence the receiver's construction doesn't prove; a view or host value has to read it yet",
			"",
		},
		{
			"s01_call_a.a",
			"threw\n",
			"",
			spreadPrototypeRefusalOf("tree", ownClaim("peek", "a method"), "Real", "peek", "method", "Real"),
		},
		{
			"s02_a.a",
			"no peek\n",
			"",
			"Adamic 0.1 refuses in that narrows a union of object types (any object with the key passes); use a discriminant, or a Map",
		},
		{"s03_a.a", "tag\n", "", ""},
		{
			"s04_a.a",
			"undefined\n",
			"",
			"Adamic 0.1 refuses optional property peek in { readonly tag: string; peek?: () => string; } absent from structural source Plain, which can hide fields; declare peek on the source type, or build a fresh object with known fields (adamic/no-optional-widening)",
		},
		{"s05_a.a", "1\n", "", spreadPrototypeRefusalOf(
			"t",
			heldAs("{ tag: string; peek(): string; }", "peek", "a method"),
			"Real",
			"peek",
			"method",
			"Real",
		)},
		{
			"s06_a.a",
			"threw t\n",
			"",
			spreadPrototypeRefusalOf("tree", ownClaim("peek", "a method"), "Real", "peek", "method", "Real"),
		},
		{"m7_a.a", "caught t\n", "an assignment used as a value whose target write type Plain cannot be read as", ""},
		{
			"satisfies_return_setter_a.a",
			"t undefined undefined\n",
			"",
			spreadPrototypeRefusalOf("built", ownClaim("weight", "a field"), "Sized", "weight", "setter", "Sized"),
		},
		{"override_field_setter_a.a", "t number 5\n", "", spreadPrototypeRefusal("Sized", "weight", "setter", "Sized")},
		{"read_typeof.ts", "undefined\n", "", ""},
		{"read_undefined.ts", "true\n", "", ""},
		{"read_nullish.ts", "0\n", "", ""},
		{"read_template.ts", "w undefined\n", "", ""},
		{"read_setter_typeof.ts", "undefined\n", "", ""},
		{"read_real.ts", "number 20 20\nundefined true\n", "", ""},
		{"read_both.ts", "number 20 20\nundefined undefined 0\n", "", ""},
		{
			"read_title.ts",
			"home undefined\nundefined true\n",
			"stage 0 can't lower a read of title from { ...built }, a spread's copy of a Page instance, whose title is a getter on its prototype",
			"",
		},
		{"read_flag.ts", "true undefined\nundefined true\n", "", ""},
		{"read_literal.ts", "number\nundefined\n", "", ""},
		{"read_string_argument.ts", "undefined\n", spreadCopyReadStop, ""},
		{"read_parameter.ts", "NaN\n", spreadCopyReadStop, ""},
		{"read_local.ts", "undefined\n", spreadCopyReadStop, ""},
		{"read_plus.ts", "NaN\n", spreadCopyReadStop, ""},
		{"read_less.ts", "false\n", spreadCopyReadStop, ""},
		{"read_destructure.ts", "undefined\n", spreadCopyReadStop, ""},
		{"read_return.ts", "undefined\n", spreadCopyReadStop, ""},
		{"read_narrowed.ts", "absent\n", spreadCopyReadStop, ""},
		{"read_setter_plain.ts", "undefined\n", "a read of weight from { ...built }, which may be a spread's copy", ""},
		{"read_map_size.ts", "undefined\n", "a Map or Set going where a plain object type is held", ""},
		{"read_inherited_typeof.ts", "undefined true\n", "", ""},
		{"read_inherited_both.ts", "number 20 20\nundefined undefined 0\n", "", ""},
		{"read_inherited_override.ts", "number 20 20\nnumber 30 30\nundefined undefined 0\n", "", ""},
		{
			"read_judged_getter.ts",
			"undefined 3\n",
			"read_judged_getter.ts:23:20: stage 0 can't lower a read of weight from copy, which a spread's copy may lack, answered by name in a program with a class getter that does more than return its fields and literals joined by operators",
			"",
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(
				filepath.Join(repository, "go/tests/oracle/testdata/spread_prototype", probe.name),
			)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			node := onNode(test, path)
			if difference := disagreement(run{stdout: []byte(probe.node)}, node); difference != "" {
				test.Fatal("Node: " + difference)
			}
			program, loweredError := lowered(test, path)
			if probe.refused != "" {
				var refused *lower.Refused
				if !errors.As(loweredError, &refused) ||
					!strings.Contains(loweredError.Error(), probe.refused) ||
					!strings.Contains(loweredError.Error(), probe.name) {
					test.Fatalf("want a refusal with %q, got %v", probe.refused, loweredError)
				}
				return
			}
			if probe.stop != "" {
				var pending *lower.NotYet
				if !errors.As(loweredError, &pending) ||
					!strings.Contains(loweredError.Error(), probe.stop) ||
					!strings.Contains(loweredError.Error(), probe.name) {
					test.Fatalf("want a not yet with %q, got %v", probe.stop, loweredError)
				}
				return
			}
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			sanitized, binary := nativelyUncached(test, program)
			for index, got := range []run{
				sanitized,
				releasedUncached(test, program),
				onJavaScriptBackend(test, program),
			} {
				if difference := disagreement(node, got); difference != "" {
					test.Fatalf(
						"%s on %s: exit %d, stdout %q, stderr %q",
						difference,
						[]string{"sanitized native", "release native", "the JavaScript backend"}[index],
						got.exitCode,
						got.stdout,
						got.stderr,
					)
				}
			}
			if report := leaksUncached(test, program, binary); report != "" {
				test.Fatal(report)
			}
		})
	}
}

// written_after_union_tuple is written_after's literal over a spread whose type holds both the getter's class and
// an array: heavier's { ...source, weight: 3 } takes Source | readonly [number, number]. The tuple arm doesn't
// declare weight, so the union doesn't, and objectLiteral makes the literal SpreadWith at construction
// (spreadAddsField) whatever finishAccessors' routing (spreadWritesPassedGetter) answers; on its tuple arm
// adamic_object_spread_with meets a source it doesn't copy yet. That's Adamic's ruled run-time form for spread_with
// (#k7g6f9h, lifted by #n0744ek). What held the literal at compile time before #vjvcnnj's write half was
// spreadCopiedGetters' "writing weight after the spread" (probe J-mjpcp8m at its parent 41e6c391), which the write
// half keeps only for a placeholder, so the move is pinned here (Compiler's should on the write half, #vmttkec):
// both backends print Node's output for the class arm, then stop, exit 70, with ir.SpreadWithSourceStop whole.
// Compiler named the shape Built | number[], but an array's arm never reaches the spread (probe J-pfbasfy): Source |
// number[], Source | readonly number[], Source | string[] and an interface view of the class with number[] stop at
// compile time on shape_fit.go's "an array going where a plain object type is held", a generic T extends Source |
// number[] on its inferred array literal, and a for-of over (Source | number[])[] on the spread through a view that
// may hold library class Array. A tuple in such a union reaches the spread, as spread_with/backstop_tuple.ts's does,
// and an interface view of the class with a tuple takes the same road. Mutant: that stop kept for a spread typed as
// a union (spread_prototype.mutants.md's M4) stops it at compile time again; the routing skipped for a union is
// equivalent here (J-2b7x8ra), since the routing doesn't decide this literal.
func TestSpreadPrototypeWrittenRunTimeStop(test *testing.T) {
	test.Parallel()
	for _, pin := range []struct{ name, before, node string }{
		{"written_after_union_tuple.ts", "number 3\n", "3\nend\n"},
	} {
		test.Run(pin.name, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(
				filepath.Join(repository, "go/tests/oracle/testdata/spread_prototype", pin.name),
			)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			node := onNode(test, path)
			if node.exitCode != 0 || string(node.stdout) != pin.before+pin.node {
				test.Fatalf("Node: exit %d, stdout %q, stderr %q", node.exitCode, node.stdout, node.stderr)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatalf("Lower: %v", loweredError)
			}
			sanitized, _ := nativelyUncached(test, program)
			stop := "adamic: panic: " + ir.SpreadWithSourceStop + "\n"
			for index, got := range []run{
				sanitized,
				releasedUncached(test, program),
				onJavaScriptBackend(test, program),
			} {
				if got.exitCode != 70 || string(got.stdout) != pin.before || string(got.stderr) != stop {
					test.Errorf(
						"%s: exit %d, stdout %q, stderr %q; want exit 70, stdout %q, stderr %q",
						[]string{"sanitized native", "release native", "the JavaScript backend"}[index],
						got.exitCode,
						got.stdout,
						got.stderr,
						pin.before,
						stop,
					)
				}
			}
		})
	}
}
