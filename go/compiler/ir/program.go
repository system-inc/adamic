package ir

import (
	"reflect"
	"strings"
)

// Program is one compiled Adamic program.
type Program struct {
	// RegExpServedView confines prototype presence emission to programs serving RegExp test.
	RegExpServedView     bool
	ProgramRegion        bool
	ProgramTypes         SortedMap[int, bool]
	GraphTypes           SortedMap[int, bool]
	ViewOrigins          []Expression
	ViewNarrowings       []ViewNarrowing
	ViewArrayUses        []ViewArrayUse
	ViewLegacyNullArrays bool // Legacy nullable-pointer slots have no distinct null tag.
	ViewArrayCasts       []ViewArrayCast
	ViewContracts        []ViewContract
	ViewContractTypes    SortedMap[int, ViewContractId]
	// PlaceholderSources records source-slot provenance during lowering, keyed by declaration.
	PlaceholderSources SortedMap[string, string]
	PlaceholderViews   SortedMap[string, string]
	PlaceholderChecks  []PlaceholderCheck
	// BrandMints lists every erased cast, and every overload's promised result, that adds only phantom brand
	// members, for the checked report (Adamic.md#casts.brand-mint, #yth65gz, #z1qkw7d).
	BrandMints []BrandMint
	// DispatchChecks lists every dispatch lookup ruling 17 admits, each checking x's tag against the key its call
	// takes, for the checked report (lower's dispatch_lower.go, #d1chbm7).
	DispatchChecks []DispatchCheck

	// argumentFacts caches PackedCountNeeded's whole-program derivation (program_argument_slots.go).
	argumentFacts *argumentFacts
	// methodTables caches MethodsNamed's walk of every method table (program_call_targets.go).
	methodTables *methodTables
	// UninitializedFields records the field names whose readiness can be observed.
	UninitializedFields SortedMap[string, bool]
	FactoryFields       SortedMap[string, string]
	// PredicateChecks counts overload-result directions, per emitted call site.
	// Unobservable is included in Proven: no narrowed read consumes that region.
	PredicateChecks PredicateCheckCounts

	// CheckedFields are the fields checked at every object read and write: a view member under its CheckedFieldKey, a
	// record's field or a merged class's under its bare name. CheckedField reads it.
	CheckedFields SortedMap[string, bool]
	NonNullChecks NonNullCheckCounts
	Generated     []*GeneratedType
	AsyncEntry    int // one-based ordinary function for module suspension, zero when synchronous

	// OverloadResultChecks counts the calls to an overload whose result narrows its implementation's
	// (Adamic.md#classes.narrow-overload-result): proven by the body, checked at the call, or erased where no read
	// reaches the result.
	OverloadResultChecks OverloadResultCheckCounts

	// PlainReceivers are the receiver types, by the id CheckedFieldKey takes, lowering proved never hold a record or an
	// instance of a class merged with an interface, which a bare-name CheckedFields entry stands for, so CheckedField
	// doesn't check a read or write through them by a bare name (lower's plainReceiver, #9jnjwrw).
	PlainReceivers SortedMap[int, bool]

	// WidenedReads are the field reads through a type that doesn't check the field, made where the receiver may hold a
	// value a checked view admitted (lower's checkViewWidenedReads, #zpzm9ta), each checked by name against its own
	// declared type as a view member's read is. They're keyed per site by WidenedReadKey, so a read nothing demands
	// stays plain. CheckedRead reads it.
	WidenedReads SortedMap[string, bool]

	// Source is the entry file's base name, as written, for the header of what the backends emit.
	Source string

	// SourceDirectory is the entry's directory, as sites name it, and is never emitted: a stop's site is said
	// relative to it, so the same program stops in the same words on every machine.
	SourceDirectory string

	// WriteWheres is where each write into a slot stands, file:line:column, by its IR node's Site less one, empty
	// where lowering made the write without a node. A write's stop names it; nothing else is emitted from it.
	WriteWheres []string

	// MainModules preserves module boundaries after lowering concatenates Main.
	MainModules []MainModule

	// Strings are the program's string constants, as UTF-8, in first-use order.
	Strings []string

	// BoundaryStrings belong only to declaration metadata, never codegen.
	BoundaryStrings BoundaryStringTable

	// Regexps contain immutable C bytecode compiled during lowering.
	Regexps []RegExpProgram

	// Locals are every variable the program declares, each its own, so shadowing is already resolved.
	Locals []Local

	// Functions are the module's function declarations, callable from anywhere in it.
	Functions []Function

	// Exports names the entry module's exported functions by their source names.
	Exports []Export

	// Classes carry nominal identity, prefix field layouts and method slots. IDs are one-based.
	Classes       []Class
	MethodTargets SortedMap[int, []int]

	// StructuralMethodThunks records methods reachable through a source interface receiver.
	// Nil keeps conservative admission for hand-built IR. Count candidates remain independent.
	StructuralMethodThunks SortedMap[int, bool]

	// FunctionTypeTargets is the closed-world set for each checker function type.
	FunctionTypeTargets SortedMap[int, []int]
	// Packed calls reserve fixed words and separate rest tails, never a count word.
	FixedArgumentSlots int
	RestArgumentSlots  SortedMap[RestArguments, int]
	// RestGraphTypes is each rest layout's pack identities, read as an array literal's GraphTypes.
	// The caller packs the tail outside lowering, so a pack whose array is on a cycle is made in
	// the graph region by these, or it holds the region from outside and both leak (#2zhhwaz).
	RestGraphTypes SortedMap[RestArguments, []int]

	// Main is what the program does, in order.
	Main []Statement

	// ClosuresMayThrow says a function value somewhere in the program can throw, or a class's method,
	// which a call through an interface reaches where it would a function value. Which one a call
	// through a function value reaches isn't known, so every such call can then throw: one written
	// out, and the ones the runtime's loops make (map, the visits, reduce, Array.from, sort), whose
	// callers test for it after each.
	ClosuresMayThrow bool

	// HiddenRecordKeys is every key some module defines on a record non-enumerable and read-only
	// (Object.defineProperty, RecordCall's "defineHidden"), each a string literal there. A record write
	// or delete that meets such a key throws, as on Node, so one whose key may be one of these tests
	// for it (RecordWriteMayThrow); in a program without any, none does.
	HiddenRecordKeys SortedMap[string, bool]

	// ObjectsMayFreeze says the program calls Object.freeze somewhere. A write to a frozen object
	// throws Node's TypeError, and which objects a freeze reaches isn't known across aliases and calls,
	// so in such a program every object write can throw (FrozenWriteMayThrow); in one without, none does.
	ObjectsMayFreeze bool

	// Traps are the units a first-link lowering (lower's Options.FirstLinkTraps) lowered as traps, in the
	// order it met them. A program lowered any other way has none.
	Traps []Trap
	// TrapRewritesSkipped names each whole-program pass that rewrites the IR whose work past a stop a
	// first-link lowering skipped, in the order skipped. What runs after such a skip may be lowering's own
	// echo rather than a wall, so every Trap recorded after the first is Suspect.
	TrapRewritesSkipped []string
	// TrapJudgmentsAbandoned is each whole-program pass that only judges the IR which a first-link lowering
	// stopped judging partway, in the order abandoned: its rerun met a stop it couldn't place or one it met
	// before (a Gap), one inside a unit trapped already (an Echo), or an error that names no site (an Error),
	// and every unit past it went unjudged. A program with any is no program to emit, since its units can't
	// be told judged from not, and every Trap recorded after the first is Suspect.
	TrapJudgmentsAbandoned []TrapJudgmentAbandoned
	// TrapRepeatsPassedOver is each stop a gathered judging pass met again in a later run, at a site with words it
	// recorded in an earlier one, which the first link passed over rather than abandoning the judgment: a finding
	// the program's shared types make, which its unit's trap can't take away (#wavembw wall 12 A). Count is how
	// many times it was passed over. Every Trap recorded after the first is Suspect.
	TrapRepeatsPassedOver []TrapRepeatPassedOver
}

