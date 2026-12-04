package native

import (
	"fmt"
	"github.com/system-inc/adamic/internal/buildlog"
	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/native_runtime"
	"sort"
	"strings"
	"time"
)

// mainLines is about the most lines of C main's top-level code is given in one function. clang -O2
// spends time superlinear in a function's size once it passes about 12,500 lines, and every module's
// top-level code runs in main, so a long main is cut into parts that main calls in order
// (docs/tsc-generated-c.md). A part can be longer only by holding one statement that is.
const mainLines = 4000

// longestLiteral is the longest string literal C11 promises to compile (5.2.4.1: 4,095 characters),
// which clang holds a program to under -pedantic. A longer string is written as bytes (cBytes).
const longestLiteral = 4095

// C is a program as one C translation unit, to be compiled with the runtime.
//
// Expressions are evaluated in JavaScript's order. Each one yields a C expression that stays valid
// to the end of its statement: a constant, a local nothing can change mid-statement, or a temporary.
// A global is copied before anything after it runs, since a call may change it. &&, || and ?: become
// real branches whenever their later operands have work to do, so what JavaScript doesn't evaluate,
// Adamic doesn't either.
//
// Every string reference is released exactly once. A string made mid-statement lives in a temporary
// released when the statement ends; a variable takes its own reference (retain) and gives it back
// when reassigned or when its scope ends, by break, continue or return included. Stage 0 pays a
// retain and a release on every assignment for that simplicity; removing them where they cancel is
// the memory model's work, measured against this.
func C(program *ir.Program) string { return cProgram(program, -1, mainLines) }

// EmitOptions say how to write a program's C: the build's Options, of which the emitter reads Debug and FirstLinkTraps
// alone, and the emitter's own knobs, which are no input of the runtime's archive and so stay out of its key.
type EmitOptions struct {
	// Options are the build's, the ones its C is compiled with.
	Options native_runtime.Options

	// LadderEveryStatement, for tests, writes a statement's throw checks as one ladder whenever it
	// has any, not only where the ladder is shorter than the checks in place (exceptions.go), so the
	// ladder's releases run on programs whose checks would otherwise be written in place. Only
	// CWithOptions reads it.
	LadderEveryStatement bool
}

// CWithOptions includes source metadata only for a debug build.
func CWithOptions(program *ir.Program, options EmitOptions) string {
	return cProgram(program, -1, mainLines, options)
}

