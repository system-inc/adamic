package fuzz

import (
	"fmt"
	"math/rand/v2"
	"strconv"
	"strings"
)

// Generate makes the program a seed names. The same seed always makes the same program, so every
// finding reproduces from its seed alone.
//
// What it writes stays inside what stage 0 lowers: numbers, strings, booleans, arrays, a map, a
// plain object, a class, closures, and the Array and string methods the runtime has. It is also
// what makes the oracle exact: no Math.random, no time, no input, loops with a bound the program
// can't change, no recursion (a function only calls the ones declared before it), and growth that
// stops (a push only below a length, a string written back cut to a length). Strings are often long
// enough that a slice can share its owner's bytes, and one function appends to such a slice while
// that owner is still live. Ownership scenes hand a narrowed object to a call that reassigns it,
// borrow an array element and then move the array, spread an object while calling a method on it,
// and construct an object straight into a call while a closure keeps it.
//
// The richest vein is calls with side effects inside expressions: every function writes to the
// globals and the holder, and calls go everywhere a value can, so the order of reads and calls in
// an expression is under test everywhere.
func Generate(seed uint64) *Program {
	return GenerateWithout(seed, nil)
}

// Features are the parts of the language the generator can leave out by name, so it can stay inside
// what an older stage 0 lowered: fuzzing an old commit, a program that's all not-yets tests nothing.
var Features = []string{
	"moves",             // inferred task ownership of fresh mutable records, plus exact refusals
	"field-updates",     // +=, ++ and the rest on a field (holder.value += 1), not plain =
	"number-tostring",   // (1.5).toString()
	"number-functions",  // Number.parseInt, parseFloat, isInteger, isNaN, isFinite
	"string-index",      // text[index] and text.at(index)
	"string-search",     // lastIndexOf, replaceAll, trimStart, trimEnd
	"array-index",       // list[index] and list.at(index), read
	"array-write",       // list[index] = value
	"array-spread",      // [...list, value]
	"array-search",      // indexOf and includes on an array
	"array-methods",     // reverse, concat, reduce, filter, find, findIndex, some, every
	"sort-callback",     // sort with an arrow function as the comparator
	"map-iteration",     // for...of over a Map
	"closures-deep",     // closures pushed to a global array from anywhere, capturing cells, and called later
	"map-mutation",      // for...of over a Map, its keys or its values, while the body sets and deletes
	"splice",            // list.splice(start, count, ...items)
	"sort-mutating",     // sort with a comparator that writes, to the array it's sorting too
	"surrogates",        // strings with a surrogate pair's halves, apart and rejoined
	"case-mapping",      // toUpperCase and toLowerCase
	"defaults",          // default parameters, which may call functions, left out by some calls
	"optional-chains",   // ?. and ?? through a linked list that may end anywhere
	"number-formats",    // toExponential and toPrecision
	"array-from",        // Array.from({ length }, callback)
	"parallel",          // parallelMap over readonly values, plus a share of programs that must be refused
	"inheritance",       // a subclass, an override, a super call, and a base-typed virtual call
	"map-keys",          // a number Map and a number Set, including NaN and -0
	"regex",             // regular expression literals: exec, replace, replaceAll and split
	"bitwise",           // &, |, ^, ~, <<, >> and >>>
	"undefined-numbers", // number | undefined and optional numbers across every kind of call (undefined_numbers.go)
	"shared-slices",     // long strings, slices that share their owner's bytes, and += on those slices
	"ownership",         // narrowed lends, borrowed elements, spreads that call methods, capturing constructors
	"overrides",         // static read-only signatures with implementations that mutate or escape arguments
}

// GenerateWithout makes the program a seed names with some features left out. The same seed and the
// same features always make the same program.
func GenerateWithout(seed uint64, without []string) *Program {
	return GenerateFeatures(seed, without, nil)
}

// GenerateFeatures makes the program a seed names with some features left out and some of OptIn
// put in. The same seed and the same features always make the same program.
func GenerateFeatures(seed uint64, without []string, with []string) *Program {
	generator := &generator{
		random:  rand.New(rand.NewPCG(seed, 0x61646d6963)),
		without: map[string]bool{},
		with:    map[string]bool{},
		seed:    seed,
	}
	for _, feature := range without {
		generator.without[feature] = true
	}
	for _, feature := range with {
		generator.with[feature] = true
	}
	// Select the family on a separate stream: adding moves must not perturb
	// established ordinary seeds into unrelated invalid programs.
	if generator.allowed("parallel") &&
		generator.allowed("moves") &&
		rand.New(rand.NewPCG(seed, 0x6d6f766573)).IntN(2) == 0 {
		return generator.movesProgram()
	}
	return generator.program()
}

