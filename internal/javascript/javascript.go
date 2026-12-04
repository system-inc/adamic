// Package javascript compiles Adamic's IR to JavaScript: the second backend, and half of the oracle.
//
// It mirrors the native backend's model rather than borrowing JavaScript's: a captured variable is an
// explicit cell, a closure is its code and its cells, a global is checked against the temporal dead
// zone by the same ready flag. That makes it a test of the IR itself. If lowering got a capture, an
// evaluation order or a scope wrong, this program's output differs from Node running the source, with
// nothing of C involved. Counting references has no meaning here, so it's the one thing left out.
//
// It also carries every check the compiler inserts, the same ones native does, which is what lets the
// oracle hold a program whose checks fire: there, Node running the source doesn't have them.
package javascript

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/system-inc/adamic/internal/ir"
)

// JavaScript is a program as one JavaScript module, importing panic and the functions that read and
// write files from 'adamic'.
func JavaScript(program *ir.Program) string {
	return JavaScriptWith(program, Options{})
}

// Options adds to what JavaScript emits, for tests that watch a program run. The zero value adds
// nothing.
type Options struct {
	// ModuleExports exposes the entry module's functions under their source names.
	ModuleExports bool
	// RuntimeImport replaces 'adamic'; empty keeps the ordinary backend contract.
	RuntimeImport string
	// ExternalFunctions replaces a definition with a call to an imported JS function.
	ExternalFunctions map[int]string

	// Mark, when set, is called for each point internal/flow's graph has an instruction for: a
	// statement (by its address in its slice) and a part of it, as flow.Instruction.Part numbers them.
	// The JavaScript expression it returns is evaluated each time the program reaches that point,
	// just before the point itself runs.
	Mark func(at *ir.Statement, part int) string

	// Enter and Leave, when set, are JavaScript expressions evaluated as each call of a function
	// starts and as it ends, however it ends short of a panic.
	Enter           func(function int) string
	Leave           func(function int) string
	Suspend, Resume func() string

	// FirstLinkTraps lets a program lowered in first-link trap mode (lower's Options.FirstLinkTraps, the
	// same name on purpose, so its one-door test guards this one too) be emitted. Without it, a program
	// whose Traps isn't empty is refused: it's measurement, never a product.
	FirstLinkTraps bool
}

// calleeLookup opens adamicCallee, the runtime's lookup of object.name(...) through an interface, up to the
// point where each caller says how the function it found is called.
const calleeLookup = "const adamicCallee = (object, name, own = Object.hasOwn(object, name), slot = []) => { const fn = slot.length ? slot[0] : adamicMethodSlot(object, name, own); "

// checkedCalleeRuntime is a narrowed o.m()'s or an asserted o.m!()'s lookup (ir.MethodCallee): check
// is the call's, made on what adamicCallee finds, the object's own field, else its class's method,
// before adamicCallee makes the call's callee of it. Only a program with such a call carries it.
const checkedCalleeRuntime = "const adamicCheckedCallee = (object, name, check) => { const own = Object.hasOwn(object, name); const fn = adamicMethodSlot(object, name, own); check(fn); return adamicCallee(object, name, own, [fn]); };\n"

// narrowedAwayMessage is native's (internal/native), word for word: the checks are the same on both sides.
const narrowedAwayMessage = "undefined where the checker narrowed it away: a call since the narrowing put it back"

// stackOverflowMessage is the terminal guard in internal/native_runtime/c/stack.c.
const stackOverflowMessage = "RangeError: Maximum call stack size exceeded"