func (program *Program) HasInheritance() bool {
	for _, class := range program.Classes {
		if class.Base != 0 {
			return true
		}
	}
	return false
}

// DynamicKeyedMethodNames are the names a class's method table holds, the inherited ones included, as
// both backends judge a run-time key against them: Methods by MethodName, less a getter's or a
// setter's own entry, which the class's accessors answer.
func (program *Program) DynamicKeyedMethodNames(class int) []string {
	names := []string{}
	for _, method := range program.Classes[class-1].Methods {
		if method < 0 {
			continue
		}
		name := program.Functions[method].MethodName
		if strings.HasPrefix(name, "$get:") || strings.HasPrefix(name, "$set:") {
			continue
		}
		names = append(names, name)
	}
	return names
}

// GlobalFlagMayThrow says a matchAll or replaceAll can throw Node's TypeError for a RegExp without
// the g flag (runtime/regexp.c and regexp_replace.c set it on the pending word): unless the pattern
// is a literal made right there with it, whose flags can't change. Lowering counts the calls that
// can, the flow graph gives them an exception edge, and the emitter tests the word after each one.
func (program *Program) GlobalFlagMayThrow(call RegExpCall) bool {
	// Given no argument there is no RegExp to lack the flag: matchAll() and replaceAll() given nothing
	// don't throw this, and an IR-built call may carry none (fresh's regexp_test.go).
	if (call.Method != "matchAll" && call.Method != "replaceAll") || len(call.Arguments) == 0 {
		return false
	}
	made, literal := call.Arguments[0].(RegExpNew)
	return !literal || !strings.Contains(program.Regexps[made.Index].Flags, "g")
}

