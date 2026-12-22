// Package lower turns a checked program into Adamic's IR.
//
// Stage 0 lowers a little and refuses the rest. Every construct it can't lower yet is an error
// naming the construct and where it is, never a skip: a compiler that drops a statement it doesn't
// understand produces a program that looks right and isn't, which is the one thing Adamic must
// never do.
package lower

import (
	"context"
	"errors"
	"fmt"
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/internal/build_log"
	"github.com/system-inc/adamic/go/internal/flow"
	"github.com/system-inc/adamic/go/internal/fresh"
	"os"
	"path/filepath"
	"time"
)

// Lower lowers a checked program from one entry, in ESM evaluation order.
type Options struct {
	Debug         bool
	ProgramRegion bool
	// OwnershipQuery adds validation after the existing move proof. Default off.
	OwnershipQuery bool
	// ModuleFormat is the module format the build declares its program in. Default ModuleFormatEcmaScript.
	ModuleFormat ModuleFormat
	// FirstLinkTraps lowers each unit that stops as a trap, which ends the program when it runs, instead of
	// stopping the lowering, so one run of the first link names every wall (lowering_first_link_traps.go). It's
	// measurement only: a program lowered so is never a product, and go/command/adamic_first_link is its one reader.
	// environmentOptions never sets it. Default off.
	FirstLinkTraps bool
}

// ModuleFormat is a module format a build can declare: what Node would run the program as, and so
// which of Node's module values it has. It's a build input, so go/internal/lowered's key holds it with
// every other Options field.
type ModuleFormat string

const (
	// ModuleFormatEcmaScript is an ES module, the format every Adamic program is unless its build says
	// otherwise. It's the zero value, so Options that name no format lower as they always have, and
	// one format is never spelled two ways.
	ModuleFormatEcmaScript ModuleFormat = ""
	// ModuleFormatCommonJsBundle is one bundled image of CommonJS modules, as tsc ships as _tsc.js,
	// where every module's __filename and __dirname are the running image's (Adamic's ruling on
	// #0ta3dk9; nodeCommonJSModuleValuesBound). It isn't a module a file each, whose two Node gives
	// each module of its own.
	ModuleFormatCommonJsBundle ModuleFormat = "CommonJSBundle"
)

func Lower(callerContext context.Context, program *load.Program) (*ir.Program, error) {
	return LowerWithOptions(callerContext, program, environmentOptions())
}

// environmentOptions are the Options a build reads from its environment, the same for a program and a Worker.
func environmentOptions() Options {
	return Options{
		ProgramRegion:  os.Getenv("ADAMIC_PROGRAM_REGION") == "1",
		OwnershipQuery: os.Getenv("ADAMIC_OWNERSHIP_QUERY") == "1",
	}
}

func LowerWithOptions(callerContext context.Context, program *load.Program, options Options) (*ir.Program, error) {
	return lowerTarget(callerContext, program, options, false, nil)
}