// JavaScriptWith is JavaScript with options. It panics on a program lowered in first-link trap mode unless
// options.FirstLinkTraps is set, so such a program builds only through cmd/adamic-firstlink.
func JavaScriptWith(program *ir.Program, options Options) string {
	if len(program.Traps) > 0 && !options.FirstLinkTraps {
		// Invariant: a program carries traps only when lower ran in first-link trap mode, which only
		// cmd/adamic-firstlink asks for, and it emits with FirstLinkTraps set.
		panic(fmt.Sprintf(
			"javascript: compiler bug: a first-link program, lowered in trap mode, builds only through cmd/adamic-firstlink (first trap: %s %s)",
			program.Traps[0].Site,
			program.Traps[0].Reason,
		))
	}
	emitter := &emitter{program: program, options: options}
	var builder strings.Builder
	runtimeImport := "'adamic'"
	if options.RuntimeImport != "" {
		runtimeImport = quote(options.RuntimeImport)
	}
	// A first-link program's traps end it through the runtime's firstLinkTrap. Only such a program imports
	// it, so every other program's import is the same as ever.
	firstLinkTrap := ""
	if len(program.Traps) > 0 {
		firstLinkTrap = "firstLinkTrap, "
	}
	fmt.Fprintf(
		&builder,
		"// Generated by adamic from %s. Do not edit.\n\nimport { encodeJson, decodeJson, fileStatus, %spanic, programArguments, readDirectory, readTextFile, utf8At, utf8Length, writeTextFile } from %s;\n\n",
		program.Source,
		firstLinkTrap,
		runtimeImport,
	)
	jsonDescriptorPosition := builder.Len()
	builder.WriteString(emitter.viewArrayRuntime())
	// A closure is its code and its cells, an instance of its own class so typeof can tell it from an
	// object that happens to have fields of those names.
	builder.WriteString(
		"class AdamicClosure {\n\tconstructor(code, cells, receiver = false, length = 0) {\n\t\tthis.code = code;\n\t\tthis.cells = cells;\n\t\tthis.receiver = receiver;\n\t\tthis.length = length;\n\t}\n}\n",
	)
	builder.WriteString(
		"const adamicCanonical = (identity, code, cells, length) => { const values = identity.functions ??= new Map(); if (!values.has(code)) values.set(code, new AdamicClosure(code, cells, false, length)); return values.get(code); };\n",
	)
	builder.WriteString("const adamicTypeOf = (value) => value instanceof AdamicClosure ? 'function' : typeof value;\n")
	builder.WriteString(fieldReadinessRuntime)
	if options.RuntimeImport == "" {
		builder.WriteString("import { createHash as adamicNodeCreateHash } from 'node:crypto';\n")
	}
	builder.WriteString(iteratorClassRuntime)
	builder.WriteString(hostMemoryUsageRuntime)
	builder.WriteString(collectionIteratorRuntime)
	builder.WriteString(stringIteratorRuntime)
	builder.WriteString(jsonStringifyRuntime)
	counted := false
	for _, function := range program.Functions {
		counted = counted || function.ArgumentsCount != 0
	}
	if counted {
		builder.WriteString(
			"const adamicDirect = (fn, values, count = values.length - (fn.adamicReceiver ? 1 : 0)) => fn(...(fn.adamicCount ? [count] : []), ...values);\n",
		)
	} else {
		builder.WriteString("const adamicDirect = (fn, values) => fn(...values);\n")
	}
	builder.WriteString(recordRuntime)
	builder.WriteString(
		"const adamicBindMethod = (object, name, optional, make) => { const own = Object.hasOwn(object, name); const methods = own ? undefined : adamicStaticMethods.get(object); const fn = own ? object[name] : methods && Object.hasOwn(methods, name) ? methods[name] : object[name]; if (fn == null) { if (optional) return undefined; throw new TypeError(\"Cannot read properties of \" + fn + \" (reading 'bind')\"); } const invoke = fn instanceof AdamicClosure ? function(...values) { return adamicCall(fn, fn.receiver ? [this, ...values] : values); } : function(...values) { return adamicDirect(fn, [this, ...values]); }; const bound = invoke.bind(object); return make({code: (self, values) => bound(...values), length: fn instanceof AdamicClosure ? fn.length : 0}, object); };\n",
	)
	builder.WriteString(
		"const adamicBoundCall = (self, values) => { const fn = self.cells[0].value; return adamicCall(fn, fn.receiver ? [self.cells[1].value, ...values] : values); };\n",
	)
	builder.WriteString("const adamicCall = (closure, values) => closure.code(closure, values);\n")
	// A static constructor's live parent prototype carries inherited fields. Keep its
	// named method map separately, keyed by the actual constructor function.
	builder.WriteString("const adamicStaticMethods = new WeakMap();\n")
	builder.WriteString(
		"const adamicMethodSlot = (object, name, own = Object.hasOwn(object, name)) => { const methods = own ? undefined : adamicStaticMethods.get(object); return methods && Object.hasOwn(methods, name) ? methods[name] : object[name]; };\n",
	)
	// object.name(...) through an interface: the object's own function value, or else its class's
	// method (on the prototype its constructor gave it), called with the object as this.
	if counted {
		builder.WriteString(calleeLookup +
			"if (own) { return fn.receiver ? { code: (closure, values) => adamicCall(fn, [object, ...values]) } : fn; } if (fn === RegExp.prototype.test) return { code: (closure, values) => Reflect.apply(fn, object, values) }; return { code: (closure, values) => adamicDirect(fn, [object, ...values]) }; };\n")
	} else {
		builder.WriteString(calleeLookup +
			"if (own) { return fn.receiver ? { code: (closure, values) => adamicCall(fn, [object, ...values]) } : fn; } if (fn === RegExp.prototype.test) return { code: (closure, values) => Reflect.apply(fn, object, values) }; return { code: (closure, values) => fn(object, ...values) }; };\n")
	}
	builder.WriteString(
		"const adamicOptionalCall = (object, name, values) => object === undefined ? undefined : adamicCall(adamicCallee(object, name), values());\n",
	)
	// callback?.(...) on a function value: undefined, with the arguments not evaluated, where the value,
	// read once and before them, is undefined. Its type holds no null (ir.CallClosure's Optional).
	builder.WriteString(
		"const adamicOptionalValueCall = (fn, values) => fn === undefined ? undefined : adamicCall(fn, values());\n",
	)
	// object.name?.(...) through an interface: what adamicCallee finds, read once and before the
	// arguments, called; undefined, with the arguments not evaluated, where it finds undefined or null,
	// or where object?.name?.(...)'s object is undefined or null.
	optionalMethodCall := "const adamicOptionalMethodCall = (object, name, values, optionalObject) => { if (optionalObject && object == null) return undefined; const own = Object.hasOwn(object, name); const methods = own ? undefined : adamicStaticMethods.get(object); const fn = own ? object[name] : methods && Object.hasOwn(methods, name) ? methods[name] : object[name]; if (fn == null) return undefined; if (fn === RegExp.prototype.test) return Reflect.apply(RegExp.prototype.test, object, values()); return own ? adamicCall(fn, fn.receiver ? [object, ...values()] : values()) : "
	if counted {
		builder.WriteString(optionalMethodCall + "adamicDirect(fn, [object, ...values()]); };\n")
	} else {
		builder.WriteString(optionalMethodCall + "fn(object, ...values()); };\n")
	}
	builder.WriteString(
		"const adamicParallelMap = (items, work) => items.map((item, index) => adamicCall(work, [item, index]));\n",
	)
	// The array and the callback are each evaluated once, in that order, before the first call.
	builder.WriteString(
		"const adamicVisit = (array, method, callback) => array[method]((element, index, all) => adamicCall(callback, [element, index, all]));\n",
	)
	// map reads the length once, as JavaScript's does; an array the callback shrinks would leave a hole,
	// which 0.1 has no way to hold, so it's a panic, the same one native's map has.
	builder.WriteString(
		"const adamicMap = (array, callback) => {\n\tconst count = array.length;\n\tconst mapped = [];\n\tfor (let index = 0; index < count; index++) {\n\t\tif (index >= array.length) panic('map: the array shrank while it was being mapped');\n\t\tmapped.push(adamicCall(callback, [array[index], index, array]));\n\t}\n\treturn mapped;\n};\n",
	)
	// Searches Get removed indices as undefined and check the callback's declared
	// admission before passing the value, as the native backend does.
	builder.WriteString(
		"const adamicFind = (array, method, callback, admitsUndefined, elementType) => {\n\tconst count = array.length;\n\tconst last = method === 'findLast' || method === 'findLastIndex';\n\tconst valueResult = method === 'find' || method === 'findLast';\n\tfor (let step = 0; step < count; step++) {\n\t\tconst index = last ? count - 1 - step : step;\n\t\tif (index >= array.length && !admitsUndefined) panic(`${method}: index ${index} is undefined; element type ${elementType} does not admit undefined`);\n\t\tconst element = array[index];\n\t\tif (adamicCall(callback, [element, index, array])) return valueResult ? element : index;\n\t}\n\treturn valueResult ? undefined : -1;\n};\n",
	)
	// A Map's forEach gives value, key and the map; a Set's gives its element twice and the set.
	builder.WriteString(
		"const adamicCollectionVisit = (collection, callback) => collection.forEach((value, key, all) => adamicCall(callback, [value, key, all]));\n",
	)
	builder.WriteString(
		"const adamicFrom = (length, callback) => Array.from({ length }, (element, index) => adamicCall(callback, [element, index]));\n",
	)
	builder.WriteString("const adamicDefinedNull = (value, message) => value === null ? panic(message) : value;\n")
	builder.WriteString("const adamicDefined = (value, message) => value === undefined ? panic(message) : value;\n")
	// A sort hands every comparison the same two-element array, written in place, instead of a fresh
	// one per call (#367nnz2). That rests on no closure's code keeping a reference to values past its
	// entry: the entry copies each parameter into a local, arguments.length is a number read from
	// values.length, a rest is values.slice at once, the host callees spread values at once, and the
	// arguments object itself is refused (rule 2600). So rewriting the pair for the next comparison
	// changes nothing the program can see, and a sort run inside a comparison has its own. A generator
	// closure would run its entry copies late, at its first step, and only a comparator's type (it
	// returns a number) keeps generator and async closures out here; a future comparator of either
	// kind must not inherit the shared array.
	builder.WriteString(
		"const adamicSort = (array, callback) => { const code = callback.code, values = [undefined, undefined]; return array.sort((left, right) => { values[0] = left; values[1] = right; return code(callback, values); }); };\n",
	)
	builder.WriteString(
		"const adamicReduce =(array, callback, initial) => array.reduce((carried, element, index, all) => adamicCall(callback, [carried, element, index, all]), initial);\n",
	)
	builder.WriteString(
		"const adamicSetIndex = (array, index, value) => {\n\tif (!(Number.isInteger(index) && index >= 0 && index < array.length)) panic(`index ${index} is outside an array of length ${array.length}`);\n\tarray[index] = value;\n};\n",
	)
	builder.WriteString(
		"const adamicCast = (object, field, allowed, message) => allowed.includes(object[field]) ? object : panic(message);\n",
	)
	builder.WriteString(
		"const adamicUnready = (name) => { throw new ReferenceError(`Cannot access '${name}' before initialization`); };\n\n",
	)
	if program.HasGenerators() {
		// A step and its done test are two nodes (ir/generator.go): the step keeps what next() said.
		builder.WriteString(
			"const adamicGeneratorSteps = new WeakMap();\nconst adamicGeneratorNext = (generator) => { const step = generator.next(); adamicGeneratorSteps.set(generator, step.done === true); return step.value; };\nconst adamicGeneratorDone = (generator) => adamicGeneratorSteps.get(generator);\n",
		)
		// An iterable view's dispatch reads the kind from the prototype chain every generator object
		// has, %GeneratorPrototype%, never from a name a program's object could also carry
		// (Symbol.toStringTag), and closes a generator as a for-of's exit does.
		builder.WriteString(
			"const adamicGeneratorPrototype = Object.getPrototypeOf((function* () {}).prototype);\nconst adamicIsGenerator = (value) => value !== null && typeof value === 'object' && adamicGeneratorPrototype.isPrototypeOf(value);\nconst adamicIteratorClose = (value) => { if (adamicIsGenerator(value)) value.return(undefined); };\n\n",
		)
	}
	if len(program.Classes) > 0 {
		builder.WriteString(classCountRuntime(
			"const adamicClassIdentities = new WeakMap();\nconst adamicClass = (value, id) => { const metadata = adamicClasses[id - 1]; if (metadata.literal) { const result = {}; for (const name of metadata.publicKeys) { const descriptor = Object.hasOwn(metadata.accessors, name) ? metadata.accessors[name] : undefined; if (descriptor) Object.defineProperty(result, name, {enumerable: true, get: descriptor.get === undefined ? undefined : () => adamicGetAccessor(result, name), set: descriptor.set === undefined ? undefined : (next) => adamicSetAccessor(result, name, next)}); else result[name] = value[name]; } for (const name of metadata.privateFields) Object.defineProperty(result, name, {value: value[name], enumerable: false}); value = result; } else for (const name of metadata.privateFields) Object.defineProperty(value, name, {enumerable: false}); if (metadata.static) { const storage = value; value = function () {}; adamicStaticMethods.set(value, Object.getPrototypeOf(storage)); if (metadata.parent) Object.setPrototypeOf(value, storage[metadata.parent]); for (const name of metadata.privateFields) Object.defineProperty(value, name, {value: storage[name], writable: true, configurable: true}); } adamicClassIdentities.set(value, id); return value; };\nconst adamicInstanceOf = (value, wanted) => { for (let id = adamicClassIdentities.get(value); id; id = adamicClasses[id - 1].base) { if (id === wanted || (adamicClasses[wanted - 1].definition && adamicClasses[id - 1].definition === adamicClasses[wanted - 1].definition)) return true; } return false; };\nconst adamicVirtual = (value, slot, ...args) => adamicDirect(adamicClasses[adamicClassIdentities.get(value) - 1].methods[slot], [value, ...args]);\n",
			counted,
		))
		// A class's accessors are an object literal, so only its own entries are accessors: indexed bare, an
		// Object.prototype name (valueOf, toString, constructor) finds Object's own member, which the walk
		// took for an accessor without a getter, so a base class's getter of that name read through a
		// subclass called undefined, and an object literal's data member of that name was defined as an
		// accessor without a getter, where native's class->accessors holds only each class's own (#76y1mth).
		builder.WriteString(classCountRuntime(
			"const adamicFindAccessor = (value, name) => { for (let id = adamicClassIdentities.get(value); id; id = adamicClasses[id - 1].base) { const accessors = adamicClasses[id - 1].accessors; if (Object.hasOwn(accessors, name)) return accessors[name]; } };\nconst adamicGetAccessor = (value, name) => { const get = adamicFindAccessor(value, name).get; return typeof get === 'string' ? adamicCall(value[get], [value]) : adamicDirect(get, [value]); };\nconst adamicSetAccessor = (value, name, next) => { const set = adamicFindAccessor(value, name).set; return typeof set === 'string' ? adamicCall(value[set], [value, next]) : adamicDirect(set, [value, next]); };\n",
			counted,
		))
		classes := []string{}
		for _, class := range program.Classes {
			methods := []string{}
			for _, method := range class.Methods {
				methods = append(methods, functionName(program, method))
			}
			hidden := []string{}
			for _, field := range class.Fields {
				if field.Private {
					hidden = append(hidden, quote(field.Name))
				}
			}
			publicKeys := []string{}
			for _, field := range class.PublicFields {
				publicKeys = append(publicKeys, quote(field.Name))
			}
			accessors := []string{}
			for _, accessor := range class.Accessors {
				getter, setter := "undefined", "undefined"
				if accessor.Getter >= 0 {
					getter = functionName(program, accessor.Getter)
					if program.Functions[accessor.Getter].Closure {
						getter = quote(fmt.Sprintf("#accessor:%d", accessor.Getter))
					}
				}
				if accessor.Setter >= 0 {
					setter = functionName(program, accessor.Setter)
					if program.Functions[accessor.Setter].Closure {
						setter = quote(fmt.Sprintf("#accessor:%d", accessor.Setter))
					}
				}
				accessors = append(
					accessors,
					fmt.Sprintf("[%s]: {get: %s, set: %s}", quote(accessor.Name), getter, setter),
				)
			}
			parent := ""
			if class.StaticParent != 0 {
				parent = class.Fields[class.StaticParent-1].Name
			}
			classes = append(classes, fmt.Sprintf(
				"{static: %t, parent: %s, base: %d, methods: [%s], definition: %d, privateFields: [%s], literal: %t, publicKeys: [%s], accessors: {%s}}",
				class.Static,
				quote(parent),
				class.Base,
				strings.Join(methods, ", "),
				class.Definition,
				strings.Join(hidden, ", "),
				class.Literal,
				strings.Join(publicKeys, ", "),
				strings.Join(accessors, ", "),
			))
		}
		fmt.Fprintf(&builder, "const adamicClasses = [%s];\n", strings.Join(classes, ", "))
	}
	for index, local := range program.Locals {
		if local.Global {
			fmt.Fprintf(&builder, "let %s;\nlet %s = false;\n", emitter.name(index), readyName(index))
			if local.Uninitialized {
				fmt.Fprintf(&builder, "let %s_declared = false;\n", readyName(index))
			}
		}
	}
	for index, function := range program.Functions {
		emitter.indent = 1
		emitter.function = &program.Functions[index]
		parameters := []string{}
		if function.Closure {
			parameters = []string{"self", "values"}
		} else {
			for _, parameter := range function.Parameters {
				name := emitter.name(parameter)
				if function.RestElement != 0 && parameter == function.Parameters[len(function.Parameters)-1] {
					name = "..." + name
				}
				parameters = append(parameters, name)
			}
		}
		if function.ArgumentsCount != 0 && !function.Closure {
			parameters = append([]string{emitter.name(function.ArgumentsCount - 1)}, parameters...)
		}
		prefix, star := "", ""
		if function.Async {
			prefix = "async "
		}
		if function.Generator {
			star = "*"
		}
		fmt.Fprintf(
			&builder,
			"\n"+prefix+"function%s %s(%s) {\n",
			star,
			functionName(program, index),
			strings.Join(parameters, ", "),
		)
		if external, ok := options.ExternalFunctions[index]; ok {
			if function.Closure {
				// Invariant: the one caller that names external functions, the Worker's wasmFiles, takes only
				// top-level functions and refuses a closure by name.
				panic("javascript: external function cannot be a closure")
			}
			fmt.Fprintf(&builder, "\treturn %s(%s);\n}\n", external, strings.Join(parameters, ", "))
			continue
		}

		if function.Closure {
			if function.ArgumentsCount != 0 {
				count := "values.length"
				if function.Receiver {
					count += " - 1"
				}
				emitter.line("let %s = %s;", emitter.name(function.ArgumentsCount-1), count)
			}
			for position, parameter := range function.Parameters {
				if function.RestElement != 0 && position == len(function.Parameters)-1 {
					emitter.line("let %s = values.slice(%d);", emitter.name(parameter), position)
				} else {
					emitter.line("let %s = values[%d];", emitter.name(parameter), position)
				}
			}
		}
		emitter.allocateEnvironment(function.FrameEnvironment)
		for _, parameter := range function.Parameters {
			if program.Locals[parameter].EnvironmentCell {
				emitter.line("%s.value = %s;", emitter.cellName(parameter), emitter.name(parameter))
				emitter.line("%s.ready = true;", emitter.cellName(parameter))
			} else if program.Locals[parameter].Captured {
				emitter.line(
					"const %s = { value: %s, ready: true };",
					emitter.cellName(parameter),
					emitter.name(parameter),
				)
			}
		}
		if options.Enter != nil {
			if (function.Async || function.Generator) && options.Suspend != nil {
				emitter.line("const adamicActivation = %s;", options.Enter(index))
			} else {
				emitter.line("%s;", options.Enter(index))
			}
			emitter.line("try {")
			emitter.indent++
		}
		emitter.statements(function.Body)
		if options.Leave != nil {
			emitter.indent--
			emitter.line("} finally {")
			emitter.line("\tif (!adamicProcessExiting()) { %s; }", options.Leave(index))
			emitter.line("}")
		}
		builder.WriteString(emitter.out.String())
		emitter.out.Reset()
		builder.WriteString("}\n")
	}
	emitter.function = nil
	emitter.indent = 0
	builder.WriteString("\n")
	for index, function := range program.Functions {
		if function.ArgumentsCount != 0 && !function.Closure {
			fmt.Fprintf(&builder, "%s.adamicCount = true;\n", functionName(program, index))
		}
		if function.Receiver && function.ArgumentsCount != 0 {
			fmt.Fprintf(&builder, "%s.adamicReceiver = true;\n", functionName(program, index))
		}
	}
	// Each class's methods, the prototype of the objects its constructor makes, declared before the
	// program runs; a class's methods are functions, hoisted, so each is there to name.
	emitter.statements(program.Main)
	for _, prototype := range emitter.prototypes {
		builder.WriteString(prototype)
	}
	if program.AsyncEntry != 0 {
		emitter.line("await %s();", functionName(program, program.AsyncEntry-1))
	}
	builder.WriteString(emitter.out.String())
	if options.ModuleExports {
		for index, exported := range program.Exports {
			name := ""
			if exported.Function >= 0 {
				name = functionName(program, exported.Function)
			}
			if exported.Function < 0 {
				name = fmt.Sprintf("exported_%d", index)
				fmt.Fprintf(
					&builder,
					"const %s = (...values) => adamicCall(%s, values);\n",
					name,
					emitter.variable(exported.Local),
				)
			}
			fmt.Fprintf(&builder, "export { %s as %s };\n", name, quote(exported.Name))
		}
	}

	code := builder.String()
	if len(emitter.jsonDescriptors) != 0 {
		code = code[:jsonDescriptorPosition] + strings.Join(emitter.jsonDescriptors, "") + code[jsonDescriptorPosition:]
	}
	if emitter.hostCalleeUsed {
		code = strings.Replace(code, calleeLookup, calleeLookup+
			"if (object === performance) return { code: (closure, values) => Reflect.apply(fn, object, values) }; ", 1)
	}
	if emitter.stdoutHandleUsed {
		code = strings.Replace(code, calleeLookup, calleeLookup+stdoutHandleCallee, 1)
		if strings.Contains(code, "adamicOptionalMethodCall(") {
			if strings.Count(code, stdoutHandleOptionalAnchor) != 1 {
				// Invariant: adamicOptionalMethodCall's runtime text is a constant of this package that holds the
				// anchor once, and no other runtime text written beside it holds it.
				panic(
					"compiler bug: adamicOptionalMethodCall's lookup test isn't where the stdout handle's splice goes",
				)
			}
			code = strings.Replace(
				code,
				stdoutHandleOptionalAnchor,
				stdoutHandleOptionalAnchor+stdoutHandleOptionalCall,
				1,
			)
		}
	}
	if emitter.processExitUsed {
		code = "import { processExit as adamicProcessExit, processExiting as adamicProcessExiting } from " +
			runtimeImport +
			";\n" +
			code
	} else if strings.Contains(code, "adamicProcessExiting()") {
		// A custom runtime need not expose Node exit helpers for programs without exit.
		code = "const adamicProcessExiting = () => false;\n" + code
	}
	if emitter.panicIdentityUsed {
		// Every runtime answers it, and there is no fallback: a runtime without isPanic fails to load,
		// where a default would let a catch take a panic.
		code = "import { isPanic as adamicIsPanic } from " + runtimeImport + ";\n" + code
	}
	if strings.Contains(code, "adamicWatchFileListener(") {
		code = nodeWatchFileRuntime + code
	}
	if strings.Contains(code, "adamicSetTimeout(") || strings.Contains(code, "adamicClearTimeout(") {
		code = nodeTimersRuntime + code
	}
	if strings.Contains(code, "adamicFSWatch(") {
		code = nodeWatchRuntime + code
	}
	if strings.Contains(code, "adamicIntlCollator(") {
		code = intlCollatorRuntime() + code
	}
	if strings.Contains(code, "adamicHostEnvironment(") {
		code = nodeEnvironmentRuntime() + code
	}
	if strings.Contains(code, "adamicDynamicGet(") {
		code = dynamicKeyedRuntime(program) + code
	}
	// The match marks (regexp_match.go) are read by the run-time key road above as well as written by every match
	// producer, so either one brings them in (#gt5pbfe).
	if strings.Contains(code, "adamicRegExpMatch(") ||
		strings.Contains(code, "adamicRegExpMatchString(") ||
		strings.Contains(code, "adamicRegExpMatchNext(") ||
		strings.Contains(code, "adamicRegExpMatches.") {
		code = regexpMatchRuntime + code
	}
	if strings.Contains(code, "adamicDynamicHas(") ||
		strings.Contains(code, "adamicDynamicRead(") ||
		strings.Contains(code, "adamicHostKeys(") ||
		strings.Contains(code, "adamicHostHasOwn(") ||
		strings.Contains(code, "adamicHostCheck(") ||
		strings.Contains(code, "adamicSpreadWithSource(") {
		code = dynamicHostRuntime(program) + code
	}
	if strings.Contains(code, "adamicHasOwnErrorView(") {
		keys := make([]string, 0, len(ir.ErrorOwnKeyStopNames))
		for _, key := range ir.ErrorOwnKeyStopNames {
			keys = append(keys, quote(key))
		}
		code = "const adamicErrorOwnKeyStops = new Set([" + strings.Join(keys, ", ") + "]);\n" +
			"const adamicHasOwnErrorView = (value, key) => {\n" +
			"  if (!(value instanceof Error) || key === 'stack' || key === 'message' || key === 'name') return Object.hasOwn(value, key);\n" +
			"  if (!adamicErrorOwnKeyStops.has(key) && Object.hasOwn(value, key)) return true;\n" +
			"  panic(" + quote("an Error's own property isn't represented yet") + ");\n};\n" + code
	}
	if strings.Contains(code, "adamicUnknownKind(") {
		code = unknownKindRuntime(program) + code
	}
	if strings.Contains(code, "adamicArrayOfScalars(") || strings.Contains(code, "adamicJoinEnter(") {
		code = joinRuntime + code
	}
	if strings.Contains(code, "adamicHostStdoutHandle(") {
		code = hostStdoutHandleRuntime + code
	}
	if strings.Contains(code, "adamicCheckedCallee(") {
		code = checkedCalleeRuntime + code
	}
	if strings.Contains(code, "adamicNodeTmpdir()") {
		code = "import { tmpdir as adamicNodeTmpdir } from 'node:os';\n" + code
	}
	if strings.Contains(code, "adamicNodeFS.") {
		code = "import * as adamicNodeFS from 'node:fs';\n" + code
	}
	if strings.Contains(code, "adamicNodeFSFile.") {
		code = "import * as adamicNodeFSFile from 'node:fs';\n" + code
	}
	for _, module := range []struct{ name, path string }{
		{"adamicNodePath", "node:path"},
		{"adamicNodeOS", "node:os"},
		{"adamicNodeProcess", "node:process"},
		{"adamicNodeURL", "node:url"},
	} {
		if strings.Contains(code, module.name+".") {
			code = "import * as " + module.name + " from '" + module.path + "';\n" + code
		}
	}
	return code
}