func (program *Program) HasAsync() bool {
	for _, function := range program.Functions {
		if function.Async {
			return true
		}
	}
	return false
}

// HasPromises selects the scheduler and conservative async ownership. Retained
// host watchers need that same loop even without an explicit Promise expression.
func (program *Program) HasPromises() bool {
	if program.HasAsync() {
		return true
	}
	for _, local := range program.Locals {
		if local.Type == Promise {
			return true
		}
	}
	for _, function := range program.Functions {
		if function.Returns == Promise || containsPromise(reflect.ValueOf(function.Body)) {
			return true
		}
	}
	return containsPromise(reflect.ValueOf(program.Main))
}

// CheckedField says whether a read or write of name through a receiver of type receiverTypeId is checked: a view member
// under its receiver's key, or a record's or merged class's field under its bare name, through any receiver lowering
// hasn't proven plain (PlainReceivers). An unproven receiver stays checked.
func (program *Program) CheckedField(receiverTypeId int, name string) bool {
	return program.CheckedFields[CheckedFieldKey(receiverTypeId, name)] ||
		program.CheckedFields[name] && !program.PlainReceivers[receiverTypeId]
}

// CheckedRead is CheckedField for a field read, which can prove its receiver plain by its value as well
// as its type. A read made where a storage test excluded records
// (Property.NotRecord, in a weak read's fixed or heap branches) is checked only as a view member under its receiver's
// key, as a read through a PlainReceivers type is. A widened read (WidenedReads) is checked wherever it's made.
func (program *Program) CheckedRead(read Property) bool {
	if program.WidenedReads[WidenedReadKey(read)] {
		return true
	}
	if read.NotRecord {
		return program.CheckedFields[CheckedFieldKey(read.ViewReceiverTypeId, read.Name)]
	}
	return program.CheckedField(read.ViewReceiverTypeId, read.Name)
}

// StaticsAdmittedReceiver is whether a write's static receiver, receiverTypeId, is an object a class
// constructor may stand for (ViewContract.StaticsAdmitted). Such a view reads a class's statics and
// never writes them, so each backend stops the write when the receiver is a class.
func (program *Program) StaticsAdmittedReceiver(receiverTypeId int) bool {
	id := program.ViewContractTypes[receiverTypeId]
	return receiverTypeId != 0 &&
		id > 0 &&
		int(id) <= len(program.ViewContracts) &&
		program.ViewContracts[id-1].StaticsAdmitted
}

// ObjectReadContract is the object contract a checked read expects outside a union, an interface's field
// read straight from it, which no member selection reads: each backend stops a class constructor read
// there unless the contract admits one (StaticsAdmitted) and the class holds every required field as a data
// static, its own or a base's, with no field the run time refuses (#s03ndgw), as a union's selection does.
// A read of another kind, or through a union, a nominal class's or an unsupported contract, is false.
func (program *Program) ObjectReadContract(read Property) (ViewContract, bool) {
	id := read.ViewContract
	if read.Of != Object || id <= 0 || int(id) > len(program.ViewContracts) {
		return ViewContract{}, false
	}
	contract := program.ViewContracts[id-1]
	return contract, contract.Kind == ViewObject && contract.Nominal == "" && contract.Unsupported == ""
}
