package native

import (
	"fmt"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/internal/build_log"
	"strings"
	"time"
)

// mainLines is about the most lines of C main's top-level code is given in one function. clang -O2
// spends time superlinear in a function's size once it passes about 12,500 lines, and every module's
// top-level code runs in main, so a long main is cut into parts that main calls in order
// (documentation/tsc-generated-c.md at be7c1258). A part can be longer only by holding one statement that is.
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
	// has any, not only where the ladder is shorter than the checks in place (emitter_exceptions.go), so the
	// ladder's releases run on programs whose checks would otherwise be written in place. Only
	// CWithOptions reads it.
	LadderEveryStatement bool

	// UnguardedFieldReads, for tests, writes every field read held as a union as its slot alone, so what
	// the guard costs and changes can be read beside it (emitter_held_field_reads.go). Only CWithOptions reads it.
	UnguardedFieldReads bool
}

// CWithOptions includes source metadata only for a debug build.
func CWithOptions(program *ir.Program, options EmitOptions) string {
	return cProgram(program, -1, mainLines, options)
}

// cProgram is every road from an ir.Program to C: C, CWithOptions, Wasi, WasiExports and TsGoC through C. It
// panics on a program lowered in first-link trap mode unless its options set FirstLinkTraps, which only CWithOptions
// can, so such a program builds only through go/command/adamic_first_link.
func cProgram(program *ir.Program, handler, lines int, options ...EmitOptions) string {
	if len(program.Traps) > 0 && (len(options) == 0 || !options[0].Options.FirstLinkTraps) {
		// Invariant: only go/command/adamic_first_link lowers in trap mode (lower's Options.FirstLinkTraps), and it
		// emits through CWithOptions with FirstLinkTraps set.
		panic(fmt.Sprintf(
			"native: compiler bug: a first-link program, lowered in trap mode, builds only through go/command/adamic_first_link (first trap: %s %s)",
			program.Traps[0].Site,
			program.Traps[0].Reason,
		))
	}
	// The emit phase's line on $ADAMIC_BUILD_LOG, once a program: a split build divides this one translation unit after
	// it's emitted (splitC), so a program in units still emits here once.
	defer build_log.Phase("emit", time.Now())
	emitter := &emitter{program: program}
	if len(options) > 0 {
		emitter.debug = options[0].Options.Debug
		emitter.ladderEveryStatement = options[0].LadderEveryStatement
		emitter.unguardedFieldReads = options[0].UnguardedFieldReads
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
		case ir.NodeFsFile:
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
		default:
			// Every other expression needs no regexp callback, node host or closure discard support.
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
	// A helper the compiler makes once for each place that needs one goes by one symbol for all its copies.
	copies := map[string]int{}
	for index, function := range program.Functions {
		if function.Source.Module == "" {
			copies[emitter.functionName(index)]++
		}
	}
	for index, function := range program.Functions {
		// A suspending function has no region version, so it's emitted as the heap one, whatever
		// version of a fresh function was emitted before it (#kha2ea0: Worker.allocate's region version
		// left this set, and async_methods' Worker.work was named and signed as a region version).
		emitter.inRegion = false
		// Copies under one symbol have to stay one body, so their guards name no site (emitter_held_field_reads.go).
		emitter.sharedBody = function.Source.Module == "" && copies[emitter.functionName(index)] > 1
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
	emitter.inRegion, emitter.sharedBody = false, false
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
	definedParts := map[string]string{}
	if len(parts) > 1 {
		for index, part := range parts {
			// A part is named by its C with each mark read as its slot, so no mark changes a name. Parts that are
			// alike only that way are told apart by their marks.
			partNames[index] = stableName("adamic_main", program.Source, program.Source+"/"+emitter.slotsAlone(part))
			if defined, found := definedParts[partNames[index]]; found && defined != part {
				partNames[index] = stableName("adamic_main", program.Source, program.Source+"/"+part)
			}
			if _, found := definedParts[partNames[index]]; !found {
				fmt.Fprintf(&bodies, "static void %s(void) {\n%s}\n\n", partNames[index], part)
				definedParts[partNames[index]] = part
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

	// One prototype per C name, as the bodies above are written once per name: the library helpers a
	// call site each makes (charAt, substring) are several IR functions under one stable name, and a
	// split build reads every static prototype as a definition, so a second one is a duplicate.
	prototypes := map[string]string{}
	for index := range program.Functions {
		for _, inRegion := range emitter.regionVariants(index) {
			emitter.inRegion = inRegion
			var name string
			var prototype string
			if program.Functions[index].Closure {
				shape := "adamic_code_function"
				if program.PackedCountNeeded(index) {
					shape = "adamic_counted_code_function"
				}
				name = emitter.functionName(index)
				prototype = fmt.Sprintf("static %s %s;\n", shape, name)
			} else {
				name = emitter.functionName(index)
				if inRegion {
					name = emitter.regionFunctionName(index)
				}
				prototype = fmt.Sprintf("static %s;\n", emitter.signature(index))
			}
			if previous, found := prototypes[name]; found {
				if previous != prototype {
					// Invariant: a prototype says only what its signature says (a closure's shape follows
					// PackedCountNeeded, as its signature's count does). The bodies loop above has already held
					// every definition, signature included, to one per stable symbol, except an async or generator
					// function's, whose symbol names one source declaration and so one signature.
					panic("native: conflicting prototypes for stable symbol " + name)
				}
				continue
			}
			prototypes[name] = prototype
			builder.WriteString(prototype)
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
	return unmarked(resolveSourceLines(emitter.settleHeldReads(builder.String()), "main.c"))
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