// Only compiler runtime text is rewritten; source literals are emitted later.
func classCountRuntime(runtime string, counted bool) string {
	if counted {
		return runtime
	}
	uncounted := strings.ReplaceAll(
		runtime,
		"adamicDirect(adamicClasses[adamicClassIdentities.get(value) - 1].methods[slot], [value, ...args])",
		"adamicClasses[adamicClassIdentities.get(value) - 1].methods[slot](value, ...args)",
	)
	uncounted = strings.ReplaceAll(uncounted, "adamicDirect(get, [value])", "get(value)")
	return strings.ReplaceAll(uncounted, "adamicDirect(set, [value, next])", "set(value, next)")
}

type emitter struct {
	processExitUsed     bool
	panicIdentityUsed   bool
	hostCalleeUsed      bool
	stdoutHandleUsed    bool
	program             *ir.Program
	options             Options
	function            *ir.Function
	out                 strings.Builder
	indent              int
	labels              int
	jsonDescriptorNames map[string]string
	jsonDescriptors     []string

	// prototypes declares each class's methods, in the order the constructors that make them are
	// emitted, and prototypeNames names each by its constructor's literal.
	prototypes     []string
	prototypeNames map[string]string

	// continues holds, innermost last, each open loop's continue label.
	continues  []string
	breakables []string
}

func (javascriptEmitter *emitter) line(format string, arguments ...any) {
	javascriptEmitter.out.WriteString(strings.Repeat("\t", javascriptEmitter.indent))
	fmt.Fprintf(&javascriptEmitter.out, format, arguments...)
	javascriptEmitter.out.WriteString("\n")
}

var identifier = regexp.MustCompile(`[^A-Za-z0-9_]`)

func (javascriptEmitter *emitter) name(local int) string {
	return Name(javascriptEmitter.program, local)
}

// Name is the JavaScript name of a local that isn't captured (a captured one lives in a cell), for a
// test that reads it through Options.Mark.
func Name(program *ir.Program, local int) string {
	return fmt.Sprintf("local_%d_%s", local, identifier.ReplaceAllString(program.Locals[local].Name, ""))
}

func (javascriptEmitter *emitter) cellName(local int) string {
	return javascriptEmitter.name(local) + "_cell"
}

// ready reads the same captured readiness cell as the binding it guards.
func (javascriptEmitter *emitter) ready(local int) string {
	if binding := javascriptEmitter.program.Locals[local].Ready; binding != 0 {
		return javascriptEmitter.variable(binding - 1)
	}
	if javascriptEmitter.program.Locals[local].Captured && !javascriptEmitter.program.Locals[local].Global {
		return javascriptEmitter.cell(local) + ".ready"
	}
	return readyName(local)
}

func readyName(local int) string {
	return fmt.Sprintf("ready_%d", local)
}

func functionName(program *ir.Program, function int) string {
	return fmt.Sprintf("function_%d_%s", function, identifier.ReplaceAllString(program.Functions[function].Name, ""))
}

// prototype names the object holding a class's methods by name, declaring it the first time.
func (javascriptEmitter *emitter) prototype(methods []ir.Method) string {
	entries := []string{}
	for _, method := range methods {
		entries = append(entries, objectKey(method.Name)+": "+functionName(javascriptEmitter.program, method.Function))
	}
	key := strings.Join(entries, ", ")
	if name, isDeclared := javascriptEmitter.prototypeNames[key]; isDeclared {
		return name
	}
	if javascriptEmitter.prototypeNames == nil {
		javascriptEmitter.prototypeNames = map[string]string{}
	}
	name := fmt.Sprintf("methods_%d", len(javascriptEmitter.prototypes))
	javascriptEmitter.prototypeNames[key] = name
	// Class prototypes inherit Object methods, just as the source classes do.
	javascriptEmitter.prototypes = append(
		javascriptEmitter.prototypes,
		fmt.Sprintf("const %s = { __proto__: Object.prototype, %s };\n", name, key),
	)
	return name
}

// variable is where a local's value is, from the current function: a cell of its environment, a cell
// it declared, or the plain name.
func (javascriptEmitter *emitter) variable(local int) string {
	declared := javascriptEmitter.program.Locals[local]
	if declared.Captured && !declared.Global {
		if javascriptEmitter.function != nil {
			for position, captured := range javascriptEmitter.function.Environment {
				if captured == local {
					return fmt.Sprintf("self.cells[%d].value", position)
				}
			}
		}
		return javascriptEmitter.cellName(local) + ".value"
	}
	return javascriptEmitter.name(local)
}

func (javascriptEmitter *emitter) cell(local int) string {
	if javascriptEmitter.function != nil {
		for position, captured := range javascriptEmitter.function.Environment {
			if captured == local {
				return fmt.Sprintf("self.cells[%d]", position)
			}
		}
	}
	return javascriptEmitter.cellName(local)
}

// statements emits each statement where it stands in its slice, the address Options.Mark names it by.
func (javascriptEmitter *emitter) statements(statements []ir.Statement) {
	for index := range statements {
		javascriptEmitter.statement(&statements[index])
	}
}

// mark is the JavaScript Options.Mark gives for a point, or "" with no Mark.
func (javascriptEmitter *emitter) mark(at *ir.Statement, part int) string {
	if javascriptEmitter.options.Mark == nil {
		return ""
	}
	return javascriptEmitter.options.Mark(at, part)
}

// markLine marks a point with a statement of its own.
func (javascriptEmitter *emitter) markLine(at *ir.Statement, part int) {
	if mark := javascriptEmitter.mark(at, part); mark != "" {
		javascriptEmitter.line("%s;", mark)
	}
}

// marked is an expression that marks a point as it's evaluated, and is value.
func (javascriptEmitter *emitter) marked(at *ir.Statement, part int, value string) string {
	if mark := javascriptEmitter.mark(at, part); mark != "" {
		return fmt.Sprintf("(%s, %s)", mark, value)
	}
	return value
}

func (javascriptEmitter *emitter) nested(statements []ir.Statement) {
	javascriptEmitter.indent++
	javascriptEmitter.statements(statements)
	javascriptEmitter.indent--
}

func (javascriptEmitter *emitter) declare(local int, value string) {
	declared := javascriptEmitter.program.Locals[local]
	if declared.IterationCell && !declared.Preallocated {
		javascriptEmitter.line("%s = { value: %s, ready: true };", javascriptEmitter.cellName(local), value)
		return
	}
	if declared.Captured && declared.Preallocated {
		javascriptEmitter.line("%s.value = %s;", javascriptEmitter.cell(local), value)
		javascriptEmitter.line("%s.ready = true;", javascriptEmitter.cell(local))
		return
	}
	if declared.Captured {
		javascriptEmitter.line("let %s = { value: %s, ready: true };", javascriptEmitter.cellName(local), value)
		return
	}
	javascriptEmitter.line("let %s = %s;", javascriptEmitter.name(local), value)
}