// cProgram is every road from an ir.Program to C: C, CWithOptions, `WASI`, `WASIExports` and TSGoC through C. It
// panics on a program lowered in first-link trap mode unless its options set FirstLinkTraps, which only CWithOptions
// can, so such a program builds only through cmd/adamic-firstlink.
func cProgram(program *ir.Program, handler, lines int, options ...EmitOptions) string {
	if len(program.Traps) > 0 && (len(options) == 0 || !options[0].Options.FirstLinkTraps) {
		// Invariant: only cmd/adamic-firstlink lowers in trap mode (lower's Options.FirstLinkTraps), and it emits
		// through CWithOptions with FirstLinkTraps set.
		panic(fmt.Sprintf(
			"native: compiler bug: a first-link program, lowered in trap mode, builds only through cmd/adamic-firstlink (first trap: %s %s)",
			program.Traps[0].Site,
			program.Traps[0].Reason,
		))
	}
	// The emit phase's line on $ADAMIC_BUILD_LOG, once a program: a split build divides this one translation unit after
	// it's emitted (splitC), so a program in units still emits here once.
	defer buildlog.Phase("emit", time.Now())
	emitter := &emitter{program: program}
	if len(options) > 0 {
		emitter.debug = options[0].Options.Debug
		emitter.ladderEveryStatement = options[0].LadderEveryStatement
	}
	// Suspension ownership is decided by function, not by program (#kha2ea0): each plan leaves out the
	// bodies of functions that suspend (Function.Suspends), whose locals live in frame cells its entries
	// can't name, and a suspending callee's parameters escape. A program holding a timer or a Promise
	// keeps its regions, reuse and element borrows everywhere else.
	elementBorrows, lending := planElementBorrows(program)
	emitter.elementBorrows = elementBorrows
	emitter.reuse = planReuse(program, lending)
	emitter.regions = planRegions(program)
	var builder strings.Builder
	regexCallbacks, nodeHost := false, false
	// A void call whose targets are Unknown or disagree reads the closure's discard, which only a
	// program that makes a closure returning a reference needs: anywhere else every closure's is nothing.
	flaggedDiscard, referenceClosure := false, false
	walkExpressions(program, func(expression ir.Expression) {
		switch call := expression.(type) {
		case ir.RegExpCall:
			regexCallbacks = regexCallbacks || call.Replacement != nil
		case ir.NodeFSFile:
			nodeHost = nodeHost ||
				strings.HasPrefix(call.Operation, "host_") ||
				call.Operation == "mkdtemp" ||
				call.Operation == "rm"
			if call.Operation == "set_timeout" {
				// The provider calls a timeout's callback through its thunk as a void call.
				flaggedDiscard = flaggedDiscard || program.ClosureDiscard(
					ir.CallClosure{Closure: call.Arguments[0], FunctionType: call.CallbackType},
				) == ir.DiscardFlagged
			}
			if call.Operation == "host_watch" {
				// The runtime calls a watcher's listener as a void call whose target it can't know, and the
				// watcher's on is a closure the runtime makes, whose watcher comes back owned (node_fs_watch_impl.h).
				flaggedDiscard, referenceClosure = true, true
			}
		case ir.CallClosure:
			flaggedDiscard = flaggedDiscard || call.Returns == 0 && program.ClosureDiscard(call) == ir.DiscardFlagged
		case ir.ArrayVisit:
			flaggedDiscard = flaggedDiscard ||
				call.Method == "forEach" && call.Returns == 0 && program.ClosureDiscard(call) == ir.DiscardFlagged
		case ir.MapForEach:
			flaggedDiscard = flaggedDiscard || call.Returns == 0 && program.ClosureDiscard(call) == ir.DiscardFlagged
		case ir.BoundClosure:
			referenceClosure = referenceClosure || program.Functions[call.Function].Returns.IsReference()
		case ir.MakeClosure:
			referenceClosure = referenceClosure || program.Functions[call.Function].Returns.IsReference()
		case ir.CollectionIterator:
			// Its next is a closure the runtime makes, whose IteratorResult comes back owned (map_set.c).
			referenceClosure = true
		}
	})
	emitter.closureDiscards = flaggedDiscard && referenceClosure
	if regexCallbacks {
		builder.WriteString("#define ADAMIC_REGEXP_REPLACE_CALLBACK 1\n")
	}
	if nodeHost {
		builder.WriteString("#define ADAMIC_NODE_HOST 1\n")
	}
	if program.ClosureReceiversNeeded() {
		builder.WriteString("#define ADAMIC_CLOSURE_RECEIVERS 1\n")
	}
	if program.CanonicalClosuresNeeded() || program.HasAsync() || program.HasGenerators() {
		builder.WriteString("#define ADAMIC_CANONICAL_CLOSURES 1\n")
	}
	if program.ClosureConventionNeeded() {
		builder.WriteString("#define ADAMIC_CLOSURE_CONVENTION 1\n")
	}
	if emitter.closureDiscards {
		builder.WriteString("#define ADAMIC_CLOSURE_DISCARDS 1\n")
	}
	fmt.Fprintf(
		&builder,
		"// Generated by adamic from %s. Do not edit.\n\n#include \"adamic.h\"\n\n#include <math.h>\n#include <stdbool.h>\n\n",
		program.Source,
	)
	if program.HasPromises() {
		builder.WriteString("#include \"async.h\"\n#include <string.h>\n")
	}
	if program.HasGenerators() {
		builder.WriteString("#include \"generator.h\"\n")
	}
	builder.WriteString(appleInclude(program))
	seenStrings := map[string]bool{}
	for _, value := range program.Strings {
		if seenStrings[value] {
			continue
		}
		seenStrings[value] = true
		if len(value) <= longestLiteral {
			fmt.Fprintf(
				&builder,
				"static adamic_string %s = ADAMIC_STRING_UNITS(%s, %d);\n",
				stringName(value),
				cLiteral(value),
				utf16Units(value),
			)
			continue
		}
		// Longer than a C string literal may be under -pedantic: its bytes as an array instead.
		fmt.Fprintf(
			&builder,
			"static const unsigned char %s_bytes[%d] = {%s};\n",
			stringName(value),
			len(value),
			cBytes(value),
		)
		fmt.Fprintf(
			&builder,
			"static adamic_string %s = ADAMIC_STRING_BYTES_UNITS(%s_bytes, %d, %d);\n",
			stringName(value),
			stringName(value),
			len(value),
			utf16Units(value),
		)
	}
	if len(program.Strings) > 0 {
		builder.WriteString("\n")
	}

	seenRegexps := map[string]bool{}
	for index := range program.Regexps {
		name := emitter.regexName(index)
		if !seenRegexps[name] {
			builder.WriteString(emitter.regexDeclarations(index))
			seenRegexps[name] = true
		}
	}
	globals := false
	for index, local := range program.Locals {
		if !local.Global {
			continue
		}
		globals = true
		fmt.Fprintf(
			&builder,
			"static %s %s = %s;\n",
			cType(local.Type),
			emitter.localName(index),
			zeroInitializer(local.Type),
		)
		fmt.Fprintf(&builder, "static bool %s = false;\n", emitter.readyName(index))
		if local.Uninitialized {
			fmt.Fprintf(&builder, "static bool %s_declared = false;\n", emitter.readyName(index))
		}
	}
	if globals {
		builder.WriteString("\n")
	}

	// Bodies first: the shapes and field caches they use are found while they're emitted.
	bodies := strings.Builder{}
	emittedBodies := map[string]string{}
	for index, function := range program.Functions {
		// A suspending function has no region version, so it's emitted as the heap one, whatever
		// version of a fresh function was emitted before it (#kha2ea0: Worker.allocate's region version
		// left this set, and async_methods' Worker.work was named and signed as a region version).
		emitter.inRegion = false
		if function.Async {
			emitter.resetCounters()
			bodies.WriteString(emitter.asyncFunction(index))
			continue
		}
		if function.Generator {
			emitter.resetCounters()
			bodies.WriteString(emitter.generatorFunction(index))
			continue
		}
		for _, inRegion := range emitter.regionVariants(index) {
			emitter.inRegion = inRegion
			emitter.resetCounters()
			signature := emitter.signature(index)
			emitter.indent = 1
			emitter.functionIndex = index
			if function.Foreign != nil {
				emitter.foreignBody(function)
			} else {
				emitter.functionBody(function)
			}
			body := emitter.out.String()
			emitter.out.Reset()
			name := emitter.functionName(index)
			if inRegion {
				name = emitter.regionFunctionName(index)
			}
			definition := "static " + signature + " {\n" + body + "}\n\n"
			if previous, found := emittedBodies[name]; found {
				if previous != definition {
					// Invariant: a stable symbol names one source declaration, and functionBody's stack panic names
					// the declaration, not the instance, so every instance sharing the symbol emits one body.
					panic("native: conflicting definitions for stable symbol " + name)
				}
			} else {
				emittedBodies[name] = definition
				fmt.Fprintf(&bodies, "// adamic-module %q\n", function.Source.Module)
				bodies.WriteString(definition)
			}
		}
	}
	emitter.inRegion = false
	emitter.resetCounters()
	emitter.indent = 1
	emitter.asyncMain()
	var statements []string
	// Promise mains keep their scheduler and root lifetime in one frame.
	// An explicit main-parts limit retains the existing unoutlined comparison path.
	if emitter.debug || program.HasPromises() || lines != mainLines {
		statements = emitter.unoutlinedModuleMain()
	} else {
		bodies.WriteString(emitter.moduleMain())
		statements = []string{emitter.out.String()}
		emitter.out.Reset()
	}
	var parts []string
	if program.HasPromises() {
		if program.AsyncEntry == 0 {
			statements = append(statements, "\tadamic_async_run();\n")
		}
		parts = []string{strings.Join(statements, "")}
	} else {
		parts = mainParts(statements, lines)
	}
	if emitter.debug {
		for index := range parts {
			parts[index] += "\t" + sourceLineReset + "\n"
		}
	}
	partNames := make([]string, len(parts))
	definedParts := map[string]bool{}
	if len(parts) > 1 {
		for index, part := range parts {
			partNames[index] = stableName("adamic_main", program.Source, program.Source+"/"+part)
			if !definedParts[partNames[index]] {
				fmt.Fprintf(&bodies, "static void %s(void) {\n%s}\n\n", partNames[index], part)
				definedParts[partNames[index]] = true
			}
		}
	}
	bodies.WriteString("int main(int argc, char **argv) {\n")
	bodies.WriteString("\tadamic_start(argc, argv);\n")
	if len(parts) > 1 {
		for _, name := range partNames {
			fmt.Fprintf(&bodies, "\t%s();\n", name)
		}
	} else {
		bodies.WriteString(parts[0])
	}
	if handler < 0 {
		emitter.releaseGlobals()
	}
	bodies.WriteString(emitter.out.String())
	emitter.out.Reset()
	if emitter.debug {
		bodies.WriteString(sourceLineReset + "\n")
	}
	bodies.WriteString("\treturn adamic_host_exit_status();\n}\n")
	if handler >= 0 {
		bodies.WriteString(emitter.requestAbi(handler))
	}

	for index := range program.Functions {
		for _, inRegion := range emitter.regionVariants(index) {
			emitter.inRegion = inRegion
			if program.Functions[index].Closure {
				shape := "adamic_code_function"
				if program.PackedCountNeeded(index) {
					shape = "adamic_counted_code_function"
				}
				fmt.Fprintf(&builder, "static %s %s;\n", shape, emitter.functionName(index))
			} else {
				fmt.Fprintf(&builder, "static %s;\n", emitter.signature(index))
			}
		}
	}
	emitter.inRegion = false
	if len(program.Functions) > 0 {
		builder.WriteString("\n")
	}
	emitter.prepareClassShapes()
	// After the prototypes: a sort's comparator adapter calls one of the program's functions.
	for _, declaration := range emitter.declarations {
		builder.WriteString(declaration)
		builder.WriteString("\n")
	}
	if len(emitter.declarations) > 0 {
		builder.WriteString("\n")
	}
	emitter.classDeclarations(&builder)
	builder.WriteString(strings.Replace(
		bodies.String(),
		"\tadamic_start(argc, argv);\n",
		"\tadamic_start(argc, argv);\n"+emitter.shapeChecks(),
		1,
	))
	return unmarked(resolveSourceLines(builder.String(), "main.c"))
}

