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
	"github.com/system-inc/adamic/internal/buildlog"
	"github.com/system-inc/adamic/internal/flow"
	"github.com/system-inc/adamic/internal/fresh"
	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/load"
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
	// measurement only: a program lowered so is never a product, and cmd/adamic-firstlink is its one reader.
	// environmentOptions never sets it. Default off.
	FirstLinkTraps bool
}

// ModuleFormat is a module format a build can declare: what Node would run the program as, and so
// which of Node's module values it has. It's a build input, so internal/lowered's key holds it with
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
	defer buildlog.Phase("lower", time.Now())
	// Stage 0 checks single-threaded, so one checker answers for every file.
	typeChecker, release := program.Checker(callerContext, entry)
	defer release()
	if worker {
		// One call, never an else-if: stage3/census/scan-all's overlay marks every `if err := ...` in this file
		// as a pipeline phase by inserting a line before it, which an else-if can't take.
		var environmentType *checker.Type
		if environment != nil {
			environmentType = typeChecker.GetDeclaredTypeOfSymbol(environment)
		}
		if err := checkWorkerBindings(program, typeChecker, environmentType, nil); err != nil {
			return nil, err
		}
	}

	var plan *programMembership
	if options.ProgramRegion {
		discovery, err := lowerCheckedWithCycleTypes(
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
		if err != nil {
			return nil, err
		}
		plan = discovery.programPlan
	}
	built, err := lowerCheckedWithCycleTypes(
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
	if err != nil {
		return nil, err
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
	built, err := lowerWithElementKey(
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
		built, err = lowerWithElementKey(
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
	if err != nil {
		return built, err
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
) (built *lowering, err error) {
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
	defer func() { err = lowering.hostMemberPending(lowering.regexpServedPending(err)) }()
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
	modules, err := lowering.moduleOrder(entry)
	if err != nil {
		return nil, err
	}
	// Before any walk over the program's types, so a generic that instantiates itself deeper at each
	// level is refused where it's declared and no walk meets it (expansive_graph.go).
	if err := lowering.expansiveGenerics(modules); err != nil {
		return nil, err
	}
	// Before any view is made or any element read lowers, so every read is keyed by the whole program.
	if err := lowering.collectViewedElements(modules); err != nil {
		return nil, err
	}
	lowering.noteInheritance(modules)
	if err := lowering.enumInitialization(modules); err != nil {
		return nil, err
	}
	lowering.noteAccessorNames(modules)
	lowering.noteOmittedOptionals(modules)
	if err := lowering.namespaceInitialization(modules); err != nil {
		return nil, err
	}
	for _, module := range modules {
		if err := lowering.refuse(module); err != nil {
			return nil, err
		}
	}
	// Link every declaration before lowering any function body, including across back edges.
	var declarations []*ast.Node
	for _, module := range modules {
		declarations = append(declarations, module.Statements.Nodes...)
	}
	if err := lowering.declareModule(declarations); err != nil {
		return nil, err
	}
	if err := lowering.recordExports(entry); err != nil {
		return nil, err
	}
	for _, module := range modules {
		body, err := lowering.moduleStatements(module)
		if err != nil {
			return nil, err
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
	if err := lowering.checkOverloadVerdictCalls(modules); err != nil || lowering.firstLinkTraps {
		if err = lowering.firstLinkPass(
			"checkOverloadVerdictCalls",
			false,
			err,
			func() error { return lowering.checkOverloadVerdictCalls(modules) },
		); err != nil {
			return nil, err
		}
	}
	lowering.result.Main = append(lowering.forwarderValues, lowering.result.Main...)
	lowering.finishClassCalls()
	if err := lowering.finishWeakHeapReads(); err != nil || lowering.firstLinkTraps {
		if err = lowering.firstLinkPass("finishWeakHeapReads", true, err, lowering.finishWeakHeapReads); err != nil {
			return nil, err
		}
	}
	// Before certifySourceSlots and every stop: a recorded read a spread copy's stop would meet is read by name, and
	// every other is left as main lowers it (lowering_spread_accessor_reads.go, #vjvcnnj head 3).
	lowering.spreadAccessorReads()
	// Before the accessors' dispatchers: a read this makes checked can't go through a dispatcher's
	// unchecked fallback, which finishAccessors stops by asking CheckedField.
	if err := lowering.certifySourceSlots(); err != nil || lowering.firstLinkTraps {
		if err = lowering.firstLinkPass("certifySourceSlots", true, err, lowering.certifySourceSlots); err != nil {
			return nil, err
		}
	}
	// Before the accessors' dispatchers: in .a a spread whose type declares as a field a member a class
	// holds on its prototype is refused at the spread, ahead of the stop at its copy's read
	// (lowering_spread_prototype_members.go).
	if err := lowering.checkSpreadPrototypeMembers(modules); err != nil || lowering.firstLinkTraps {
		if err = lowering.firstLinkPass(
			"checkSpreadPrototypeMembers",
			false,
			err,
			func() error { return lowering.checkSpreadPrototypeMembers(modules) },
		); err != nil {
			return nil, err
		}
	}
	// Before finishAccessors, while a getter's or setter's read is still the ir.Property lowering made: a
	// read of a prototype member from a generic spread's copy stops (#y4gjeb8).
	if err := lowering.checkGenericSpreadCopyReads(); err != nil || lowering.firstLinkTraps {
		if err = lowering.firstLinkPass(
			"checkGenericSpreadCopyReads",
			false,
			err,
			lowering.checkGenericSpreadCopyReads,
		); err != nil {
			return nil, err
		}
	}
	if err := lowering.finishAccessors(); err != nil || lowering.firstLinkTraps {
		if err = lowering.firstLinkPass("finishAccessors", true, err, lowering.finishAccessors); err != nil {
			return nil, err
		}
	}
	lowering.finishToPrimitive()
	// Before exceptions: a view a generator feeds is rewritten into its dispatch here, and the
	// dispatch's steps are throws the fixed point must see, each its own generator's ResumeMayThrow.
	if err := lowering.checkIterableViews(); err != nil || lowering.firstLinkTraps {
		if err = lowering.firstLinkPass("checkIterableViews", true, err, lowering.checkIterableViews); err != nil {
			return nil, err
		}
	}
	if err := lowering.exceptions(); err != nil || lowering.firstLinkTraps {
		if err = lowering.firstLinkPass("exceptions", true, err, lowering.exceptions); err != nil {
			return nil, err
		}
	}
	if err := lowering.checkLibrarySpreads(modules); err != nil || lowering.firstLinkTraps {
		if err = lowering.firstLinkPass(
			"checkLibrarySpreads",
			false,
			err,
			func() error { return lowering.checkLibrarySpreads(modules) },
		); err != nil {
			return nil, err
		}
	}
	// All relations are recorded before judging whether a served method escapes as a value.
	if err := lowering.checkRegExpServedValues(); err != nil || lowering.firstLinkTraps {
		if err = lowering.firstLinkPass(
			"checkRegExpServedValues",
			false,
			err,
			lowering.checkRegExpServedValues,
		); err != nil {
			return nil, err
		}
	}
	if err := lowering.checkAccessorSpreads(); err != nil || lowering.firstLinkTraps {
		if err = lowering.firstLinkPass("checkAccessorSpreads", false, err, lowering.checkAccessorSpreads); err != nil {
			return nil, err
		}
	}
	if err := lowering.checkRecordGuardedReads(); err != nil || lowering.firstLinkTraps {
		if err = lowering.firstLinkPass(
			"checkRecordGuardedReads",
			false,
			err,
			lowering.checkRecordGuardedReads,
		); err != nil {
			return nil, err
		}
	}
	if err := lowering.checkDynamicKeyedGetters(); err != nil || lowering.firstLinkTraps {
		if err = lowering.firstLinkPass(
			"checkDynamicKeyedGetters",
			false,
			err,
			lowering.checkDynamicKeyedGetters,
		); err != nil {
			return nil, err
		}
	}
	if err := checkGeneratorRoads(lowering.result); err != nil || lowering.firstLinkTraps {
		if err = lowering.firstLinkPass(
			"checkGeneratorRoads",
			false,
			err,
			func() error { return checkGeneratorRoads(lowering.result) },
		); err != nil {
			return nil, err
		}
	}
	if err := flow.NormalizeAsync(lowering.result); err != nil || lowering.firstLinkTraps {
		var stop error
		if err != nil {
			where := entry.AsNode()
			var located *flow.AsyncError
			if errors.As(err, &located) && located.Site > 0 && located.Site <= len(lowering.asyncSites) {
				where = lowering.asyncSites[located.Site-1]
			}
			stop = &NotYet{Where: lowering.program.Where(where), What: err.Error()}
		}
		if err = lowering.firstLinkPass("NormalizeAsync", true, stop, nil); err != nil {
			return nil, err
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
	if err := lowering.findCycles(modules); err != nil || lowering.firstLinkTraps {
		if err = lowering.firstLinkPass(
			"findCycles",
			false,
			err,
			func() error { return lowering.findCycles(modules) },
		); err != nil {
			return nil, err
		}
	}
	if err := lowering.checkBoundArguments(); err != nil || lowering.firstLinkTraps {
		if err = lowering.firstLinkPass("checkBoundArguments", false, err, lowering.checkBoundArguments); err != nil {
			return nil, err
		}
	}
	if err := lowering.checkSlotWrites(); err != nil || lowering.firstLinkTraps {
		if err = lowering.firstLinkPass("checkSlotWrites", false, err, lowering.checkSlotWrites); err != nil {
			return nil, err
		}
	}
	// Once every checked view is made: no view puts a getter-bearing object, unread, at a type an enumeration
	// the accessor guard admitted reads (#1atvfp5).
	if err := lowering.checkEnumerationReachViews(); err != nil || lowering.firstLinkTraps {
		if err = lowering.firstLinkPass(
			"checkEnumerationReachViews",
			false,
			err,
			lowering.checkEnumerationReachViews,
		); err != nil {
			return nil, err
		}
	}
	// Once every checked view is made: no view puts a value stored as an array behind an arm Array.isArray's brand
	// decides, unread (#9z2ksv7).
	if err := lowering.checkArrayArmViews(); err != nil || lowering.firstLinkTraps {
		if err = lowering.firstLinkPass("checkArrayArmViews", false, err, lowering.checkArrayArmViews); err != nil {
			return nil, err
		}
	}
	// Each admitted allocator getter road, by the seal, the uses and the reach of every new it feeds (#837zjkt).
	if err := lowering.checkFunctionConstructorRoads(); err != nil || lowering.firstLinkTraps {
		if err = lowering.firstLinkPass(
			"checkFunctionConstructorRoads",
			false,
			err,
			lowering.checkFunctionConstructorRoads,
		); err != nil {
			return nil, err
		}
	}
	// Each built function constructor's instance laid by its construction window, once the program's exceptions
	// are known (#w8nanzw (B)).
	if err := lowering.layFunctionConstructorWindows(); err != nil || lowering.firstLinkTraps {
		if err = lowering.firstLinkPass(
			"layFunctionConstructorWindows",
			true,
			err,
			lowering.layFunctionConstructorWindows,
		); err != nil {
			return nil, err
		}
	}
	if err := lowering.checkCheckedPredicateParameters(modules); err != nil || lowering.firstLinkTraps {
		if err = lowering.firstLinkPass(
			"checkCheckedPredicateParameters",
			false,
			err,
			func() error { return lowering.checkCheckedPredicateParameters(modules) },
		); err != nil {
			return nil, err
		}
	}
	// After findCycles, whose lazy view rule keeps a checked view's read of an optional callable its own
	// stop, and after finishAccessors, whose dispatcher a presence test mustn't have become.
	if err := lowering.checkOptionalMemberPresence(); err != nil || lowering.firstLinkTraps {
		if err = lowering.firstLinkPass(
			"checkOptionalMemberPresence",
			false,
			err,
			lowering.checkOptionalMemberPresence,
		); err != nil {
			return nil, err
		}
	}
	if err := lowering.checkViewCopies(); err != nil || lowering.firstLinkTraps {
		if err = lowering.firstLinkPass("checkViewCopies", false, err, lowering.checkViewCopies); err != nil {
			return nil, err
		}
	}
	// Before checkViewWidenedReads weighs the views: a relation rule 3300 let cross that no lowering viewed
	// is refused in that rule's words, never read raw.
	if err := lowering.checkRelationViewsTaken(); err != nil || lowering.firstLinkTraps {
		if err = lowering.firstLinkPass(
			"checkRelationViewsTaken",
			false,
			err,
			lowering.checkRelationViewsTaken,
		); err != nil {
			return nil, err
		}
	}
	if err := lowering.checkViewWidenedReads(); err != nil || lowering.firstLinkTraps {
		if err = lowering.firstLinkPass(
			"checkViewWidenedReads",
			false,
			err,
			lowering.checkViewWidenedReads,
		); err != nil {
			return nil, err
		}
	}
	// Every road that reads an object operand's layout raw, by range_unions.go's table, where that operand
	// may be a range type's Union a NodeArray stands for (#hae423v, Lower's Must 2).
	if err := lowering.checkRangeUnionReads(); err != nil || lowering.firstLinkTraps {
		if err = lowering.firstLinkPass("checkRangeUnionReads", false, err, lowering.checkRangeUnionReads); err != nil {
			return nil, err
		}
	}
	if err := lowering.checkHostMemberWrites(); err != nil || lowering.firstLinkTraps {
		if err = lowering.firstLinkPass(
			"checkHostMemberWrites",
			false,
			err,
			lowering.checkHostMemberWrites,
		); err != nil {
			return nil, err
		}
	}
	if len(lowering.asyncPayloadFailures) > 0 {
		return nil, lowering.asyncPayloadFailures[0]
	}
	if err := lowering.checkPromiseConsumption(); err != nil || lowering.firstLinkTraps {
		if err = lowering.firstLinkPass(
			"checkPromiseConsumption",
			false,
			err,
			lowering.checkPromiseConsumption,
		); err != nil {
			return nil, err
		}
	}
	if err := lowering.checkViewLogicalWrites(); err != nil || lowering.firstLinkTraps {
		if err = lowering.firstLinkPass(
			"checkViewLogicalWrites",
			false,
			err,
			lowering.checkViewLogicalWrites,
		); err != nil {
			return nil, err
		}
	}
	// After findCycles, whose resolveCountTypes fills FunctionTypeTargets, the target set each closure call's
	// layout packs for: a spread through a function value is judged against every target its layout admits
	// (#wzr4atz).
	if err := lowering.checkClosureSpreadLayouts(); err != nil || lowering.firstLinkTraps {
		if err = lowering.firstLinkPass(
			"checkClosureSpreadLayouts",
			false,
			err,
			lowering.checkClosureSpreadLayouts,
		); err != nil {
			return nil, err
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
		//     internal/native/emitter_generator.go adopts nothing, so no frame is adopted
		//     (internal/oracle's TestProgramRegionGeneratorsNotAdopted). A nested generator's call, or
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
		if err := lowering.applyProgramMetadata(plan); err != nil {
			return nil, err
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
	if err := lowering.checkUnionReferenceReads(); err != nil || lowering.firstLinkTraps {
		if err = lowering.firstLinkPass(
			"checkUnionReferenceReads",
			false,
			err,
			lowering.checkUnionReferenceReads,
		); err != nil {
			return nil, err
		}
	}
	readiness(lowering.result)
	borrow(lowering.result)
	counters(lowering.result)
	// Last, once nothing more changes the program: its walk of the method tables is the one the
	// emitter reads too (ir.Program's MethodsNamed).
	if err := lowering.voidDiscards(); err != nil || lowering.firstLinkTraps {
		if err = lowering.firstLinkPass("voidDiscards", false, err, lowering.voidDiscards); err != nil {
			return nil, err
		}
	}
	if err := lowering.checkInspectorDoomedContracts(); err != nil || lowering.firstLinkTraps {
		if err = lowering.firstLinkPass(
			"checkInspectorDoomedContracts",
			false,
			err,
			lowering.checkInspectorDoomedContracts,
		); err != nil {
			return nil, err
		}
	}
	// After the last pass: no function reference is added past here, so every function a flow graph
	// took to never run must still be named by nothing (view_flow.go's runningFunctions).
	if err := checkFlowLiveness(lowering.result, lowering.flowDead); err != nil || lowering.firstLinkTraps {
		if err = lowering.firstLinkPass(
			"checkFlowLiveness",
			false,
			err,
			func() error { return checkFlowLiveness(lowering.result, lowering.flowDead) },
		); err != nil {
			return nil, err
		}
	}
	// Last, after every pass that lowers a body or makes IR: a write Rule C held at the view walk stops only
	// where its statement was lowered, and none is lowered past here (lowering_source_slot_certificate.go, #5qx6qv4).
	if err := lowering.checkSourceSlotPending(); err != nil || lowering.firstLinkTraps {
		if err = lowering.firstLinkPass(
			"checkSourceSlotPending",
			false,
			err,
			lowering.checkSourceSlotPending,
		); err != nil {
			return nil, err
		}
	}
	// Once no pass builds or changes a view contract: each admission reads its fields' finished
	// contracts, and only the emitters read it (finishViewStaticsAdmitted).
	lowering.finishViewStaticsAdmitted()
	return lowering, nil
}