// function is a callable the generator made: a name, its parameter types, and what it returns.
type function struct {
	name       string
	parameters []Type
	returns    Type
	// required is how many of the parameters a call must pass; the rest have defaults.
	required int
}

// variable is a name in scope, or a field reached through one.
type variable struct {
	name      string
	valueType Type
	writable  bool
}

type scope struct {
	variables []variable
	parent    *scope
}

// isLiteral says whether an expression is a constant, which the checker can see the value of: two
// of them compared with === is an error ("no overlap"), so a comparison needs one side that isn't.
func isLiteral(expression *Expression) bool {
	if len(expression.Parts) != 1 || expression.Parts[0].Expression != nil {
		return false
	}
	value := expression.Parts[0].Text
	if value == "" {
		return false
	}
	return strings.HasPrefix(value, "'") ||
		strings.HasPrefix(value, "-") ||
		(value[0] >= '0' && value[0] <= '9') ||
		value == "true" ||
		value == "false"
}

// constantString says whether the checker sees a string expression's one value: a literal, or a
// template whose every part is constant, which TypeScript types as a literal too (`${1e21}>` is
// "1e+21>"). Two of them compared with === is an error ("no overlap").
func constantString(expression *Expression) bool {
	if isLiteral(expression) {
		return true
	}
	if len(expression.Parts) == 0 ||
		expression.Parts[0].Expression != nil ||
		!strings.HasPrefix(expression.Parts[0].Text, "`") {
		return false
	}
	for _, part := range expression.Parts {
		if part.Expression != nil && !isLiteral(part.Expression) && !constantString(part.Expression) {
			return false
		}
	}
	return true
}

// bytesShared is string_share.c's rule. A slice reads its owner's bytes only when it is at least 64
// bytes and at least a quarter of that owner (the runtime divides the owner's length by four), and
// it is not the whole owner: that slice is the owner itself, retained, and its capacity is the
// owner's. A shared slice's own capacity is 0, which is what an append in place has to notice.
func bytesShared(sliceBytes, ownerBytes int) bool {
	if sliceBytes <= 0 || sliceBytes >= ownerBytes {
		return false
	}
	return sliceBytes >= 64 && sliceBytes >= ownerBytes/4
}

func mustShare(sliceBytes, ownerBytes int) {
	if !bytesShared(sliceBytes, ownerBytes) {
		// Invariant: allShareCuts picks every length to meet bytesShared's rule, so a slice that misses it is a
		// generator bug, stopped here before it runs as a false finding.
		panic(fmt.Sprintf("fuzz: a slice of %d bytes does not share an owner of %d", sliceBytes, ownerBytes))
	}
}

func measureGroup(groupUnits, groupBytes, count int) uniformLength {
	if groupUnits < 1 || groupBytes < groupUnits || count < 1 || groupBytes%groupUnits != 0 {
		// Invariant: every caller measures a constant group, a code point repeated, whose bytes are a whole
		// multiple of its units.
		panic("fuzz: a repeated group has no uniform width")
	}
	return uniformLength{units: count * groupUnits, bytes: count * groupBytes, align: groupUnits}
}

func repeatedFixed(unit string, count int) *Expression {
	return compose(String, "@e.repeat(@e)", text(String, "'"+unit+"'"), text(Number, strconv.Itoa(count)))
}

func uniformCut(
	unit string,
	count int,
	constant, nested bool,
	keptStart, keptEnd, pieceStart, pieceEnd int,
	needle string,
	groupUnits, groupBytes int,
) shareCut {
	measured := measureGroup(groupUnits, groupBytes, count)
	owner := repeatedFixed(unit, count)
	if constant {
		owner = text(String, "'"+strings.Repeat(unit, count)+"'")
	}
	cut := shareCut{
		owner: owner, ownerUnits: measured.units, ownerBytes: measured.bytes, align: measured.align,
		keptStart: keptStart, keptEnd: keptEnd, keptBytes: measured.sliceBytes(keptStart, keptEnd),
		pieceStart: pieceStart, pieceEnd: pieceEnd, pieceBytes: measured.sliceBytes(pieceStart, pieceEnd),
		nested: nested, constant: constant, needle: needle,
	}
	cut.check()
	return cut
}