func (javascriptEmitter *emitter) statement(at *ir.Statement) {
	switch (*at).(type) {
	case ir.Labeled, ir.Block, ir.Loop, ir.ForOf, ir.Switch, ir.Break, ir.Continue, ir.Try, ir.Debugger, ir.SourceLine:
		// Marked inside, where their parts run, or not at all: a block, a break and a continue run
		// nothing of their own.
	default:
		javascriptEmitter.markLine(at, 0)
	}
	switch statement := (*at).(type) {
	case ir.SourceLine:
		// Native source metadata has no JavaScript effect.
	case ir.Debugger:
		javascriptEmitter.line("debugger;")
	case ir.WriteLine:
		stream := "log"
		if statement.Stream == ir.Stderr {
			stream = "error"
		}
		javascriptEmitter.line("console.%s(%s);", stream, javascriptEmitter.value(statement.Value))
	case ir.AllocateEnvironment:
		// Emitted at function entry before parameter cells are initialized.
	case ir.Declare:
		if statement.CopyCell {
			javascriptEmitter.line(
				"%s = { value: %s.value, ready: true };",
				javascriptEmitter.cellName(statement.Local),
				javascriptEmitter.cellName(statement.Local),
			)
			return
		}
		if wait, ok := statement.Value.(ir.Await); ok && javascriptEmitter.options.Suspend != nil {
			javascriptEmitter.tracedAwait(at, wait, statement.Local)
			return
		}
		if statement.Uninitialized && !javascriptEmitter.program.Locals[statement.Local].Uninitialized {
			if javascriptEmitter.program.Locals[statement.Local].IterationCell {
				javascriptEmitter.line(
					"%s = { value: undefined, ready: false };",
					javascriptEmitter.cellName(statement.Local),
				)
				return
			}
			if javascriptEmitter.program.Locals[statement.Local].EnvironmentCell {
				return
			}
			if javascriptEmitter.program.Locals[statement.Local].Captured {
				javascriptEmitter.line(
					"let %s = { value: undefined, ready: false };",
					javascriptEmitter.cellName(statement.Local),
				)
			}
			return
		}
		value := "undefined"
		if statement.Value != nil {
			value = javascriptEmitter.value(statement.Value)
		} else {
			value = zero(javascriptEmitter.program.Locals[statement.Local].Type)
		}
		if javascriptEmitter.program.Locals[statement.Local].Global {
			javascriptEmitter.line("%s = %s;", javascriptEmitter.name(statement.Local), value)
			javascriptEmitter.line("%s = %t;", readyName(statement.Local), !statement.Uninitialized &&
				(!javascriptEmitter.program.Locals[statement.Local].NamespaceState || statement.Value != nil))
			if javascriptEmitter.program.Locals[statement.Local].Uninitialized {
				javascriptEmitter.line("%s_declared = true;", readyName(statement.Local))
			}
			return
		}
		javascriptEmitter.declare(statement.Local, value)
		if javascriptEmitter.program.Locals[statement.Local].Uninitialized {
			if javascriptEmitter.program.Locals[statement.Local].Captured {
				javascriptEmitter.line(
					"%s = %t;",
					javascriptEmitter.localReady(statement.Local),
					!statement.Uninitialized,
				)
			} else {
				javascriptEmitter.line("let %s = %t;", readyName(statement.Local), !statement.Uninitialized)
			}
		}
	case ir.Assign:
		value := javascriptEmitter.value(statement.Value)
		if javascriptEmitter.program.Locals[statement.Local].Uninitialized &&
			javascriptEmitter.program.Locals[statement.Local].Global &&
			!javascriptEmitter.program.Locals[statement.Local].Hoisted {
			temporary := javascriptEmitter.temporary()
			javascriptEmitter.line("const %s = %s;", temporary, value)
			javascriptEmitter.line(
				"if (!%s_declared) adamicUnready(%s);",
				readyName(statement.Local),
				quote(javascriptEmitter.program.Locals[statement.Local].Name),
			)
			value = temporary
		}
		if statement.Checked {
			// After the value, as JavaScript does: the right side runs, then the write throws.
			temporary := javascriptEmitter.temporary()
			javascriptEmitter.line("const %s = %s;", temporary, value)
			javascriptEmitter.line(
				"if (!%s) adamicUnready(%s);",
				javascriptEmitter.ready(statement.Local),
				quote(javascriptEmitter.program.Locals[statement.Local].Name),
			)
			value = temporary
		}
		javascriptEmitter.line("%s = %s;", javascriptEmitter.variable(statement.Local), value)
		if javascriptEmitter.program.Locals[statement.Local].Uninitialized {
			javascriptEmitter.line("%s = %t;", javascriptEmitter.localReady(statement.Local), !statement.Uninitialized)
		} else if javascriptEmitter.program.Locals[statement.Local].NamespaceState {
			javascriptEmitter.line("%s = true;", readyName(statement.Local))
		}
	case ir.Evaluate:
		if wait, ok := statement.Value.(ir.Await); ok && javascriptEmitter.options.Suspend != nil {
			javascriptEmitter.tracedAwait(at, wait, -1)
			return
		}
		if yield, ok := statement.Value.(ir.Yield); ok && javascriptEmitter.options.Suspend != nil {
			javascriptEmitter.tracedYield(yield)
			return
		}
		javascriptEmitter.line("%s;", javascriptEmitter.value(statement.Value))
	case ir.Panic:
		if statement.Trap {
			// A first-link trap: a unit the lowering couldn't lower was reached, so the run is never a pass.
			javascriptEmitter.line("firstLinkTrap(%s);", javascriptEmitter.value(statement.Message))
			break
		}
		javascriptEmitter.line("panic(%s);", javascriptEmitter.value(statement.Message))
	case ir.SetProperty:
		if javascriptEmitter.program.CheckedField(statement.ViewReceiverTypeID, statement.Name) &&
			!statement.Define &&
			!statement.Uninitialized {
			javascriptEmitter.line("%s;", javascriptEmitter.checkedViewWrite(
				statement,
				javascriptEmitter.value(statement.Object),
				javascriptEmitter.value(statement.Value),
			))
			break
		}
		if statement.Define || statement.Uninitialized {
			representation := viewFieldRepresentation(statement.Value)
			if statement.Uninitialized && statement.Value.Type() == ir.Union {
				representation = int(ir.Union)
			}
			javascriptEmitter.line(
				"adamicDefineField(%s, %s, %s, %t, %t, %d);",
				javascriptEmitter.value(statement.Object),
				quote(statement.Name),
				javascriptEmitter.value(statement.Value),
				!strings.HasPrefix(statement.Name, "#"),
				!statement.Uninitialized || statement.Unset,
				representation,
			)
		} else {
			write := func(object, value string) string {
				return fmt.Sprintf("adamicWriteField(%s, %s, %s)", object, quote(statement.Name), value)
			}
			javascriptEmitter.line("%s;", javascriptEmitter.staticViewWrite(
				statement,
				javascriptEmitter.value(statement.Object),
				javascriptEmitter.value(statement.Value),
				write,
			))
		}
	case ir.SetIndex:
		javascriptEmitter.line(
			"adamicSetIndex(%s, %s, %s);",
			javascriptEmitter.value(statement.Array),
			javascriptEmitter.value(statement.Index),
			javascriptEmitter.value(statement.Value),
		)
	case ir.Return:
		if statement.Value == nil {
			javascriptEmitter.line("return;")
		} else {
			javascriptEmitter.line("return %s;", javascriptEmitter.value(statement.Value))
		}
	case ir.If:
		javascriptEmitter.line("if (%s) {", javascriptEmitter.value(statement.Condition))
		javascriptEmitter.nested(statement.Then)
		if len(statement.Else) > 0 {
			javascriptEmitter.line("} else {")
			javascriptEmitter.nested(statement.Else)
		}
		javascriptEmitter.line("}")
	case ir.Labeled:
		javascriptEmitter.line("source_%s: {", statement.Name)
		javascriptEmitter.nested(statement.Body)
		javascriptEmitter.line("}")
	case ir.Block:
		javascriptEmitter.line("{")
		if statement.Closes != 0 && len(statement.Body) > 1 {
			// An iterable view's dispatch: its first statement declares the local it holds, and every
			// way out of the rest closes what that holds, as a for-of's exit calls return().
			javascriptEmitter.nested(statement.Body[:1])
			// The close calls a generator's return(), which runs the finally around the yield it is
			// suspended at, once a yield may sit inside a try (#qk8rztp S5), so the close is skipped while
			// a panic unwinds, as a try's finally body is (docs/rulings.md). A catch around the rest
			// records in a flag of this block's own whether what it saw is a panic, by the value's
			// identity and never module state, and throws it on. Under Node a panic exits where it
			// stands and never unwinds, so the flag stays false and the close runs as it always did.
			javascriptEmitter.panicIdentityUsed = true
			panicking, unwinding := javascriptEmitter.temporary(), javascriptEmitter.temporary()
			javascriptEmitter.line("\tlet %s = false;", panicking)
			javascriptEmitter.line("\ttry {")
			javascriptEmitter.indent++
			javascriptEmitter.nested(statement.Body[1:])
			javascriptEmitter.indent--
			javascriptEmitter.line("\t} catch (%s) {", unwinding)
			javascriptEmitter.line("\t\tif (adamicIsPanic(%s)) %s = true;", unwinding, panicking)
			javascriptEmitter.line("\t\tthrow %s;", unwinding)
			javascriptEmitter.line("\t} finally {")
			javascriptEmitter.line(
				"\t\tif (!%s) adamicIteratorClose(%s);",
				panicking,
				javascriptEmitter.value(ir.Read{Local: statement.Closes - 1, Of: ir.Object}),
			)
			javascriptEmitter.line("\t}")
		} else {
			javascriptEmitter.nested(statement.Body)
		}
		javascriptEmitter.line("}")
	case ir.Loop:
		javascriptEmitter.loop(at, statement)
	case ir.ForOf:
		javascriptEmitter.forOf(at, statement)
	case ir.Switch:
		label := javascriptEmitter.temporary()
		javascriptEmitter.breakables = append(javascriptEmitter.breakables, label)
		javascriptEmitter.line("%s: do {", label)
		javascriptEmitter.indent++
		value := javascriptEmitter.temporary()
		javascriptEmitter.markLine(at, 0)
		javascriptEmitter.line("const %s = %s;", value, javascriptEmitter.value(statement.Value))
		part := 0
		for index, matched := range statement.Cases {
			tests := []string{}
			for _, testCase := range matched.Tests {
				part++
				tests = append(tests, javascriptEmitter.marked(
					at,
					part,
					fmt.Sprintf("%s === %s", value, javascriptEmitter.value(testCase)),
				))
			}
			prefix := "} else if"
			if index == 0 {
				prefix = "if"
			}
			javascriptEmitter.line("%s (%s) {", prefix, strings.Join(tests, " || "))
			javascriptEmitter.nested(matched.Body)
		}
		if len(statement.Cases) > 0 {
			javascriptEmitter.line("} else {")
			javascriptEmitter.nested(statement.Default)
			javascriptEmitter.line("}")
		} else {
			javascriptEmitter.statements(statement.Default)
		}
		javascriptEmitter.indent--
		javascriptEmitter.line("} while (false);")
		javascriptEmitter.breakables = javascriptEmitter.breakables[:len(javascriptEmitter.breakables)-1]
	case ir.Break:
		if statement.Label != "" {
			javascriptEmitter.line("break source_%s;", statement.Label)
		} else {
			javascriptEmitter.line(
				"break %s;",
				javascriptEmitter.breakables[len(javascriptEmitter.breakables)-1-statement.Depth],
			)
		}
	case ir.Continue:
		if statement.Label != "" {
			javascriptEmitter.line("break source_continue_%s;", statement.Label)
		} else {
			javascriptEmitter.line("break %s;", javascriptEmitter.continues[len(javascriptEmitter.continues)-1])
		}
	case ir.Throw:
		javascriptEmitter.line("throw %s;", javascriptEmitter.value(statement.Value))
	case ir.Try:
		// A panic, and every check the compiler inserts, is never caught (docs/rulings.md). The oracle's
		// panic exits the process, but a Worker's throws an AdamicPanic for the bridge to answer, so every
		// catch asks the runtime whether the value it caught is a panic. The test is the value's identity,
		// never state a module keeps: a Worker's async handler interleaves requests at every await, so a
		// flag shared between them would leak from one request into another.
		javascriptEmitter.panicIdentityUsed = true
		panicking := ""
		if statement.HasFinally {
			// A finally has no caught value to test, so a catch around the try sees every throw, records
			// in a flag of this try's own whether it is a panic, and throws it on; the finally body is
			// skipped when it was. The body stays in the finally, never moved into a catch, so a return,
			// break or continue through it keeps JavaScript's own completion. With a catch of the
			// program's, the inner try holds that catch too, since a panic raised in it must skip the
			// finally as well.
			panicking = javascriptEmitter.temporary()
			javascriptEmitter.line("let %s = false;", panicking)
			if statement.HasCatch {
				javascriptEmitter.line("try {")
				javascriptEmitter.indent++
			}
		}
		javascriptEmitter.line("try {")
		javascriptEmitter.nested(statement.Body)
		if statement.HasCatch {
			caught := javascriptEmitter.temporary()
			javascriptEmitter.line("} catch (%s) {", caught)
			javascriptEmitter.indent++
			javascriptEmitter.line("if (adamicProcessExiting()) throw %s;", caught)
			javascriptEmitter.line("if (adamicIsPanic(%s)) throw %s;", caught, caught)
			// Stack exhaustion is terminal before user handlers or instrumentation run.
			javascriptEmitter.line(
				"if (%s instanceof RangeError && %s.message === %s) panic(%s);",
				caught,
				caught,
				quote("Maximum call stack size exceeded"),
				quote(stackOverflowMessage),
			)
			// Part 1 of a try is its catch taking the error (flow.Instruction.Part).
			javascriptEmitter.markLine(at, 1)
			if statement.CatchLocal >= 0 {
				javascriptEmitter.declare(statement.CatchLocal, caught)
			}
			javascriptEmitter.statements(statement.Catch)
			javascriptEmitter.indent--
		}
		if statement.HasFinally {
			if statement.HasCatch {
				javascriptEmitter.line("}")
				javascriptEmitter.indent--
			}
			unwinding := javascriptEmitter.temporary()
			javascriptEmitter.line("} catch (%s) {", unwinding)
			javascriptEmitter.line("\tif (adamicIsPanic(%s)) %s = true;", unwinding, panicking)
			javascriptEmitter.line("\tthrow %s;", unwinding)
			javascriptEmitter.line("} finally {")
			javascriptEmitter.indent++
			javascriptEmitter.line("if (!adamicProcessExiting() && !%s) {", panicking)
			javascriptEmitter.nested(statement.Finally)
			javascriptEmitter.line("}")
			javascriptEmitter.indent--
		}
		javascriptEmitter.line("}")
	default:
		// Invariant: every ir.Statement type lowering makes has a case above, so only a statement type added to ir
		// without one here reaches this, and the backend's first test of it stops here.
		panic(fmt.Sprintf("javascript: no JavaScript for %T", statement))
	}
}

func (javascriptEmitter *emitter) temporary() string {
	javascriptEmitter.labels++
	return fmt.Sprintf("temporary_%d", javascriptEmitter.labels)
}

// loop emits every loop as the native backend does: for (;;), the condition as an if that breaks,
// the body in a labeled block a continue breaks out of, then the per-iteration copies and the update.
func (javascriptEmitter *emitter) loop(at *ir.Statement, statement ir.Loop) {
	javascriptEmitter.labels++
	label := fmt.Sprintf("continue_%d", javascriptEmitter.labels)
	breakLabel := javascriptEmitter.temporary()
	javascriptEmitter.breakables = append(javascriptEmitter.breakables, breakLabel)
	javascriptEmitter.line("%s: for (;;) {", breakLabel)
	javascriptEmitter.indent++
	if !statement.CheckAfter {
		javascriptEmitter.statements(statement.Test)
		javascriptEmitter.line(
			"if (!%s) break;",
			javascriptEmitter.marked(at, 0, "("+javascriptEmitter.value(statement.Condition)+")"),
		)
	}
	for _, name := range statement.Labels {
		javascriptEmitter.line("source_continue_%s: {", name)
		javascriptEmitter.indent++
	}
	javascriptEmitter.continues = append(javascriptEmitter.continues, label)
	javascriptEmitter.line("%s: {", label)
	javascriptEmitter.nested(statement.Body)
	javascriptEmitter.line("}")
	javascriptEmitter.continues = javascriptEmitter.continues[:len(javascriptEmitter.continues)-1]
	for range statement.Labels {
		javascriptEmitter.indent--
		javascriptEmitter.line("}")
	}
	for _, local := range statement.PerIteration {
		if javascriptEmitter.program.Locals[local].Captured {
			javascriptEmitter.line(
				"%s = { value: %s.value, ready: %s.ready };",
				javascriptEmitter.cellName(local),
				javascriptEmitter.cellName(local),
				javascriptEmitter.cellName(local),
			)
		}
	}
	javascriptEmitter.statements(statement.Update)
	if statement.CheckAfter {
		javascriptEmitter.statements(statement.Test)
		javascriptEmitter.line(
			"if (!%s) break;",
			javascriptEmitter.marked(at, 0, "("+javascriptEmitter.value(statement.Condition)+")"),
		)
	}
	javascriptEmitter.indent--
	javascriptEmitter.line("}")
	javascriptEmitter.breakables = javascriptEmitter.breakables[:len(javascriptEmitter.breakables)-1]
}