// mainParts groups main's statements, each one top-level statement's C (the last what main's scope
// releases at its end), into parts of about lines lines, in order. A cut falls only between two
// statements that share no name either one declares: a local, a temporary or a label lives in the
// function that declares it, so one used past a cut would leave the part after it without it. Every
// statement's own names are within it, its temporaries released where it ends, except what main's
// scope holds, which the last statement releases, so that keeps whatever holds it in the last part.
// main's own parameters stay in main: a statement that reads them is never cut away.
func mainParts(statements []string, lines int) []string {
	total := 0
	for _, statement := range statements {
		total += strings.Count(statement, "\n")
	}
	if total <= lines {
		return []string{strings.Join(statements, "")}
	}
	// declared is the statement each name is declared in, first and last the first and last
	// statements that use each identifier.
	declared, first, last := map[string]int{}, map[string]int{}, map[string]int{}
	for index, statement := range statements {
		for _, line := range strings.Split(statement, "\n") {
			tokens, cTokensError := cTokens(line)
			if cTokensError != nil {
				// A literal or comment that spans lines isn't what the emitter writes: no cut.
				return []string{strings.Join(statements, "")}
			}
			for _, token := range tokens {
				if !identifierByte(token.text[0]) {
					continue
				}
				if _, seen := first[token.text]; !seen {
					first[token.text] = index
				}
				last[token.text] = index
				if _, seen := declared[token.text]; !seen && emittedLocal(token.text) {
					declared[token.text] = index
				}
			}
			if name := declaredName(line, tokens); name != "" {
				if _, seen := declared[name]; !seen {
					declared[name] = index
				}
			}
		}
	}
	// A name's span opens where it's first used, which only reaches back further than its
	// declaration for a label a goto names before it (adamic_done_N and its kin), whose own
	// statement would otherwise start the span and let a cut fall between the goto and the label.
	for name := range declared {
		declared[name] = first[name]
	}
	if _, read := last["argc"]; read {
		return []string{strings.Join(statements, "")}
	}
	if _, read := last["argv"]; read {
		return []string{strings.Join(statements, "")}
	}
	// held[index] says a name declared at or before statement index is used after it: each name
	// opens a span where it's declared and closes it where it's last used.
	spans := make([]int, len(statements)+1)
	for name, first := range declared {
		if last[name] > first {
			spans[first]++
			spans[last[name]]--
		}
	}
	held := make([]bool, len(statements))
	for index, open := 0, 0; index < len(statements); index++ {
		open += spans[index]
		held[index] = open > 0
	}
	parts := []string{}
	var part strings.Builder
	partLines := 0
	for index, statement := range statements {
		if statement == "" {
			continue
		}
		count := strings.Count(statement, "\n")
		if partLines > 0 && partLines+count > lines && !held[index-1] {
			parts = append(parts, part.String())
			part.Reset()
			partLines = 0
		}
		part.WriteString(statement)
		partLines += count
	}
	return append(parts, part.String())
}