// allShareCuts is every owner the probe appends through. Each one is checked as it's built: the
// slices share, and no cut falls between the halves of a surrogate pair.
func allShareCuts() []shareCut {
	return []shareCut{
		// 128 a's. [0, 96) and [16, 112) are each 96 bytes, in the middle of the owner.
		uniformCut("a", 128, false, false, 0, 96, 16, 112, "'a'", 1, 1),
		// 192 b's. The appended slice runs to the owner's last byte.
		uniformCut("b", 192, false, false, 8, 96, 48, 192, "'b'", 1, 1),
		// 256 c's. The inner slice is cut from the outer one, and both share the repeat.
		uniformCut("c", 256, false, true, 32, 224, 48, 208, "'c'", 1, 1),
		// 80 é is 160 bytes. Non-ASCII, so the slice's unit cache and position index get built.
		uniformCut("é", 80, false, false, 0, 64, 8, 72, "'é'", 1, 2),
		uniformCut("é", 100, false, false, 4, 80, 20, 100, "'é'", 1, 2),
		// 48 emoji is 96 units and 192 bytes. Cuts stay on even units, so neither half of a pair splits.
		uniformCut("🌍", 48, false, false, 4, 84, 16, 96, "'🌍'", 2, 4),
		// é🌍 is 3 units and 6 bytes. Cuts on multiples of 3 stay between code points.
		uniformCut("é🌍", 36, false, false, 6, 96, 15, 105, "'é'", 3, 6),
		uniformCut("a", 160, true, false, 0, 100, 24, 120, "'a'", 1, 1),
		uniformCut("é", 90, true, false, 0, 72, 18, 90, "'é'", 1, 2),
		// A slice of a slice of a literal. The outer slice has no owner pointer, so the inner one is
		// shared against the outer slice's length, and its bytes are still the literal's.
		uniformCut("🌍", 40, true, true, 4, 76, 8, 72, "'🌍'", 2, 4),
		templateShareCut(),
		joinShareCut(),
	}
}

// templateShareCut is 96 a's then 48 é, written as a template. The appended slice is the é and ends
// where the owner ends; the other slice is the first 80 a's.
func templateShareCut() shareCut {
	cut := shareCut{
		owner:      compose(String, "`${@e}${@e}`", repeatedFixed("a", 96), repeatedFixed("é", 48)),
		ownerUnits: 144, ownerBytes: 192, align: 1,
		keptStart: 0, keptEnd: 80, keptBytes: 80,
		pieceStart: 96, pieceEnd: 144, pieceBytes: 96,
		needle: "'é'",
	}
	cut.check()
	return cut
}

// joinShareCut joins 80 a's, 40 é and 48 b's. [72, 160) is 8 a's, the é and 40 b's: 128 bytes.
func joinShareCut() shareCut {
	cut := shareCut{
		owner: compose(
			String,
			"[@e, @e, @e].join('')",
			repeatedFixed("a", 80),
			repeatedFixed("é", 40),
			repeatedFixed("b", 48),
		),
		ownerUnits: 168, ownerBytes: 208, align: 1,
		keptStart: 0, keptEnd: 80, keptBytes: 80,
		pieceStart: 72, pieceEnd: 160, pieceBytes: 128,
		needle: "'é'",
	}
	cut.check()
	return cut
}

func sliceCall(name string, start, end, length int) *Expression {
	if end >= length {
		return compose(String, name+".slice(@e)", text(Number, strconv.Itoa(start)))
	}
	return compose(String, name+".slice(@e, @e)", text(Number, strconv.Itoa(start)), text(Number, strconv.Itoa(end)))
}

// shareIndex is a unit inside the slice, past the first position-index checkpoint when the slice is
// long enough, and on a code point boundary.
func shareIndex(units, align int) int {
	step := max(align, 1)
	if units <= 36 {
		return 0
	}
	index := 0
	for index < 32 {
		index += step
	}
	if index >= units {
		return 0
	}
	return index
}

func shareFrom(units, align int) int {
	step := max(align, 1)
	if units <= 24 {
		return 0
	}
	from := 0
	for from < 8 {
		from += step
	}
	if from >= units {
		return 0
	}
	return from
}

func cacheLog(name string, index, from int, needle string) *Statement {
	return statement("console.log(`${" +
		name +
		".length} ${" +
		name +
		".charCodeAt(" +
		strconv.Itoa(index) +
		")} ${" +
		name +
		".indexOf(" +
		needle +
		", " +
		strconv.Itoa(from) +
		")}`);")
}