// LowerWorker uses the environment symbol already proved by CheckSignature. It
// never discovers a handle or makes a second interpretation of that contract.
func LowerWorker(callerContext context.Context, program *load.Program, environment *ast.Symbol) (*ir.Program, error) {
	return lowerTarget(callerContext, program, environmentOptions(), true, environment)
}
func lowerTarget(
	callerContext context.Context,
	program *load.Program,
	options Options,
	worker bool,
	environment *ast.Symbol,
) (*ir.Program, error) {
	files := program.Files()
	if len(files) != 1 {
		return nil, fmt.Errorf("lower: stage 0 compiles a program from one entry file, got %d", len(files))
	}
	entry := files[0]
	if !worker {
		if site := program.WorkersImport(); site != nil {
			return nil, &Refused{
				Where: program.Where(site),
				What:  "an import of adamic/workers outside a Worker",
				Fix:   "compile it with adamic worker",
			}
		}
	}

	// The lower phase's line on $ADAMIC_BUILD_LOG, once a program: a program region's discovery pass is in it.
	defer build_log.Phase("lower", time.Now())
	// Stage 0 checks single-threaded, so one checker answers for every file.
	typeChecker, release := program.Checker(callerContext, entry)
	defer release()
	if worker {
		// One call, never an else-if: go/progress/census/scan-all's overlay marks every `if <name>Error := ...` in this
		// file as a pipeline phase by inserting a line before it, which an else-if can't take.
		var environmentType *checker.Type
		if environment != nil {
			environmentType = typeChecker.GetDeclaredTypeOfSymbol(environment)
		}
		if bindingsError := checkWorkerBindings(program, typeChecker, environmentType, nil); bindingsError != nil {
			return nil, bindingsError
		}
	}

	var plan *programMembership
	if options.ProgramRegion {
		discovery, discoveryError := lowerCheckedWithCycleTypes(
			program,
			typeChecker,
			entry,
			nil,
			true,
			false,
			options.ModuleFormat,
			options.FirstLinkTraps,
			nil,
		)
		if discoveryError != nil {
			return nil, discoveryError
		}
		plan = discovery.programPlan
	}
	built, lowerCheckedWithCycleTypesError := lowerCheckedWithCycleTypes(
		program,
		typeChecker,
		entry,
		plan,
		false,
		options.Debug,
		options.ModuleFormat,
		options.FirstLinkTraps,
		nil,
		options.OwnershipQuery,
	)
	if lowerCheckedWithCycleTypesError != nil {
		return nil, lowerCheckedWithCycleTypesError
	}

	return built.result, nil
}

// lowerChecked lowers a program as an ES module, the format every caller but LowerWithOptions lowers in.
func lowerChecked(
	program *load.Program,
	typeChecker *checker.Checker,
	entry *ast.SourceFile,
	plan *programMembership,
	discovery, debug bool,
	ownershipQuery ...bool,
) (*lowering, error) {
	return lowerCheckedWithCycleTypes(
		program,
		typeChecker,
		entry,
		plan,
		discovery,
		debug,
		ModuleFormatEcmaScript,
		false,
		nil,
		ownershipQuery...,
	)
}

// Tests retain transient checker types before lazy queries replace them. A checked view's
// element reads are keyed by what the program views (viewElementKey). An array contract the key's
// pre-pass didn't see would leave a read it should check raw, so the key fails closed: the program
// is lowered again with every element read checked.
func lowerCheckedWithCycleTypes(
	program *load.Program,
	typeChecker *checker.Checker,
	entry *ast.SourceFile,
	plan *programMembership,
	discovery, debug bool,
	moduleFormat ModuleFormat,
	firstLinkTraps bool,
	cycleTypes map[int]*checker.Type,
	ownershipQuery ...bool,
) (*lowering, error) {
	key := &viewElementKey{}
	built, lowerWithElementKeyError := lowerWithElementKey(
		key,
		program,
		typeChecker,
		entry,
		plan,
		discovery,
		debug,
		moduleFormat,
		firstLinkTraps,
		cycleTypes,
		ownershipQuery...,
	)
	if len(key.misses) != 0 {
		built, lowerWithElementKeyError = lowerWithElementKey(
			&viewElementKey{every: true},
			program,
			typeChecker,
			entry,
			plan,
			discovery,
			debug,
			moduleFormat,
			firstLinkTraps,
			cycleTypes,
			ownershipQuery...,
		)
	}
	if lowerWithElementKeyError != nil {
		return built, lowerWithElementKeyError
	}
	// A relation the checker gave up on answered "not related", and lowering may have read that answer
	// as a fact, so a program whose checker holds one is NotYet (#apyq5ve). Checked here, after the
	// lowering, so every caller gets it; a refusal or a NotYet already fails closed.
	if overflow := program.RelationOverflow(typeChecker); overflow != "" {
		stop := built.relationOverflowStop(overflow)
		// A first-link lowering that saw the budget spent already, at its baseline or after a judging pass, has
		// its row (firstLinkBudgetSpent), so it isn't written twice.
		if built.firstLinkOverflow == "" && !built.firstLinkProgramStop("RelationOverflow", stop) {
			return nil, stop
		}
		// A first-link lowering goes on, but past the budget every relation lowering asked answered not
		// related, wherever it was asked, a cycle the finder then didn't follow among them (#c0eypws). So no
		// row is a measurement of the program, this one's included, and every row is Suspect.
		built.firstLinkSuspectEvery()
	}
	return built, nil
}