// emittedLocal says a name is one the emitter gives only a function's own C variables: a temporary
// (labels among them) or a local that isn't a global. Each is unique in the program, so wherever it's
// first seen in main is where main declares it, however deep.
func emittedLocal(name string) bool {
	return strings.HasPrefix(name, "adamic_temporary_") || strings.HasPrefix(name, "adamic_local_")
}

// declaredName is the name a line of main declares, or "": a label (`name:;`, how the emitter writes
// every one), or a declaration at main's own depth, a type then the name, then `=`, `;` or `[`. A
// line that isn't a declaration may read as one (`return x;`), which only keeps a cut from falling
// where x is used on both sides of it.
func declaredName(line string, tokens []cToken) string {
	if len(tokens) == 3 && tokens[1].text == ":" && tokens[2].text == ";" && identifierByte(tokens[0].text[0]) {
		return tokens[0].text
	}
	for index, token := range tokens {
		switch token.text {
		case "(":
			return ""
		case "=", ";", "[":
			if index < 2 || !identifierByte(tokens[0].text[0]) || !identifierByte(tokens[index-1].text[0]) {
				return ""
			}
			if before := tokens[index-2].text; before != "*" && !identifierByte(before[0]) {
				return ""
			}
			if !strings.HasPrefix(line, "\t") || strings.HasPrefix(line, "\t\t") {
				// Inside a statement's own braces: its scope ends with it.
				return ""
			}
			return tokens[index-1].text
		}
	}
	return ""
}

