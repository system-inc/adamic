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

	"github.com/system-inc/adamic/go/compiler/ir"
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

	// Mark, when set, is called for each point go/internal/flow's graph has an instruction for: a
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

// narrowedAwayMessage is native's (go/compiler/native), word for word: the checks are the same on both sides.
const narrowedAwayMessage = "undefined where the checker narrowed it away: a call since the narrowing put it back"

// stackOverflowMessage is the terminal guard in go/compiler/native_runtime/c/stack.c.
const stackOverflowMessage = "RangeError: Maximum call stack size exceeded"

// JavaScriptWith is JavaScript with options. It panics on a program lowered in first-link trap mode unless
// options.FirstLinkTraps is set, so such a program builds only through go/command/adamic_first_link.
func JavaScriptWith(program *ir.Program, options Options) string {
	if len(program.Traps) > 0 && !options.FirstLinkTraps {
		// Invariant: a program carries traps only when lower ran in first-link trap mode, which only
		// go/command/adamic_first_link asks for, and it emits with FirstLinkTraps set.
		panic(fmt.Sprintf(
			"javascript: compiler bug: a first-link program, lowered in trap mode, builds only through go/command/adamic_first_link (first trap: %s %s)",
			program.Traps[0].Site,
			program.Traps[0].Reason,
		))
	}
	emitter := &emitter{program: program, options: options}
	var builder strings.Builder
	// 'adamic' is this backend's private runtime (tests/oracle/node/adamic.mjs), the contract between the code it
	// emits and that file. It is never a program's surface: a program imports the adamic: modules, and the loader
	// refuses 'adamic' from one (#za5680j).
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
		"// Generated by adamic from %s. Do not edit.\n\nimport { encodeJson, decodeJson, fileStatus, %spanic, programArguments, readBinaryFile, readDirectory, readTextFile, utf8At, utf8ByteLength, writeTextFile } from %s;\n\n",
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
			"  if (!(value instanceof Error) || key === 'stack' || key === 'message' || key === 'name') return " +
			"Object.hasOwn(value, key);\n" +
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

var identifier = regexp.MustCompile(`[^A-Za-z0-9_]`)

// Name is the JavaScript name of a local that isn't captured (a captured one lives in a cell), for a
// test that reads it through Options.Mark.
func Name(program *ir.Program, local int) string {
	return fmt.Sprintf("local_%d_%s", local, identifier.ReplaceAllString(program.Locals[local].Name, ""))
}

func readyName(local int) string {
	return fmt.Sprintf("ready_%d", local)
}

func functionName(program *ir.Program, function int) string {
	return fmt.Sprintf("function_%d_%s", function, identifier.ReplaceAllString(program.Functions[function].Name, ""))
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
// program (go/compiler/lower/object.go's PropertyAssignment refusal), and a literal's own prototype is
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