func (javascriptEmitter *emitter) forOf(at *ir.Statement, statement ir.ForOf) {
	javascriptEmitter.labels++
	label := fmt.Sprintf("continue_%d", javascriptEmitter.labels)
	held, index := javascriptEmitter.temporary(), javascriptEmitter.temporary()
	javascriptEmitter.line("{")
	javascriptEmitter.indent++
	javascriptEmitter.markLine(at, 0)
	javascriptEmitter.line("const %s = %s;", held, javascriptEmitter.value(statement.Iterable))
	breakLabel := javascriptEmitter.temporary()
	javascriptEmitter.breakables = append(javascriptEmitter.breakables, breakLabel)
	javascriptEmitter.line("%s:", breakLabel)
	switch {
	case statement.MapPart == "keys" || statement.MapPart == "values":
		javascriptEmitter.line("for (const %s of %s.%s()) {", index, held, statement.MapPart)
	case statement.Iterable.Type() == ir.String || statement.MapPart != "" || statement.RegexIterator:
		// A string's code points, or a map's [key, value] entries.
		javascriptEmitter.line("for (const %s of %s) {", index, held)
	default:
		javascriptEmitter.line("for (let %s_index = 0; %s_index < %s.length; %s_index++) {", index, index, held, index)
		if statement.ElementCheck != nil {
			javascriptEmitter.line(
				"\tconst %s = %s;",
				index,
				javascriptEmitter.checkedElement(statement.ElementCheck, held, index+"_index", false),
			)
		} else {
			javascriptEmitter.line("\tconst %s = %s[%s_index];", index, held, index)
		}
	}
	javascriptEmitter.indent++
	for _, name := range statement.Labels {
		javascriptEmitter.line("source_continue_%s: {", name)
		javascriptEmitter.indent++
	}
	javascriptEmitter.continues = append(javascriptEmitter.continues, label)
	javascriptEmitter.line("%s: {", label)
	javascriptEmitter.indent++
	javascriptEmitter.markLine(at, 1)
	if statement.RegexIterator {
		javascriptEmitter.line("adamicRegExpMatch(%s);", index)
	}
	if statement.Pattern != nil {
		for _, binding := range statement.Pattern {
			javascriptEmitter.declare(binding.Local, fmt.Sprintf("%s[%s]", index, quote(binding.Field)))
		}
	} else {
		javascriptEmitter.declare(statement.Local, index)
	}
	javascriptEmitter.statements(statement.Body)
	javascriptEmitter.indent--
	javascriptEmitter.line("}")
	javascriptEmitter.continues = javascriptEmitter.continues[:len(javascriptEmitter.continues)-1]
	for range statement.Labels {
		javascriptEmitter.indent--
		javascriptEmitter.line("}")
	}
	javascriptEmitter.indent--
	javascriptEmitter.line("}")
	javascriptEmitter.indent--
	javascriptEmitter.line("}")
	javascriptEmitter.breakables = javascriptEmitter.breakables[:len(javascriptEmitter.breakables)-1]
}

var operators = map[ir.Operator]string{
	ir.Add:                "+",
	ir.Subtract:           "-",
	ir.Multiply:           "*",
	ir.Divide:             "/",
	ir.Remainder:          "%",
	ir.Power:              "**",
	ir.Less:               "<",
	ir.LessOrEqual:        "<=",
	ir.Greater:            ">",
	ir.GreaterOrEqual:     ">=",
	ir.Equal:              "===",
	ir.NotEqual:           "!==",
	ir.And:                "&&",
	ir.Or:                 "||",
	ir.BitAnd:             "&",
	ir.BitOr:              "|",
	ir.BitXor:             "^",
	ir.ShiftLeft:          "<<",
	ir.ShiftRight:         ">>",
	ir.ShiftRightUnsigned: ">>>",
}