// cBytes is a string's bytes as an array initializer, as many as it has, with no terminator.
func cBytes(value string) string {
	var builder strings.Builder
	for index := 0; index < len(value); index++ {
		if index > 0 {
			builder.WriteString(",")
			if index%32 == 0 {
				builder.WriteString("\n\t")
			}
		}
		fmt.Fprintf(&builder, "%d", value[index])
	}
	return builder.String()
}

type emitter struct {
	debug             bool
	counterModes      map[int]bool
	doubleCounterPath bool
	// objectMetadata holds program-wide facts for this emission, never another program.
	objectMetadata *objectMetadataNeeds
	program        *ir.Program
	out            strings.Builder
	indent         int

	// closureDiscards is ADAMIC_CLOSURE_DISCARDS: every closure made says how a void call lets go of
	// its result, for the calls whose targets are Unknown (discard).
	closureDiscards bool

	// reuse is where objects are reused in place (reuse.go), at names the statement being emitted,
	// where it stands in its slice, and taking is the spread whose replaced fields are being
	// evaluated, if any.
	reuse  *reusePlan
	at     *ir.Statement
	taking *taking

	// regions is where values are allocated in a statement's region (region.go). functionIndex is
	// the function being emitted, inRegion whether it's the version of a fresh function that makes
	// its result in a region, regionValues the C names of values known to be in one, statementRegion the C name of the
	// region of the statement being emitted, if it has one, regionCallDepth and regionCallArgument the depth of the
	// call a parent hands a region and that region, and regionLiteralDepth the depth of the object literal a fresh
	// function's return allocates in its region.
	regions            *regionPlan
	elementBorrows     map[*ir.Statement]bool
	mostlyNull         map[string]bool
	functionIndex      int
	inRegion           bool
	regionValues       map[string]bool
	statementRegion    string
	regionCallDepth    int
	regionCallArgument string
	regionLiteralDepth int

	// depth is how deep value is in the expression being emitted, lendAt the depth whose reads a
	// consumer lends without a count, lendable whether the expression being evaluated is one of
	// them, self whether its own value was lent, and lent whether one of the current expression's
	// operands was (borrow.go).
	depth    int
	lendAt   int
	lendable bool
	self     bool
	lent     bool

	// temporaries counts the C temporaries made so far, for unique names.
	temporaries int
	caches      int
	mainModule  string

	// owned is the string temporaries the statement being emitted releases when it ends.
	owned []string

	// scopes holds, innermost last, the references (C names) each open scope releases when it ends.
	scopes [][]string

	// loops holds, innermost last, each open loop's scope depth and continue label, and whether
	// anything jumps to that label.
	loops []*loop

	// breakables holds, innermost last, each open loop or switch and its cleanup depth.
	breakables []*breakable

	// declarations are file-scope lines the bodies need: object shapes and field caches.
	declarations          []string
	generatedDeclarations map[string]bool
	functionNames         map[int]string
	localNames            map[int]string

	// shapes names each object layout already declared, by its fields.
	shapes map[string]string
	// thunks are the methods whose adamic_method is declared (methodThunk).
	thunks map[string]bool

	// fieldOffsets proves uniform named slots across the program (fields.go), and uniformShapes holds, by
	// name, the literal layouts a uniform slot's shape guard compares with (literalShapesHolding).
	fieldOffsets  map[string]int
	uniformShapes map[string][]string

	// initialized is every global main declares, in the order their declarations run: modules in
	// ECMAScript's order, and each module's from the top.
	initialized []int

	// handlers are the tries open in the function being emitted, innermost last, and outerOwned what
	// the statement owned outside each aside being emitted (exceptions.go).
	handlers   []*handler
	outerOwned [][]string

	// asides is each aside being emitted's scope, innermost last (asideWith).
	asides []asideScope

	// ladder is the checks of the statement being emitted, which may share one way out
	// (exceptions.go), or nil where a check is written in place.
	ladder *ladder
	// ladders counts the ladders opened, each one's serial.
	ladders int
	// ladderEveryStatement is EmitOptions.LadderEveryStatement.
	ladderEveryStatement bool

	// function is the function being emitted, and functionDepth the scope depth its body starts at.
	asyncSlots    map[int]int
	asyncBorrows  map[int]bool
	asyncHandler  string
	function      *ir.Function
	functionDepth int

	// closes are the C names of the locals an iterable view's dispatch holds (ir.Block's Closes):
	// releaseScopes closes each before letting go of it, at every way out of its block.
	closes            map[string]bool
	foreignPrototypes map[string]string
	blockTypes        map[string]string
	delegateClasses   map[string]bool
}