func lowerWithElementKey(
	key *viewElementKey,
	program *load.Program,
	typeChecker *checker.Checker,
	entry *ast.SourceFile,
	plan *programMembership,
	discovery, debug bool,
	moduleFormat ModuleFormat,
	firstLinkTraps bool,
	cycleTypes map[int]*checker.Type,
	ownershipQuery ...bool,
) (built *lowering, loweringError error) {
	lowering := &lowering{
		cycleTypes:       cycleTypes,
		program:          program,
		checker:          typeChecker,
		result:           &ir.Program{},
		this:             -1,
		functionIndex:    -1,
		entry:            entry,
		programPlan:      plan,
		programDiscovery: discovery,
		elementKey:       key,
	}
	// A stop before checkHostMemberWrites judges a deferred host member write is main's stop at that write.
	defer func() { loweringError = lowering.hostMemberPending(lowering.regexpServedPending(loweringError)) }()
	// The program hands back every trap the lowering recorded, wherever it returns (lowering_first_link_traps.go).
	defer func() { lowering.result.Traps = lowering.traps }()
	lowering.debug = debug
	lowering.moduleFormat = moduleFormat
	lowering.firstLinkTraps = firstLinkTraps
	lowering.result.ProgramRegion = discovery || plan != nil
	if plan != nil {
		lowering.result.ProgramTypes = plan.types
	}

	// The base name only, so the same program emits the same C on every machine.
	lowering.result.Source = filepath.Base(program.FileName(entry))
	// Before any representation is asked, so a closed range type is held one way for the whole lowering
	// (lowering_range_types.go).
	lowering.rangeArraysPresent()
	modules, moduleOrderError := lowering.moduleOrder(entry)
	if moduleOrderError != nil {
		return nil, moduleOrderError
	}
	// Before any walk over the program's types, so a generic that instantiates itself deeper at each
	// level is refused where it's declared and no walk meets it (expansive_graph.go).
	if expansiveGenericsError := lowering.expansiveGenerics(modules); expansiveGenericsError != nil {
		return nil, expansiveGenericsError
	}
	// Before any view is made or any element read lowers, so every read is keyed by the whole program.
	if collectViewedElementsError := lowering.collectViewedElements(modules); collectViewedElementsError != nil {
		return nil, collectViewedElementsError
	}
	lowering.noteInheritance(modules)
	if enumInitializationError := lowering.enumInitialization(modules); enumInitializationError != nil {
		return nil, enumInitializationError
	}
	lowering.noteAccessorNames(modules)
	lowering.noteOmittedOptionals(modules)
	if namespaceInitializationError := lowering.namespaceInitialization(modules); namespaceInitializationError != nil {
		return nil, namespaceInitializationError
	}
	for _, module := range modules {
		if refuseError := lowering.refuse(module); refuseError != nil {
			return nil, refuseError
		}
	}
	// Link every declaration before lowering any function body, including across back edges.
	var declarations []*ast.Node
	for _, module := range modules {
		declarations = append(declarations, module.Statements.Nodes...)
	}
	if declareModuleError := lowering.declareModule(declarations); declareModuleError != nil {
		return nil, declareModuleError
	}
	if recordExportsError := lowering.recordExports(entry); recordExportsError != nil {
		return nil, recordExportsError
	}
	for _, module := range modules {
		body, moduleStatementsError := lowering.moduleStatements(module)
		if moduleStatementsError != nil {
			return nil, moduleStatementsError
		}
		lowering.result.Main = append(lowering.result.Main, body...)
	}
	// A first-link lowering records the stops lowering held where it met them (lowering_first_link_passes.go).
	lowering.firstLinkHeldStops()
	// The judging passes begin here, so the relation budget's baseline is read before the first of them runs.
	// In a first-link lowering every pass below reaches firstLinkPass, stopped or not, which reads the budget
	// again (firstLinkBudgetSpent).
	lowering.firstLinkBudgetBaseline()
	if lowering.unlowerable != nil {
		return nil, lowering.unlowerable
	}
	lowering.checkOverloadResults(modules)
	if passError := lowering.checkOverloadVerdictCalls(modules); passError != nil || lowering.firstLinkTraps {
		if passError = lowering.firstLinkPass(
			"checkOverloadVerdictCalls",
			false,
			passError,
			func() error { return lowering.checkOverloadVerdictCalls(modules) },
		); passError != nil {
			return nil, passError
		}
	}
	lowering.result.Main = append(lowering.forwarderValues, lowering.result.Main...)
	lowering.finishClassCalls()
	if passError := lowering.finishWeakHeapReads(); passError != nil || lowering.firstLinkTraps {
		if passError = lowering.firstLinkPass(
			"finishWeakHeapReads",
			true,
			passError,
			lowering.finishWeakHeapReads,
		); passError != nil {
			return nil, passError
		}
	}
	// Before certifySourceSlots and every stop: a recorded read a spread copy's stop would meet is read by name, and
	// every other is left as main lowers it (lowering_spread_accessor_reads.go, #vjvcnnj head 3).
	lowering.spreadAccessorReads()
	// Before the accessors' dispatchers: a read this makes checked can't go through a dispatcher's
	// unchecked fallback, which finishAccessors stops by asking CheckedField.
	if passError := lowering.certifySourceSlots(); passError != nil || lowering.firstLinkTraps {
		if passError = lowering.firstLinkPass(
			"certifySourceSlots",
			true,
			passError,
			lowering.certifySourceSlots,
		); passError != nil {
			return nil, passError
		}
	}
	// Before the accessors' dispatchers: in .a a spread whose type declares as a field a member a class
	// holds on its prototype is refused at the spread, ahead of the stop at its copy's read
	// (lowering_spread_prototype_members.go).
	if passError := lowering.checkSpreadPrototypeMembers(modules); passError != nil || lowering.firstLinkTraps {
		if passError = lowering.firstLinkPass(
			"checkSpreadPrototypeMembers",
			false,
			passError,
			func() error { return lowering.checkSpreadPrototypeMembers(modules) },
		); passError != nil {
			return nil, passError
		}
	}
	// Before finishAccessors, while a getter's or setter's read is still the ir.Property lowering made: a
	// read of a prototype member from a generic spread's copy stops (#y4gjeb8).
	if passError := lowering.checkGenericSpreadCopyReads(); passError != nil || lowering.firstLinkTraps {
		if passError = lowering.firstLinkPass(
			"checkGenericSpreadCopyReads",
			false,
			passError,
			lowering.checkGenericSpreadCopyReads,
		); passError != nil {
			return nil, passError
		}
	}
	if passError := lowering.finishAccessors(); passError != nil || lowering.firstLinkTraps {
		if passError = lowering.firstLinkPass(
			"finishAccessors",
			true,
			passError,
			lowering.finishAccessors,
		); passError != nil {
			return nil, passError
		}
	}
	lowering.finishToPrimitive()
	// Before exceptions: a view a generator feeds is rewritten into its dispatch here, and the
	// dispatch's steps are throws the fixed point must see, each its own generator's ResumeMayThrow.
	if passError := lowering.checkIterableViews(); passError != nil || lowering.firstLinkTraps {
		if passError = lowering.firstLinkPass(
			"checkIterableViews",
			true,
			passError,
			lowering.checkIterableViews,
		); passError != nil {
			return nil, passError
		}
	}
	if passError := lowering.exceptions(); passError != nil || lowering.firstLinkTraps {
		if passError = lowering.firstLinkPass("exceptions", true, passError, lowering.exceptions); passError != nil {
			return nil, passError
		}
	}
	if passError := lowering.checkLibrarySpreads(modules); passError != nil || lowering.firstLinkTraps {
		if passError = lowering.firstLinkPass(
			"checkLibrarySpreads",
			false,
			passError,
			func() error { return lowering.checkLibrarySpreads(modules) },
		); passError != nil {
			return nil, passError
		}
	}
	// All relations are recorded before judging whether a served method escapes as a value.
	if passError := lowering.checkRegExpServedValues(); passError != nil || lowering.firstLinkTraps {
		if passError = lowering.firstLinkPass(
			"checkRegExpServedValues",
			false,
			passError,
			lowering.checkRegExpServedValues,
		); passError != nil {
			return nil, passError
		}
	}
	if passError := lowering.checkAccessorSpreads(); passError != nil || lowering.firstLinkTraps {
		if passError = lowering.firstLinkPass(
			"checkAccessorSpreads",
			false,
			passError,
			lowering.checkAccessorSpreads,
		); passError != nil {
			return nil, passError
		}
	}
	if passError := lowering.checkRecordGuardedReads(); passError != nil || lowering.firstLinkTraps {
		if passError = lowering.firstLinkPass(
			"checkRecordGuardedReads",
			false,
			passError,
			lowering.checkRecordGuardedReads,
		); passError != nil {
			return nil, passError
		}
	}
	if passError := lowering.checkDynamicKeyedGetters(); passError != nil || lowering.firstLinkTraps {
		if passError = lowering.firstLinkPass(
			"checkDynamicKeyedGetters",
			false,
			passError,
			lowering.checkDynamicKeyedGetters,
		); passError != nil {
			return nil, passError
		}
	}
	if passError := lowering.checkNarrowingTagsTested(); passError != nil || lowering.firstLinkTraps {
		if passError = lowering.firstLinkPass(
			"checkNarrowingTagsTested",
			false,
			passError,
			lowering.checkNarrowingTagsTested,
		); passError != nil {
			return nil, passError
		}
	}
	if passError := checkGeneratorRoads(lowering.result); passError != nil || lowering.firstLinkTraps {
		if passError = lowering.firstLinkPass(
			"checkGeneratorRoads",
			false,
			passError,
			func() error { return checkGeneratorRoads(lowering.result) },
		); passError != nil {
			return nil, passError
		}
	}
	if passError := flow.NormalizeAsync(lowering.result); passError != nil || lowering.firstLinkTraps {
		var stop error
		if passError != nil {
			where := entry.AsNode()
			var located *flow.AsyncError
			if errors.As(passError, &located) && located.Site > 0 && located.Site <= len(lowering.asyncSites) {
				where = lowering.asyncSites[located.Site-1]
			}
			stop = &NotYet{Where: lowering.program.Where(where), What: passError.Error()}
		}
		if passError = lowering.firstLinkPass("NormalizeAsync", true, stop, nil); passError != nil {
			return nil, passError
		}
	}
	if lowering.result.AsyncEntry > 0 {
		// NormalizeAsync moved module bodies into one scheduler entry. Main now
		// holds only its generated invocation; retain boundaries of the actual Main.
		source := ir.SourceIdentity{
			Module:      lowering.modulePath(entry),
			Declaration: []string{"module"},
			Role:        "async_module",
		}
		lowering.result.Functions[lowering.result.AsyncEntry-1].Source = source
		lowering.result.MainModules = []ir.MainModule{{Module: source.Module, Statements: len(lowering.result.Main)}}
	}
	if passError := lowering.findCycles(modules); passError != nil || lowering.firstLinkTraps {
		if passError = lowering.firstLinkPass(
			"findCycles",
			false,
			passError,
			func() error { return lowering.findCycles(modules) },
		); passError != nil {
			return nil, passError
		}
	}
	if passError := lowering.checkBoundArguments(); passError != nil || lowering.firstLinkTraps {
		if passError = lowering.firstLinkPass(
			"checkBoundArguments",
			false,
			passError,
			lowering.checkBoundArguments,
		); passError != nil {
			return nil, passError
		}
	}
	if passError := lowering.checkSlotWrites(); passError != nil || lowering.firstLinkTraps {
		if passError = lowering.firstLinkPass(
			"checkSlotWrites",
			false,
			passError,
			lowering.checkSlotWrites,
		); passError != nil {
			return nil, passError
		}
	}
	// Once every checked view is made: no view puts a getter-bearing object, unread, at a type an enumeration
	// the accessor guard admitted reads (#1atvfp5).
	if passError := lowering.checkEnumerationReachViews(); passError != nil || lowering.firstLinkTraps {
		if passError = lowering.firstLinkPass(
			"checkEnumerationReachViews",
			false,
			passError,
			lowering.checkEnumerationReachViews,
		); passError != nil {
			return nil, passError
		}
	}
	// Once every checked view is made: no view puts a value stored as an array behind an arm Array.isArray's brand
	// decides, unread (#9z2ksv7).
	if passError := lowering.checkArrayArmViews(); passError != nil || lowering.firstLinkTraps {
		if passError = lowering.firstLinkPass(
			"checkArrayArmViews",
			false,
			passError,
			lowering.checkArrayArmViews,
		); passError != nil {
			return nil, passError
		}
	}
	// Each admitted allocator getter road, by the seal, the uses and the reach of every new it feeds (#837zjkt).
	if passError := lowering.checkFunctionConstructorRoads(); passError != nil || lowering.firstLinkTraps {
		if passError = lowering.firstLinkPass(
			"checkFunctionConstructorRoads",
			false,
			passError,
			lowering.checkFunctionConstructorRoads,
		); passError != nil {
			return nil, passError
		}
	}
	// Each built function constructor's instance laid by its construction window, once the program's exceptions
	// are known (#w8nanzw (B)).
	if passError := lowering.layFunctionConstructorWindows(); passError != nil || lowering.firstLinkTraps {
		if passError = lowering.firstLinkPass(
			"layFunctionConstructorWindows",
			true,
			passError,
			lowering.layFunctionConstructorWindows,
		); passError != nil {
			return nil, passError
		}
	}
	if passError := lowering.checkCheckedPredicateParameters(modules); passError != nil || lowering.firstLinkTraps {
		if passError = lowering.firstLinkPass(
			"checkCheckedPredicateParameters",
			false,
			passError,
			func() error { return lowering.checkCheckedPredicateParameters(modules) },
		); passError != nil {
			return nil, passError
		}
	}
	// After findCycles, whose lazy view rule keeps a checked view's read of an optional callable its own
	// stop, and after finishAccessors, whose dispatcher a presence test mustn't have become.
	if passError := lowering.checkOptionalMemberPresence(); passError != nil || lowering.firstLinkTraps {
		if passError = lowering.firstLinkPass(
			"checkOptionalMemberPresence",
			false,
			passError,
			lowering.checkOptionalMemberPresence,
		); passError != nil {
			return nil, passError
		}
	}
	if passError := lowering.checkViewCopies(); passError != nil || lowering.firstLinkTraps {
		if passError = lowering.firstLinkPass(
			"checkViewCopies",
			false,
			passError,
			lowering.checkViewCopies,
		); passError != nil {
			return nil, passError
		}
	}
	// Before checkViewWidenedReads weighs the views: a relation rule 3300 let cross that no lowering viewed
	// is refused in that rule's words, never read raw.
	if passError := lowering.checkRelationViewsTaken(); passError != nil || lowering.firstLinkTraps {
		if passError = lowering.firstLinkPass(
			"checkRelationViewsTaken",
			false,
			passError,
			lowering.checkRelationViewsTaken,
		); passError != nil {
			return nil, passError
		}
	}
	if passError := lowering.checkViewWidenedReads(); passError != nil || lowering.firstLinkTraps {
		if passError = lowering.firstLinkPass(
			"checkViewWidenedReads",
			false,
			passError,
			lowering.checkViewWidenedReads,
		); passError != nil {
			return nil, passError
		}
	}
	// Every road that reads an object operand's layout raw, by range_unions.go's table, where that operand
	// may be a range type's Union a NodeArray stands for (#hae423v, Lower's Must 2).
	if passError := lowering.checkRangeUnionReads(); passError != nil || lowering.firstLinkTraps {
		if passError = lowering.firstLinkPass(
			"checkRangeUnionReads",
			false,
			passError,
			lowering.checkRangeUnionReads,
		); passError != nil {
			return nil, passError
		}
	}
	if passError := lowering.checkHostMemberWrites(); passError != nil || lowering.firstLinkTraps {
		if passError = lowering.firstLinkPass(
			"checkHostMemberWrites",
			false,
			passError,
			lowering.checkHostMemberWrites,
		); passError != nil {
			return nil, passError
		}
	}
	if len(lowering.asyncPayloadFailures) > 0 {
		return nil, lowering.asyncPayloadFailures[0]
	}
	if passError := lowering.checkPromiseConsumption(); passError != nil || lowering.firstLinkTraps {
		if passError = lowering.firstLinkPass(
			"checkPromiseConsumption",
			false,
			passError,
			lowering.checkPromiseConsumption,
		); passError != nil {
			return nil, passError
		}
	}
	if passError := lowering.checkViewLogicalWrites(); passError != nil || lowering.firstLinkTraps {
		if passError = lowering.firstLinkPass(
			"checkViewLogicalWrites",
			false,
			passError,
			lowering.checkViewLogicalWrites,
		); passError != nil {
			return nil, passError
		}
	}
	// After findCycles, whose resolveCountTypes fills FunctionTypeTargets, the target set each closure call's
	// layout packs for: a spread through a function value is judged against every target its layout admits
	// (#wzr4atz).
	if passError := lowering.checkClosureSpreadLayouts(); passError != nil || lowering.firstLinkTraps {
		if passError = lowering.firstLinkPass(
			"checkClosureSpreadLayouts",
			false,
			passError,
			lowering.checkClosureSpreadLayouts,
		); passError != nil {
			return nil, passError
		}
	}
	if discovery || plan != nil {
		if lowering.result.HasAsync() {
			stop := &Refused{
				Where: program.Where(entry.AsNode()),
				What:  "Program region with async work",
				Fix:   "keep Program members in the one-shot synchronous CLI",
			}
			if !lowering.firstLinkProgramStop("ProgramRegion", stop) {
				return nil, stop
			}
		}
		// A program with generators may have a Program region (#8xcz03h), since no generator frame
		// can join one or reach a member by a road the cycle walk doesn't see:
		//  1. A frame has no captured cell: checkGeneratorBody stops a captured local and a nested
		//     function in a generator, and FrameEnvironment holds only captured locals
		//     (TestProgramRegionGeneratorCapturedLocalStops, TestProgramRegionGeneratorNestedFunctionStops).
		//  2. A generator's call is an ir.Call, which programAllocation never stamps, and
		//     go/compiler/native/emitter_generator.go adopts nothing, so no frame is adopted
		//     (go/tests/oracle's TestProgramRegionGeneratorsNotAdopted). A nested generator's call, or
		//     one written in place, is an ir.CallClosure through its carrier; a written-in-place one's
		//     carrier is the MakeClosure nestedGeneratorCall makes, never through programAllocation,
		//     and its function's type, a generator function's, which no slot holds, joins no
		//     ProgramTypes, so that carrier stays counted too (Memory on #qk8rztp S3b,
		//     TestProgramRegionGeneratorInPlaceNotAdopted). Its function would still join through a
		//     cell it captures, were that cell a member, which only a cycle through the cell makes it
		//     (selectProgramMembership's environment rule); no pin reaches one yet.
		//  3. No generator value reaches a slot: expression.go stops every value use but an Iterable<T>
		//     argument, and checkGeneratorRoads holds the lowered program to that
		//     (TestProgramRegionGeneratorStoredInFieldStops, TestProgramRegionGeneratorPushedIntoArrayStops,
		//     TestProgramRegionGeneratorHeldInLocalStops), and an Iterable<T> parameter one is
		//     passed into stays one for-of's alone (TestProgramRegionGeneratorParameterStoredInFieldStops,
		//     TestProgramRegionGeneratorParameterCapturedByClosureStops).
		// When a generator can be stored in a slot (#qk8rztp S2c-4), the cycle walk needs the frame's
		// links, and these pins are that work's done-when.
	}
	if plan != nil {
		if applyProgramMetadataError := lowering.applyProgramMetadata(plan); applyProgramMetadataError != nil {
			return nil, applyProgramMetadataError
		}
	}
	if len(ownershipQuery) > 0 && ownershipQuery[0] && lowering.hasMovedParallelMap {
		for _, transfer := range fresh.QueryOwnershipTransfers(lowering.result) {
			if transfer.Answer.Verdict != fresh.Proven {
				where := lowering.moveSites[transfer.Site-1]
				return nil, lowering.moveRefused(where, "whole reachable ownership is not proven (ownership query "+
					transfer.Answer.Verdict.String()+
					": "+
					fmt.Sprint(transfer.Answer.Evidence)+
					")")
			}
		}
	}
	if passError := lowering.checkUnionReferenceReads(); passError != nil || lowering.firstLinkTraps {
		if passError = lowering.firstLinkPass(
			"checkUnionReferenceReads",
			false,
			passError,
			lowering.checkUnionReferenceReads,
		); passError != nil {
			return nil, passError
		}
	}
	readiness(lowering.result)
	borrow(lowering.result)
	counters(lowering.result)
	// Last, once nothing more changes the program: its walk of the method tables is the one the
	// emitter reads too (ir.Program's MethodsNamed).
	if passError := lowering.voidDiscards(); passError != nil || lowering.firstLinkTraps {
		if passError = lowering.firstLinkPass(
			"voidDiscards",
			false,
			passError,
			lowering.voidDiscards,
		); passError != nil {
			return nil, passError
		}
	}
	if passError := lowering.checkInspectorDoomedContracts(); passError != nil || lowering.firstLinkTraps {
		if passError = lowering.firstLinkPass(
			"checkInspectorDoomedContracts",
			false,
			passError,
			lowering.checkInspectorDoomedContracts,
		); passError != nil {
			return nil, passError
		}
	}
	// After the last pass: no function reference is added past here, so every function a flow graph
	// took to never run must still be named by nothing (view_flow.go's runningFunctions).
	if passError := checkFlowLiveness(lowering.result, lowering.flowDead); passError != nil || lowering.firstLinkTraps {
		if passError = lowering.firstLinkPass(
			"checkFlowLiveness",
			false,
			passError,
			func() error { return checkFlowLiveness(lowering.result, lowering.flowDead) },
		); passError != nil {
			return nil, passError
		}
	}
	// Last, after every pass that lowers a body or makes IR: a write Rule C held at the view walk stops only
	// where its statement was lowered, and none is lowered past here (lowering_source_slot_certificate.go, #5qx6qv4).
	if passError := lowering.checkSourceSlotPending(); passError != nil || lowering.firstLinkTraps {
		if passError = lowering.firstLinkPass(
			"checkSourceSlotPending",
			false,
			passError,
			lowering.checkSourceSlotPending,
		); passError != nil {
			return nil, passError
		}
	}
	// Last, once nothing more makes IR: a function-value call keyed by a count target countTypeTargets saw no call of
	// would read no row, so one a pass after findCycles made stops here (lowering_count_types_reach.go, #wavembw).
	if passError := lowering.checkCountTargetsCalled(); passError != nil || lowering.firstLinkTraps {
		if passError = lowering.firstLinkPass(
			"checkCountTargetsCalled",
			false,
			passError,
			lowering.checkCountTargetsCalled,
		); passError != nil {
			return nil, passError
		}
	}
	// Once no pass builds or changes a view contract: each admission reads its fields' finished
	// contracts, and only the emitters read it (finishViewStaticsAdmitted).
	lowering.finishViewStaticsAdmitted()
	return lowering, nil
}