// value is a JavaScript expression for a value. JavaScript evaluates left to right and short-circuits
// as the IR means, so nesting expressions keeps every order the native backend makes explicit.
func (javascriptEmitter *emitter) valueRaw(expression ir.Expression) string {
	switch expression := expression.(type) {
	case ir.ViewElement:
		return javascriptEmitter.checkedElement(&ir.ViewElementCheck{
			Contract: expression.Contract,
			Where:    expression.Where,
			View:     expression.View,
			ViewType: expression.ViewType,
		}, javascriptEmitter.value(expression.Array), javascriptEmitter.value(expression.Index), expression.Relative)
	case ir.TypedArrayNew:
		return "new " + typedArrayName(expression.Of) + "(" + javascriptEmitter.value(expression.Source) + ")"
	case ir.TypedArraySort:
		return javascriptEmitter.value(expression.Array) + ".sort()"
	case ir.TypedArrayFill:
		return javascriptEmitter.value(expression.Array) +
			".fill(" +
			javascriptEmitter.values(expression.Arguments) +
			")"
	case ir.TypedArraySet:
		return javascriptEmitter.value(expression.Array) +
			".set(" +
			javascriptEmitter.values(expression.Arguments) +
			")"
	case ir.TypedArraySubarray:
		return javascriptEmitter.value(expression.Array) +
			".subarray(" +
			javascriptEmitter.values(expression.Arguments) +
			")"
	case ir.ProcessCall:
		if expression.Operation == "performance" {
			javascriptEmitter.hostCalleeUsed = true
		}
		if expression.Operation == "handle" {
			javascriptEmitter.stdoutHandleUsed = true
		}
		if value, known := javascriptEmitter.nodeProcessCall(expression); known {
			return value
		}
		switch expression.Operation {
		case "exitCode":
			return "process.exitCode"
		case "setExitCode":
			return "(process.exitCode = " + javascriptEmitter.value(expression.Arguments[0]) + ")"
		case "exit":
			javascriptEmitter.processExitUsed = true
			return "adamicProcessExit(" + javascriptEmitter.value(expression.Arguments[0]) + ")"
		}
	case ir.NodeHostCall:
		return javascriptEmitter.nodeHostCall(expression)
	case ir.NodeFSFile:
		return javascriptEmitter.nodeFileSystemFile(expression)
	case ir.Await:
		return "(await " + javascriptEmitter.value(expression.Value) + ")"
	case ir.Yield:
		// A traced yield is a statement (tracedYield), its park and resume around it. Lowering makes a
		// yield only as ir.Evaluate (generators.go yieldStatement), so one here under tracing is a new
		// producer, said out loud rather than read as a trace that files the consumer under the generator.
		if javascriptEmitter.options.Suspend != nil {
			// Invariant: lowering makes a yield only as an ir.Evaluate statement, which tracedYield emits.
			panic("compiler bug: a yield outside statement position isn't traced (#7wn0t67)")
		}
		return "(yield " + javascriptEmitter.value(expression.Value) + ")"
	case ir.GeneratorNext:
		return "adamicGeneratorNext(" + javascriptEmitter.value(expression.Generator) + ")"
	case ir.IteratorNext:
		// Node's own generator gives its own { value, done }, a fresh one each call. A collection's
		// iterator's next is an AdamicClosure, never a function, so where one feeds the parameter
		// too, the step tests the kind first and calls it the way CallClosure calls a method's callee;
		// anything else is the loud default native's adamic_iterator_next has, in its words.
		if !expression.Collection {
			return "(" + javascriptEmitter.value(expression.Iterator) + ").next()"
		}
		message := "compiler bug: the hand-driven next() at " +
			expression.Site +
			" steps a value that is neither a generator nor a collection's iterator"
		return "((iterator) => adamicIsGenerator(iterator) ? iterator.next() : iterator instanceof AdamicCollectionIterator ? adamicCall(adamicCallee(iterator, " +
			quote("next") +
			"), []) : panic(" +
			quote(message) +
			"))(" +
			javascriptEmitter.value(expression.Iterator) +
			")"
	case ir.GeneratorDone:
		return "adamicGeneratorDone(" + javascriptEmitter.value(expression.Generator) + ")"
	case ir.IterableOf:
		// The generator itself, or the Map, Set or array (#8vcnjma), where an Iterable<T> slot holds it.
		return javascriptEmitter.value(expression.Value)
	case ir.IsGenerator:
		return "adamicIsGenerator(" + javascriptEmitter.value(expression.Value) + ")"
	case ir.IsCollectionIterator:
		return "(" + javascriptEmitter.value(expression.Value) + " instanceof AdamicCollectionIterator)"
	case ir.IsMapOrSet:
		// Node's own Map and Set, which MapNew and SetNew make, read from the value as native reads its
		// heap kind. The value is named once, as a call's argument.
		return "((value) => value instanceof Map || value instanceof Set)(" +
			javascriptEmitter.value(expression.Value) +
			")"
	case ir.IsRegExpGroups:
		// A match's groups object is V8's own, whose prototype is null, and no object this backend makes has a
		// null prototype, so the prototype tells groups from a program's object of the same type.
		return "(Object.getPrototypeOf(" + javascriptEmitter.value(expression.Value) + ") === null)"
	case ir.ObjectTag:
		// Node's own answer for the real value: its own objects' tags, and the iterator wrappers' [Symbol.toStringTag]
		// (library_map_set.go), so a program's own object of an iterator's type answers [object Object], as on Node.
		return "Object.prototype.toString.call(" + javascriptEmitter.value(expression.Value) + ")"
	case ir.PromiseValue:
		name := "resolve"
		if expression.Reject {
			name = "reject"
		}
		value := ""
		if expression.Value != nil {
			value = javascriptEmitter.value(expression.Value)
		}
		return "Promise." + name + "(" + value + ")"
	case ir.RegExpNew:
		if expression.Arguments != nil {
			return "new RegExp(" + javascriptEmitter.values(expression.Arguments) + ")"
		}
		program := javascriptEmitter.program.Regexps[expression.Index]
		return "new RegExp(" + quote(program.Pattern) + ", " + quote(program.Flags) + ")"
	case ir.RegExpCall:
		if expression.Replacement != nil {
			return javascriptEmitter.regexReplacement(expression)
		}
		value := javascriptEmitter.value(expression.Value)
		switch expression.Method {
		case "iteratorDone":
			return value + ".done"
		case "exec":
			return "adamicRegExpMatch(" + value + ".exec(" + javascriptEmitter.values(expression.Arguments) + "))"
		case "match":
			return "adamicRegExpMatchString(" + value + ", " + javascriptEmitter.values(expression.Arguments) + ")"
		case "next":
			return "adamicRegExpMatchNext(" + value + ".next())"
		}
		return value + "." + expression.Method + "(" + javascriptEmitter.values(expression.Arguments) + ")"
	case ir.RegExpGroup:
		operator := "["
		if expression.Optional {
			operator = "?.["
		}
		return javascriptEmitter.value(expression.Object) + operator + quote(expression.Name) + "]"
	case ir.RegExpProperty:
		read := javascriptEmitter.value(expression.Array) + "[" + quote(expression.Name) + "]"
		if expression.Optional {
			read = javascriptEmitter.value(expression.Array) + "?.[" + quote(expression.Name) + "]"
		}
		if expression.Name == "indices" {
			// Node makes each [start, end] pair, which RegExpIndicesArray types as a tuple; groups holds the same
			// pairs.
			return "((indices) => { indices?.forEach((pair) => pair !== undefined && adamicTuple(pair)); return indices; })(" +
				read +
				")"
		}
		return read
	case ir.HasProperty:
		return "adamicDynamicHas(" + javascriptEmitter.value(expression.Object) + ", " + quote(expression.Name) + ")"
	case ir.DynamicProperty:
		return "adamicDynamicRead(" + javascriptEmitter.value(expression.Object) + ", " + quote(expression.Name) + ")"
	case ir.DynamicKeyedProperty:
		return "adamicDynamicGet(" +
			javascriptEmitter.value(expression.Object) +
			", " +
			javascriptEmitter.value(expression.Key) +
			")"
	case ir.Null:
		return "null"
	case ir.IsNull:
		if expression.AlwaysFalse {
			return "(" + javascriptEmitter.value(expression.Value) + ", false)"
		}
		return "(" + javascriptEmitter.value(expression.Value) + " === null)"
	case ir.NumberConstant:
		return number(expression.Value)
	case ir.BooleanConstant:
		return strconv.FormatBool(expression.Value)
	case ir.StringConstant:
		return quote(javascriptEmitter.program.Strings[expression.Index])
	case ir.Read:
		if expression.Unset &&
			javascriptEmitter.program.Locals[expression.Local].Global &&
			!javascriptEmitter.program.Locals[expression.Local].Hoisted {
			return fmt.Sprintf(
				"(%s_declared ? %s : adamicUnready(%s))",
				readyName(expression.Local),
				javascriptEmitter.variable(expression.Local),
				quote(javascriptEmitter.program.Locals[expression.Local].Name),
			)
		}
		if expression.Readiness != "" {
			message := fmt.Sprintf(
				"read before assignment: variable '%s' in %s",
				javascriptEmitter.program.Locals[expression.Local].Name,
				expression.Readiness,
			)
			return fmt.Sprintf(
				"(%s ? %s : panic(%s))",
				javascriptEmitter.localReady(expression.Local),
				javascriptEmitter.variable(expression.Local),
				quote(message),
			)
		}
		if expression.Checked {
			return fmt.Sprintf(
				"(%s ? %s : adamicUnready(%s))",
				javascriptEmitter.ready(expression.Local),
				javascriptEmitter.variable(expression.Local),
				quote(javascriptEmitter.program.Locals[expression.Local].Name),
			)
		}
		return javascriptEmitter.variable(expression.Local)
	case ir.Truthy:
		return "!!(" + javascriptEmitter.value(expression.Value) + ")"
	case ir.Void:
		return "(void " + javascriptEmitter.value(expression.Value) + ")"
	case ir.Comma:
		return "(" + javascriptEmitter.value(expression.Left) + ", " + javascriptEmitter.value(expression.Right) + ")"
	case ir.Effects:
		return javascriptEmitter.effects(expression)
	case ir.LogicalAssignment:
		return javascriptEmitter.logicalAssignment(expression)
	case ir.Logical:
		operator := "&&"
		if expression.KeepTruthy {
			operator = "||"
		}
		return "(" +
			javascriptEmitter.value(expression.Left) +
			" " +
			operator +
			" " +
			javascriptEmitter.value(expression.Right) +
			")"
	case ir.Unary:
		operator := map[ir.Operator]string{
			ir.Negate: "-",
			ir.Plus:   "+",
			ir.Not:    "!",
			ir.BitNot: "~",
		}[expression.Operator]
		return "(" + operator + javascriptEmitter.value(expression.Operand) + ")"
	case ir.Binary:
		return "(" +
			javascriptEmitter.value(expression.Left) +
			" " +
			operators[expression.Operator] +
			" " +
			javascriptEmitter.value(expression.Right) +
			")"
	case ir.HasAccessor:
		return "adamicFindAccessor(" +
			javascriptEmitter.value(expression.Object) +
			", " +
			quote(expression.Name) +
			") !== undefined"
	case ir.InstanceOf:
		if expression.Exact {
			return fmt.Sprintf(
				"adamicClassIdentities.get(%s) === %d",
				javascriptEmitter.value(expression.Value),
				expression.Class,
			)
		}
		return fmt.Sprintf("adamicInstanceOf(%s, %d)", javascriptEmitter.value(expression.Value), expression.Class)
	case ir.Call:
		if expression.Accessor != "" {
			object := javascriptEmitter.value(expression.Arguments[0])
			if expression.Setter {
				return "adamicSetAccessor(" +
					object +
					", " +
					quote(expression.Accessor) +
					", " +
					javascriptEmitter.value(expression.Arguments[1]) +
					")"
			}
			return "adamicGetAccessor(" + object + ", " + quote(expression.Accessor) + ")"
		}
		values := javascriptEmitter.callValues(expression.Arguments, expression.Spread)
		if expression.RestPacked &&
			javascriptEmitter.program.Functions[expression.Function].RestElement != 0 &&
			len(expression.Arguments) > 0 {
			flags := make([]bool, len(expression.Arguments))
			flags[len(flags)-1] = true
			values = javascriptEmitter.callValues(expression.Arguments, flags)
		}
		count := ""
		if expression.ArgumentCount != nil {
			count = ", " + javascriptEmitter.value(expression.ArgumentCount)
		}
		if expression.ForwardCount && javascriptEmitter.function.ArgumentsCount != 0 {
			count = ", " + javascriptEmitter.name(javascriptEmitter.function.ArgumentsCount-1)
		}
		if expression.Virtual != 0 {
			if len(expression.Spread) == 0 {
				arguments := []string{
					javascriptEmitter.value(expression.Arguments[0]),
					strconv.Itoa(expression.Virtual - 1),
				}
				for _, argument := range expression.Arguments[1:] {
					arguments = append(arguments, javascriptEmitter.value(argument))
				}
				return "adamicVirtual(" + strings.Join(arguments, ", ") + ")"
			}
			return "adamicVirtual(" +
				javascriptEmitter.value(expression.Arguments[0]) +
				", " +
				strconv.Itoa(expression.Virtual-1) +
				", ...[" +
				javascriptEmitter.callValues(expression.Arguments[1:], tailSpreads(expression.Spread)) +
				"])"
		}
		if javascriptEmitter.program.Functions[expression.Function].ArgumentsCount != 0 {
			return "adamicDirect(" +
				functionName(javascriptEmitter.program, expression.Function) +
				", [" +
				values +
				"]" +
				count +
				")"
		}
		return functionName(javascriptEmitter.program, expression.Function) + "(" + values + ")"
	case ir.NumberToString:
		return "String(" + javascriptEmitter.value(expression.Value) + ")"
	case ir.BooleanToString:
		return "String(" + javascriptEmitter.value(expression.Value) + ")"
	case ir.Concat:
		parts := []string{}
		for _, part := range expression.Parts {
			parts = append(parts, javascriptEmitter.value(part))
		}
		if len(parts) == 1 {
			return parts[0]
		}
		return "(" + strings.Join(parts, " + ") + ")"
	case ir.Conditional:
		return "(" +
			javascriptEmitter.value(expression.Condition) +
			" ? " +
			javascriptEmitter.value(expression.WhenTrue) +
			" : " +
			javascriptEmitter.value(expression.WhenNot) +
			")"
	case ir.ObjectLiteral:
		if expression.Tuple {
			elements := []string{}
			for _, field := range expression.Fields {
				elements = append(elements, javascriptEmitter.value(field.Value))
			}
			return "adamicTuple([" + strings.Join(elements, ", ") + "])"
		}
		spreadValue := ""
		fields := []string{}
		if len(expression.Methods) > 0 {
			fields = append(fields, "__proto__: "+javascriptEmitter.prototype(expression.Methods))
		}
		if expression.Spread != nil {
			spread := javascriptEmitter.value(expression.Spread)
			if expression.SpreadWith {
				// Native builds this literal with adamic_object_spread_with, which stops on a source not stored as a
				// plain object or a class instance, so the same source stops here, with the same words, rather than
				// copying the keys Node copies (ir.SpreadWithSourceStop).
				spread = "adamicSpreadWithSource(" + spread + ")"
			}
			if expression.SpreadReadiness != "" {
				spread = "adamicSpreadFields(" + spread + ", " + quote(expression.SpreadReadiness) + ")"
			}
			if len(javascriptEmitter.program.CheckedFields) != 0 {
				spreadValue = spread
				spread = "adamicSpreadSource"
			}
			fields = append(fields, "..."+spread)
		}
		for _, field := range expression.Fields {
			if field.Absent {
				continue
			}
			fields = append(fields, objectKey(field.Name)+": "+javascriptEmitter.value(field.Value))
		}
		object := "({" + strings.Join(fields, ", ") + "})"
		if expression.Class != 0 {
			object = fmt.Sprintf("adamicClass(%s, %d)", object, expression.Class)
		}
		unready := []string{}
		for _, field := range expression.Fields {
			if field.Uninitialized && !field.Unset || field.Absent {
				unready = append(unready, quote(field.Name))
			}
		}
		if len(unready) > 0 {
			object = "adamicUninitializedFields(" + object + ", [" + strings.Join(unready, ", ") + "])"
		}
		if len(javascriptEmitter.program.CheckedFields) != 0 || jsConstructionFields(expression.Fields) {
			types := []string{}
			for _, field := range expression.Fields {
				representation := viewFieldRepresentation(field.Value)
				if field.Uninitialized && field.Value.Type() == ir.Union {
					representation = int(ir.Union)
				}
				types = append(types, objectKey(field.Name)+": "+fmt.Sprint(representation))
			}
			parentTypes := ""
			if spreadValue != "" {
				parentTypes = "...adamicFieldRepresentations.get(adamicSpreadSource), "
			}
			object = "adamicRecordFieldTypes(" + object + ", {" + parentTypes + strings.Join(types, ", ") + "})"
			if spreadValue != "" {
				object = "((adamicSpreadSource) => " + object + ")(" + spreadValue + ")"
			}
		}
		if expression.Record {
			// An entries record is a record natively (entries_records.go), so it carries the mark (recordRuntime), of
			// references, as native always makes one.
			object = "adamicRecord(" + object + ", \"reference\")"
		}
		return object
	case ir.PhantomMember:
		operator := "["
		if expression.Optional {
			operator = "?.["
		}
		return "(" + javascriptEmitter.value(expression.Value) + ")" + operator + quote(expression.Name) + "]"
	case ir.Property:
		return javascriptEmitter.objectFieldRead(expression)
	case ir.ArrayLiteral:
		elements := []string{}
		for index, element := range expression.Elements {
			if expression.Spread != nil && expression.Spread[index] {
				elements = append(elements, "..."+javascriptEmitter.value(element))
			} else {
				elements = append(elements, javascriptEmitter.value(element))
			}
		}
		// An array, never a tuple: every tuple-typed literal lowers as an ObjectLiteral marked Tuple
		// (lower's tupleLiteral), which the case above marks. Marking an array as one would let a checked
		// view that wants an object admit it (adamicViewObject, the untagged matcher), where native's
		// view check finds an array and stops (#nazvcep).
		array := "[" + strings.Join(elements, ", ") + "]"
		if len(expression.Metadata) != 0 {
			types := []string{}
			for _, field := range expression.Metadata {
				types = append(types, objectKey(field.Name)+": "+fmt.Sprint(field.Value.Type()))
			}
			array = "adamicRecordFieldTypes(" + array + ", {" + strings.Join(types, ", ") + "})"
		}
		return array
	case ir.FunctionLength:
		// Read the AdamicClosure's runtime source arity, which bind snapshots.
		if expression.Optional {
			return javascriptEmitter.value(expression.Function) + "?.length"
		}
		return javascriptEmitter.value(expression.Function) + ".length"
	case ir.Length:
		if expression.Optional {
			return javascriptEmitter.value(expression.Array) + "?.length"
		}
		return javascriptEmitter.value(expression.Array) + ".length"
	case ir.StringLength:
		if expression.Optional {
			return javascriptEmitter.value(expression.Value) + "?.length"
		}
		return javascriptEmitter.value(expression.Value) + ".length"
	case ir.JSONEncode:
		return javascriptEmitter.jsonEncode(expression)
	case ir.JSONDecode:
		return javascriptEmitter.jsonDecode(expression)
	case ir.JSONStringify:
		value := javascriptEmitter.value(expression.Value)
		replacer, space := "undefined", "undefined"
		if expression.Replacer != nil {
			replacer = javascriptEmitter.value(expression.Replacer)
		}
		if expression.Space != nil {
			space = javascriptEmitter.value(expression.Space)
		}
		return "adamicJSONStringify(" + value + ", " + replacer + ", " + space + ")"
	case ir.JSONNull:
		return "null"
	case ir.MathCall:
		if expression.Spread != nil {
			return "Math." + expression.Function + "(..." + javascriptEmitter.value(expression.Spread) + ")"
		}
		return "Math." + expression.Function + "(" + javascriptEmitter.values(expression.Arguments) + ")"
	case ir.StringFromCodes:
		codes := javascriptEmitter.values(expression.Codes)
		if expression.Spread != nil {
			codes = "..." + javascriptEmitter.value(expression.Spread)
		}
		if expression.CodePoints {
			return "String.fromCodePoint(" + codes + ")"
		}
		return "String.fromCharCode(" + codes + ")"
	case ir.NodeBufferCall:
		return javascriptEmitter.nodeBufferCall(expression)
	case ir.RecordCoalesce:
		return "((r,k,make) => adamicRecordGet(r,k) ?? adamicRecordSet(r,k,make()))(" +
			javascriptEmitter.value(expression.Record) +
			", " +
			javascriptEmitter.value(expression.Key) +
			", () => " +
			javascriptEmitter.value(expression.Value) +
			")"
	case ir.RecordCall:
		return javascriptEmitter.recordCall(expression)
	case ir.RecordLiteral:
		return javascriptEmitter.recordLiteral(expression)
	case ir.ObjectCall:
		if expression.Checked {
			return javascriptEmitter.checkedObjectEnumeration(expression)
		}
		if expression.Method == "hasOwnErrorView" {
			return "adamicHasOwnErrorView(" + javascriptEmitter.values(expression.Arguments) + ")"
		}
		if expression.Method == "entries" {
			return "Object.entries(" + javascriptEmitter.values(expression.Arguments) + ").map(adamicTuple)"
		}
		if expression.Method == "keys" {
			return "adamicHostKeys(" + javascriptEmitter.values(expression.Arguments) + ")"
		}
		return "Object." + expression.Method + "(" + javascriptEmitter.values(expression.Arguments) + ")"
	case ir.NumberCall:
		if expression.Function == "toBoolean" {
			return "Boolean(" + javascriptEmitter.values(expression.Arguments) + ")"
		}
		if expression.Function == "prototypeHasOwnProperty" {
			return "Number.prototype.hasOwnProperty(" + javascriptEmitter.values(expression.Arguments) + ")"
		}
		if expression.Function == "convert" {
			return "Number(" + javascriptEmitter.values(expression.Arguments) + ")"
		}
		return "Number." + expression.Function + "(" + javascriptEmitter.values(expression.Arguments) + ")"
	case ir.ToFixed:
		return javascriptEmitter.value(expression.Value) +
			".toFixed(" +
			javascriptEmitter.value(expression.Digits) +
			")"
	case ir.NumberFormat:
		argument := ""
		if expression.Argument != nil {
			argument = javascriptEmitter.value(expression.Argument)
		}
		return javascriptEmitter.value(expression.Value) + "." + expression.Method + "(" + argument + ")"
	case ir.Undefined:
		return "undefined"
	case ir.IsUndefined:
		return "(" + javascriptEmitter.value(expression.Value) + " === undefined)"
	case ir.Unwrap:
		if expression.Proven {
			return javascriptEmitter.value(expression.Value)
		}
		// Checked as native checks it: the checker narrowed undefined away, but a call may have put it back.
		return "adamicDefined(" + javascriptEmitter.value(expression.Value) + ", " + quote(narrowedAwayMessage) + ")"
	case ir.Defined:
		return javascriptEmitter.defined(expression, javascriptEmitter.value(expression.Value))
	case ir.MaybeOf:
		if expression.Value == nil {
			return "undefined"
		}
		return javascriptEmitter.value(expression.Value)
	case ir.Box:
		return javascriptEmitter.value(expression.Value)
	case ir.MakeError:
		if expression.Name != nil {
			name, constant := expression.Name.(ir.StringConstant)
			if !constant {
				// Invariant: lowering names an error only with lowering.constant of its class, a string constant.
				panic("compiler bug: a named error needs a string constant")
			}
			class := javascriptEmitter.program.Strings[name.Index]
			switch class {
			case "TypeError", "RangeError", "ReferenceError", "SyntaxError":
				// The constructor keeps name inherited until the program writes its own.
				return "new " + class + "(" + javascriptEmitter.value(expression.Message) + ")"
			default:
				// Invariant: lowering names an error only for the errorClasses other than Error itself, the four
				// classes the case above lists.
				panic("compiler bug: unsupported named error " + class)
			}
		}
		return "new Error(" + javascriptEmitter.value(expression.Message) + ")"
	case ir.WeakOf:
		// A plain reference: Node keeps what it points to as long as anything does, which is what the
		// source on Node does too (docs/memory.md says where native differs).
		return javascriptEmitter.value(expression.Value)
	case ir.WeakTarget:
		return javascriptEmitter.value(expression.Value)
	case ir.Narrow:
		if expression.Checked {
			value := javascriptEmitter.value(expression.Value)
			if expression.ReferencesMessage != "" {
				// The record's kind, as its mark names it (recordRuntime), where native reads its shape's.
				return fmt.Sprintf(
					"adamicDictionaryView(%s, %s, %s)",
					value,
					quote(expression.Message),
					quote(expression.ReferencesMessage),
				)
			}
			return fmt.Sprintf(
				"adamicPlaceholderNarrow(%s, %d, %s)",
				value,
				expression.To.Present(),
				quote(expression.Message),
			)
		}
		return javascriptEmitter.value(expression.Value)
	case ir.ArrayIsArray:
		return "Array.isArray(" + javascriptEmitter.value(expression.Value) + ")"
	case ir.RecordStorage:
		// A record and a fixed object are both plain objects here, and reading a key reads either, so
		// a weak field read takes the record's read, value check and all, as native takes it for a
		// record. A fixed object's field holds its declared type already, so the check passes there.
		return "(" + javascriptEmitter.value(expression.Value) + ", true)"
	case ir.TypeOf:
		return "adamicTypeOf(" + javascriptEmitter.value(expression.Value) + ")"
	case ir.UnionToString:
		return "String(" + javascriptEmitter.value(expression.Value) + ")"
	case ir.UnknownKind:
		return "adamicUnknownKind(" + javascriptEmitter.value(expression.Value) + ")"
	case ir.OwnFunction:
		return "((object) => adamicHostCheck(object, " +
			quote(expression.Name) +
			") && Object.hasOwn(object, " +
			quote(expression.Name) +
			") && object[" +
			quote(expression.Name) +
			"] instanceof AdamicClosure)(" +
			javascriptEmitter.value(expression.Object) +
			")"
	case ir.ErrorToString:
		// The toString of the error's class, as native's adamic_error_to_string: a Node-coded error's
		// class has its own, name [code]: message, and every other error's is Error.prototype.toString.
		// An own toString on the error isn't asked, as natively.
		return "((error) => Object.getPrototypeOf(error).toString.call(error))(" +
			javascriptEmitter.value(expression.Value) +
			")"
	case ir.ArrayOfScalars:
		return "adamicArrayOfScalars(" + javascriptEmitter.value(expression.Array) + ")"
	case ir.JoinEnter:
		return "adamicJoinEnter(" + javascriptEmitter.value(expression.Array) + ")"
	case ir.JoinLeave:
		return "adamicJoinLeave()"
	case ir.MaybeToString:
		return "String(" + javascriptEmitter.value(expression.Value) + ")"
	case ir.Coalesce:
		if expression.Panic != nil {
			return "(" +
				javascriptEmitter.value(expression.Value) +
				" ?? panic(" +
				javascriptEmitter.value(expression.Panic) +
				"))"
		}
		return "(" +
			javascriptEmitter.value(expression.Value) +
			" ?? " +
			javascriptEmitter.value(expression.Fallback) +
			")"
	case ir.ArrayPush:
		return javascriptEmitter.value(expression.Array) + ".push(" + javascriptEmitter.value(expression.Value) + ")"
	case ir.ArrayJoin:
		return javascriptEmitter.value(expression.Array) +
			".join(" +
			javascriptEmitter.value(expression.Separator) +
			")"
	case ir.CharCodeAt:
		return javascriptEmitter.value(expression.Value) +
			".charCodeAt(" +
			javascriptEmitter.value(expression.Index) +
			")"
	case ir.Trim:
		return javascriptEmitter.value(expression.Value) + ".trim()"
	case ir.StringCall:
		return javascriptEmitter.value(expression.Value) +
			"." +
			expression.Method +
			"(" +
			javascriptEmitter.values(expression.Arguments) +
			")"
	case ir.CodePoints:
		return "[..." + javascriptEmitter.value(expression.Value) + "]"
	case ir.ArrayIndex:
		if expression.Relative {
			return javascriptEmitter.value(expression.Array) + ".at(" + javascriptEmitter.value(expression.Index) + ")"
		}
		if expression.Optional {
			return javascriptEmitter.value(expression.Array) + "?.[" + javascriptEmitter.value(expression.Index) + "]"
		}
		return javascriptEmitter.value(expression.Array) + "[" + javascriptEmitter.value(expression.Index) + "]"
	case ir.ArraySearch:
		method := ".indexOf("
		if expression.Includes {
			method = ".includes("
		}
		if expression.Last {
			method = ".lastIndexOf("
		}
		arguments := []ir.Expression{expression.Value}
		if expression.From != nil {
			arguments = append(arguments, expression.From)
		}
		return javascriptEmitter.value(expression.Array) + method + javascriptEmitter.values(arguments) + ")"
	case ir.ArrayFrom:
		return "adamicFrom(" +
			javascriptEmitter.value(expression.Length) +
			", " +
			javascriptEmitter.value(expression.Callback) +
			")"
	case ir.ArrayReverse:
		return javascriptEmitter.value(expression.Array) + ".reverse()"
	case ir.ArrayFill:
		if expression.Array == nil {
			return "new Array(" +
				javascriptEmitter.value(expression.Length) +
				").fill(" +
				javascriptEmitter.value(expression.Value) +
				")"
		}
		arguments := []ir.Expression{expression.Value}
		if expression.Start != nil {
			arguments = append(arguments, expression.Start)
		}
		if expression.End != nil {
			arguments = append(arguments, expression.End)
		}
		return javascriptEmitter.value(expression.Array) + ".fill(" + javascriptEmitter.values(arguments) + ")"
	case ir.ArraySplice:
		arguments := []ir.Expression{expression.Start}
		if expression.Count != nil {
			arguments = append(arguments, expression.Count)
			arguments = append(arguments, expression.Items...)
		}
		return javascriptEmitter.value(expression.Array) + ".splice(" + javascriptEmitter.values(arguments) + ")"
	case ir.ArrayConcat:
		return javascriptEmitter.value(expression.Array) +
			".concat(" +
			javascriptEmitter.values(expression.Others) +
			")"
	case ir.ArrayReduce:
		if expression.ElementCheck != nil {
			return javascriptEmitter.checkedArrayRoad(
				expression.Array,
				expression.Callback,
				expression.Initial,
				"reduce",
				expression.ElementCheck,
				false,
				"",
			)
		}
		return "adamicReduce(" +
			javascriptEmitter.value(expression.Array) +
			", " +
			javascriptEmitter.value(expression.Callback) +
			", " +
			javascriptEmitter.value(expression.Initial) +
			")"
	case ir.StringIndex:
		return javascriptEmitter.value(expression.Value) + "[" + javascriptEmitter.value(expression.Index) + "]"
	case ir.CheckedCast:
		if expression.CheckedFields {
			return "adamicCheckedViewCast(" +
				javascriptEmitter.value(expression.Value) +
				", " +
				quote(expression.Field) +
				", " +
				fmt.Sprint(expression.FieldType) +
				", [" +
				javascriptEmitter.values(expression.Allowed) +
				"], " +
				quote(expression.Message) +
				")"
		}
		return "adamicCast(" +
			javascriptEmitter.value(expression.Value) +
			", " +
			quote(expression.Field) +
			", [" +
			javascriptEmitter.values(expression.Allowed) +
			"], " +
			quote(expression.Message) +
			")"
	case ir.ArrayPop:
		return javascriptEmitter.value(expression.Array) + ".pop()"
	case ir.ObjectKeys:
		return "adamicHostKeys(" + javascriptEmitter.value(expression.Object) + ")"
	case ir.ClosureSelf:
		return "self"
	case ir.LibraryGlobal:
		return expression.Name
	case ir.BoundMethod:
		return fmt.Sprintf(
			"adamicBindMethod(%s, %s, %t, (target, receiver) => %s(target, receiver%s))",
			javascriptEmitter.value(expression.Object),
			quote(expression.Name),
			expression.Optional,
			functionName(javascriptEmitter.program, expression.Factory),
			func() string {
				if len(expression.Fixed) == 0 {
					return ""
				}
				return ", " + javascriptEmitter.values(expression.Fixed)
			}(),
		)
	case ir.BoundClosure:
		target := javascriptEmitter.program.Functions[expression.Function]
		cells := []string{}
		for _, local := range target.Environment {
			cells = append(cells, javascriptEmitter.cell(local))
		}
		return fmt.Sprintf(
			"new AdamicClosure(%s, [%s], %t, Math.max(0, (%s.value?.length ?? 0) - %d))",
			functionName(javascriptEmitter.program, expression.Function),
			strings.Join(cells, ", "),
			target.Receiver,
			javascriptEmitter.cell(target.Environment[0]),
			expression.Fixed,
		)
	case ir.MakeClosure:
		if javascriptEmitter.program.Functions[expression.Function].Source.Role == "host_realpath" {
			return "Object.assign(adamicNodeFSFile.realpathSync.native, {code: (self, values) => adamicNodeFSFile.realpathSync.native(...values)})"
		}
		cells := []string{}
		for _, local := range javascriptEmitter.program.Functions[expression.Function].Environment {
			cells = append(cells, javascriptEmitter.cell(local))
		}
		target := javascriptEmitter.program.Functions[expression.Function]
		if target.NestedParent > 0 {
			if identity := javascriptEmitter.program.Functions[target.NestedParent-1].FrameIdentity; identity > 0 {
				return fmt.Sprintf(
					"adamicCanonical(%s, %s, [%s], %d)",
					javascriptEmitter.cell(identity-1),
					functionName(javascriptEmitter.program, expression.Function),
					strings.Join(cells, ", "),
					target.SourceLength,
				)
			}
		}
		return fmt.Sprintf(
			"new AdamicClosure(%s, [%s], %t, %d)",
			functionName(javascriptEmitter.program, expression.Function),
			strings.Join(cells, ", "),
			target.Receiver,
			target.SourceLength,
		)
	case ir.CallClosure:
		if (expression.Bound || expression.Direct > 0) && expression.Optional {
			// Invariant: a bound call's target and a sibling's code are always there, and lowering makes neither
			// optional.
			panic("compiler bug: an optional call of a bound target or a sibling's code")
		}
		if expression.Bound {
			return "adamicBoundCall(self, [" +
				javascriptEmitter.callValues(expression.Arguments, expression.Spread) +
				"])"
		}
		if expression.Direct > 0 {
			return fmt.Sprintf(
				"%s(%s, [%s])",
				functionName(javascriptEmitter.program, expression.Direct-1),
				javascriptEmitter.value(expression.Closure),
				javascriptEmitter.values(expression.Arguments),
			)
		}
		if property, check, isMethod := ir.MethodCallee(expression.Closure); isMethod {
			if check != nil && property.Optional {
				// Invariant: lower's callClosure keeps a checked o?.m() on the plain road.
				panic("compiler bug: a checked method callee read through ?.")
			}
			if expression.Optional {
				if property.View != "" {
					// Invariant: lowering stops an optional call through a checked view (unemittableCheckedViewRead).
					panic("compiler bug: an optional call through a checked view")
				}
				// object.name?.(...): undefined, with the arguments not evaluated, where the object has
				// no function value or method by that name, or its field holds undefined; and through
				// object?.name?.(...), where the object is undefined or null. A checked callee's own check
				// (a Defined or a non-null assertion) isn't made here: the call's ?. tests what the lookup finds, as
				// Node's does.
				return "adamicOptionalMethodCall(" +
					javascriptEmitter.value(property.Object) +
					", " +
					quote(property.Name) +
					", () => [" +
					javascriptEmitter.callValues(expression.Arguments, expression.Spread) +
					"], " +
					strconv.FormatBool(property.Optional) +
					")"
			}
			if property.View != "" {
				property.Method = false
				callee, checked := readUnionViewAt(javascriptEmitter, property, "receiver")
				if !checked {
					// Invariant: lowering stops a checked view read it can't emit (unemittableCheckedViewRead), so
					// a callable field read through a view here always has a contract readUnionViewAt reads.
					panic("compiler bug: unavailable callable view read")
				}
				if check != nil {
					callee = javascriptEmitter.methodCalleeCheck(check, callee)
				}
				arguments := javascriptEmitter.callValues(expression.Arguments, expression.Spread)
				return "((receiver)=>((fn)=>adamicCall(fn,fn.receiver ? [receiver," +
					arguments +
					"] : [" +
					arguments +
					"]))(" +
					callee +
					"))(" +
					javascriptEmitter.value(property.Object) +
					")"
			}
			if property.Optional {
				// object?.name(...): undefined, with nothing looked up or evaluated, where the object is.
				return "adamicOptionalCall(" +
					javascriptEmitter.value(property.Object) +
					", " +
					quote(property.Name) +
					", () => [" +
					javascriptEmitter.callValues(expression.Arguments, expression.Spread) +
					"])"
			}
			if check != nil {
				// A narrowed o.m() or an asserted o.m!(): the check on what the lookup finds, after the
				// object and before the arguments, as native's (ir.MethodCallee).
				return "adamicCall(adamicCheckedCallee(" +
					javascriptEmitter.value(property.Object) +
					", " +
					quote(property.Name) +
					", (value) => " +
					javascriptEmitter.methodCalleeCheck(check, "value") +
					"), [" +
					javascriptEmitter.callValues(expression.Arguments, expression.Spread) +
					"])"
			}
			return "adamicCall(adamicCallee(" +
				javascriptEmitter.value(property.Object) +
				", " +
				quote(property.Name) +
				"), [" +
				javascriptEmitter.callValues(expression.Arguments, expression.Spread) +
				"])"
		}
		if expression.Optional {
			// callback?.(...): the function value read once, before the arguments, and undefined, with the
			// arguments not evaluated, where it is.
			return "adamicOptionalValueCall(" +
				javascriptEmitter.value(expression.Closure) +
				", () => [" +
				javascriptEmitter.callValues(expression.Arguments, expression.Spread) +
				"])"
		}
		return "adamicCall(" +
			javascriptEmitter.value(expression.Closure) +
			", [" +
			javascriptEmitter.callValues(expression.Arguments, expression.Spread) +
			"])"
	case ir.ArrayMap:
		if expression.ElementCheck != nil {
			return javascriptEmitter.checkedArrayRoad(
				expression.Array,
				expression.Callback,
				nil,
				"map",
				expression.ElementCheck,
				false,
				"",
			)
		}
		return "adamicMap(" +
			javascriptEmitter.value(expression.Array) +
			", " +
			javascriptEmitter.value(expression.Callback) +
			")"
	case ir.ArrayVisit:
		if expression.ElementCheck != nil {
			return javascriptEmitter.checkedArrayRoad(
				expression.Array,
				expression.Callback,
				nil,
				expression.Method,
				expression.ElementCheck,
				expression.SearchUndefined,
				expression.SearchElementName,
			)
		}
		if expression.Method == "find" ||
			expression.Method == "findIndex" ||
			expression.Method == "findLast" ||
			expression.Method == "findLastIndex" {
			return "adamicFind(" +
				javascriptEmitter.value(expression.Array) +
				", " +
				quote(expression.Method) +
				", " +
				javascriptEmitter.value(expression.Callback) +
				", " +
				strconv.FormatBool(expression.SearchUndefined) +
				", " +
				quote(expression.SearchElementName) +
				")"
		}
		return "adamicVisit(" +
			javascriptEmitter.value(expression.Array) +
			", " +
			quote(expression.Method) +
			", " +
			javascriptEmitter.value(expression.Callback) +
			")"
	case ir.StringIterator:
		return "adamicStringIterator(" + javascriptEmitter.value(expression.Value) + ")"
	case ir.CollectionIterator:
		return "adamicCollectionIterator(" +
			javascriptEmitter.value(expression.Collection) +
			", " +
			quote(expression.Part) +
			", " +
			strconv.FormatBool(expression.Set) +
			")"
	case ir.IntlCollatorCompareValue:
		return "adamicIntlCollatorCompare(" + javascriptEmitter.value(expression.Collator) + ")"
	case ir.IntlCollatorNew:
		return "adamicIntlCollator(" + javascriptEmitter.value(expression.Locale) + ")"
	case ir.MapNew:
		entries := []string{}
		for _, entry := range expression.Entries {
			entries = append(entries, "["+javascriptEmitter.value(entry[0])+", "+javascriptEmitter.value(entry[1])+"]")
		}
		if expression.Pairs != nil {
			return "new Map(" + javascriptEmitter.value(expression.Pairs) + ")"
		}
		return "new Map([" + strings.Join(entries, ", ") + "])"
	case ir.MapKeys:
		return "[..." + javascriptEmitter.value(expression.Map) + ".keys()]"
	case ir.MapValues:
		return "[..." + javascriptEmitter.value(expression.Map) + ".values()]"
	case ir.MapClear:
		return javascriptEmitter.value(expression.Map) + ".clear()"
	case ir.MapForEach:
		return "adamicCollectionVisit(" +
			javascriptEmitter.value(expression.Map) +
			", " +
			javascriptEmitter.value(expression.Callback) +
			")"
	case ir.MapGet:
		return javascriptEmitter.value(expression.Map) + ".get(" + javascriptEmitter.value(expression.Key) + ")"
	case ir.MapSet:
		return javascriptEmitter.value(expression.Map) +
			".set(" +
			javascriptEmitter.value(expression.Key) +
			", " +
			javascriptEmitter.value(expression.Value) +
			")"
	case ir.SetNew:
		if expression.Values == nil {
			return "new Set()"
		}
		return "new Set(" + javascriptEmitter.value(expression.Values) + ")"
	case ir.SetAdd:
		return javascriptEmitter.value(expression.Set) + ".add(" + javascriptEmitter.value(expression.Value) + ")"
	case ir.SetValues:
		return "[..." + javascriptEmitter.value(expression.Set) + "]"
	case ir.MapHas:
		return javascriptEmitter.value(expression.Map) + ".has(" + javascriptEmitter.value(expression.Key) + ")"
	case ir.MapDelete:
		return javascriptEmitter.value(expression.Map) + ".delete(" + javascriptEmitter.value(expression.Key) + ")"
	case ir.MapSize:
		return javascriptEmitter.value(expression.Map) + ".size"
	case ir.WeakCollectionNew:
		if expression.Set {
			return "new WeakSet()"
		}
		return "new WeakMap()"
	case ir.WeakSetAdd:
		return javascriptEmitter.value(expression.Set) + ".add(" + javascriptEmitter.value(expression.Key) + ")"
	case ir.WeakMapGet:
		return javascriptEmitter.value(expression.Map) + ".get(" + javascriptEmitter.value(expression.Key) + ")"
	case ir.WeakMapSet:
		return javascriptEmitter.value(expression.Map) +
			".set(" +
			javascriptEmitter.value(expression.Key) +
			", " +
			javascriptEmitter.value(expression.Value) +
			")"
	case ir.WeakCollectionHas:
		return javascriptEmitter.value(expression.Collection) + ".has(" + javascriptEmitter.value(expression.Key) + ")"
	case ir.WeakCollectionDelete:
		return javascriptEmitter.value(expression.Collection) +
			".delete(" +
			javascriptEmitter.value(expression.Key) +
			")"
	case ir.HasOwn:
		return "adamicHostHasOwn(" +
			javascriptEmitter.value(expression.Object) +
			", " +
			javascriptEmitter.value(expression.Key) +
			")"
	case ir.ParallelMap:
		return "adamicParallelMap(" +
			javascriptEmitter.value(expression.Items) +
			", " +
			javascriptEmitter.value(expression.Work) +
			")"
	case ir.ReadTextFile:
		return "readTextFile(" + javascriptEmitter.value(expression.Path) + ")"
	case ir.ProgramArguments:
		return "programArguments()"
	case ir.Utf8Length:
		return "utf8Length(" + javascriptEmitter.value(expression.Text) + ")"
	case ir.Utf8At:
		return "utf8At(" +
			javascriptEmitter.value(expression.Text) +
			", " +
			javascriptEmitter.value(expression.Index) +
			")"
	case ir.ReadDirectory:
		return "readDirectory(" + javascriptEmitter.value(expression.Path) + ")"
	case ir.FileStatus:
		return "fileStatus(" + javascriptEmitter.value(expression.Path) + ")"
	case ir.WriteTextFile:
		return "writeTextFile(" +
			javascriptEmitter.value(expression.Path) +
			", " +
			javascriptEmitter.value(expression.Text) +
			")"
	case ir.MapEntries:
		return "[..." + javascriptEmitter.value(expression.Map) + "].map(adamicTuple)"
	case ir.ArraySlice:
		return javascriptEmitter.value(expression.Array) +
			".slice(" +
			javascriptEmitter.values(expression.Arguments) +
			")"
	case ir.ArraySort:
		if expression.Callback != nil {
			return "adamicSort(" +
				javascriptEmitter.value(expression.Array) +
				", " +
				javascriptEmitter.value(expression.Callback) +
				")"
		}
		if javascriptEmitter.program.Functions[expression.Comparator].ArgumentsCount != 0 {
			return javascriptEmitter.value(expression.Array) +
				".sort((left, right) => adamicDirect(" +
				functionName(javascriptEmitter.program, expression.Comparator) +
				", [left, right]))"
		}
		return javascriptEmitter.value(expression.Array) +
			".sort(" +
			functionName(javascriptEmitter.program, expression.Comparator) +
			")"
	}
	// Invariant: every ir.Expression type lowering makes has a case above, so only an expression type added to ir
	// without one here reaches this, and the backend's first test of it stops here.
	panic(fmt.Sprintf("javascript: no JavaScript for %T", expression))
}