func (nativeEmitter *emitter) line(format string, arguments ...any) {
	nativeEmitter.out.WriteString(strings.Repeat("\t", nativeEmitter.indent))
	fmt.Fprintf(&nativeEmitter.out, format, arguments...)
	nativeEmitter.out.WriteString("\n")
}

func (nativeEmitter *emitter) temporary() string {
	nativeEmitter.temporaries++
	if nativeEmitter.function != nil {
		owner := nativeEmitter.functionName(nativeEmitter.functionIndex)
		if nativeEmitter.inRegion {
			owner = nativeEmitter.regionFunctionName(nativeEmitter.functionIndex)
		}
		return fmt.Sprintf("adamic_temporary_%s_%d", stableName("body", "", owner), nativeEmitter.temporaries)
	}
	if nativeEmitter.mainModule != "" {
		return fmt.Sprintf("adamic_temporary_%s_%d", nativeEmitter.mainModule, nativeEmitter.temporaries)
	}
	return fmt.Sprintf("adamic_temporary_%d", nativeEmitter.temporaries)
}

// utf16Units is a literal's length in UTF-16 units, counted as the runtime counts it
// (string_index.c's adamic_string_units): a four-byte UTF-8 sequence is two units, any other one.
func utf16Units(value string) int {
	units := 0
	for offset := 0; offset < len(value); {
		lead := value[offset]
		size := 4
		switch {
		case lead < 0x80:
			size = 1
		case lead < 0xe0:
			size = 2
		case lead < 0xf0:
			size = 3
		}
		if size == 4 {
			units += 2
		} else {
			units++
		}
		offset += size
	}
	return units
}