func (javascriptEmitter *emitter) values(expressions []ir.Expression) string {
	values := []string{}
	for _, expression := range expressions {
		values = append(values, javascriptEmitter.value(expression))
	}
	return strings.Join(values, ", ")
}

func zero(valueType ir.Type) string {
	switch valueType {
	case ir.Number:
		return "0"
	case ir.Boolean:
		return "false"
	case ir.String:
		return "''"
	}
	return "undefined"
}

// number is a double as a JavaScript literal that reads back as the same bits.
func number(value float64) string {
	switch {
	case value != value:
		return "NaN"
	case value > 1.7976931348623157e308:
		return "Infinity"
	case value < -1.7976931348623157e308:
		return "(-Infinity)"
	case value == 0 && 1/value < 0:
		return "(-0)"
	}
	return "(" + strconv.FormatFloat(value, 'g', -1, 64) + ")"
}

// objectKey writes a name as an object literal's key. A key spelled __proto__, plain or quoted, sets the
// literal's prototype in JavaScript instead of making an own field: lowering refuses that spelling in the
// program (internal/lower/object.go's PropertyAssignment refusal), and a literal's own prototype is
// written apart, as `__proto__: ` in ObjectLiteral's case. So any field or method the program named
// __proto__ some other way, a shorthand above all, is written computed, which always makes an own field,
// as native's does (#pyak7te).
func objectKey(name string) string {
	if name == "__proto__" {
		return "[" + quote(name) + "]"
	}
	return quote(name)
}