// Iterate actual declared names: later identity work may give shapes nonnumeric names.
func (nativeEmitter *emitter) shapeChecks() string {
	names := nativeEmitter.regexpShapeNames()
	for _, name := range nativeEmitter.shapes {
		names = append(names, name)
	}
	sort.Strings(names)
	var checks strings.Builder
	checks.WriteString("#ifdef ADAMIC_COUNT\n")
	for _, name := range names {
		fmt.Fprintf(&checks, "\tadamic_shape_check(&%s);\n", name)
	}
	checks.WriteString("#endif\n")
	return checks.String()
}

// unoutlinedModuleMain retains one scope and the original initialization order. Module
// boundaries only change the source of printed names, never cleanup behavior.
func (nativeEmitter *emitter) unoutlinedModuleMain() []string {
	var statements []string
	prefix := len(nativeEmitter.program.Main)
	for _, module := range nativeEmitter.program.MainModules {
		prefix -= module.Statements
	}
	starts := map[int]string{}
	if len(nativeEmitter.program.MainModules) > 0 {
		starts[0] = ""
	}
	offset := prefix
	for _, module := range nativeEmitter.program.MainModules {
		if module.Statements > 0 {
			starts[offset] = module.Module
		}
		offset += module.Statements
	}
	nativeEmitter.scopes = append(nativeEmitter.scopes, nil)
	for index := range nativeEmitter.program.Main {
		if module, ok := starts[index]; ok {
			nativeEmitter.resetCounters()
			readable := module
			if len(readable) > 40 {
				readable = readable[:40]
			}
			nativeEmitter.mainModule = stableName("module", readable, module)
			nativeEmitter.line("// adamic-module %q", module)
		}
		nativeEmitter.statementAt(&nativeEmitter.program.Main[index])
		if nativeEmitter.debug {
			if _, marker := nativeEmitter.program.Main[index].(ir.SourceLine); marker {
				continue
			}
		}
		statements = append(statements, nativeEmitter.out.String())
		nativeEmitter.out.Reset()
	}
	nativeEmitter.releaseScopes(len(nativeEmitter.scopes) - 1)
	nativeEmitter.scopes = nativeEmitter.scopes[:len(nativeEmitter.scopes)-1]
	nativeEmitter.mainModule = ""
	statements = append(statements, nativeEmitter.out.String())
	nativeEmitter.out.Reset()
	return statements
}

// Printed temporary names belong to one emitted body, including region variants.
// Region facts use those names, so they must end with the same body.
func (nativeEmitter *emitter) resetCounters() {
	nativeEmitter.temporaries = 0
	nativeEmitter.caches = 0
	nativeEmitter.regionValues = map[string]bool{}
}