// quote is a JavaScript string literal for a string the checker gave as WTF-8: every code unit
// outside printable ASCII is written as \uXXXX, so a lone surrogate survives as itself.
func quote(text string) string {
	var builder strings.Builder
	builder.WriteByte('"')
	for index := 0; index < len(text); {
		lead := text[index]
		size := 1
		var point rune
		switch {
		case lead < 0x80:
			point = rune(lead)
		case lead < 0xe0:
			size, point = 2, rune(lead&0x1f)<<6|rune(text[index+1]&0x3f)
		case lead < 0xf0:
			size, point = 3, rune(lead&0x0f)<<12|rune(text[index+1]&0x3f)<<6|rune(text[index+2]&0x3f)
		default:
			size, point = 4, rune(
				lead&0x07,
			)<<18|rune(text[index+1]&0x3f)<<12|rune(text[index+2]&0x3f)<<6|rune(text[index+3]&0x3f)
		}
		index += size
		switch {
		case point == '"' || point == '\\':
			builder.WriteByte('\\')
			builder.WriteRune(point)
		case point >= 0x20 && point < 0x7f:
			builder.WriteRune(point)
		case point > 0xffff:
			point -= 0x10000
			fmt.Fprintf(&builder, "\\u%04x\\u%04x", 0xd800+(point>>10), 0xdc00+(point&0x3ff))
		default:
			fmt.Fprintf(&builder, "\\u%04x", point)
		}
	}
	builder.WriteByte('"')
	return builder.String()
}

// defined is a Defined's check of value, a JavaScript expression: the value, or the TypeError
// JavaScript throws reading through it, or the panic native's checkDefined makes, in its words.
func (javascriptEmitter *emitter) defined(defined ir.Defined, value string) string {
	if defined.Throws() {
		absent := "undefined"
		if defined.Null {
			absent = "null"
		}
		return "((value) => { if (value === " +
			absent +
			") throw new TypeError(" +
			quote(strings.TrimPrefix(defined.Message, "TypeError: ")) +
			"); return value; })(" +
			value +
			")"
	}
	if defined.Null {
		return "adamicDefinedNull(" + value + ", " + quote(defined.Message) + ")"
	}
	return "adamicDefined(" + value + ", " + quote(defined.Message) + ")"
}

// methodCalleeCheck is check, the one ir.MethodCallee found around a method callee, made on value: a
// Defined's (defined), or a non-null assertion's panic in its own words, as its Coalesce is emitted.
func (javascriptEmitter *emitter) methodCalleeCheck(check ir.Expression, value string) string {
	switch check := check.(type) {
	case ir.Defined:
		return javascriptEmitter.defined(check, value)
	case ir.Coalesce:
		return "(" + value + " ?? panic(" + javascriptEmitter.value(check.Panic) + "))"
	}
	// Invariant: ir.MethodCallee finds a method callee's check only as a Defined or a Coalesce, the two cases above.
	panic(fmt.Sprintf("compiler bug: a method callee checked by %T", check))
}

func (javascriptEmitter *emitter) allocateEnvironment(cells []int) {
	if len(cells) == 0 {
		return
	}
	environment := javascriptEmitter.temporary()
	javascriptEmitter.line(
		"const %s = Array.from({length: %d}, () => ({value: undefined, ready: false}));",
		environment,
		len(cells),
	)
	for position, local := range cells {
		keyword := "const"
		if javascriptEmitter.program.Locals[local].IterationCell {
			keyword = "let"
		}
		javascriptEmitter.line("%s %s = %s[%d];", keyword, javascriptEmitter.cellName(local), environment, position)
	}
}
