package regexp

import (
	"errors"
	"fmt"
	"math/big"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
)

// ErrorStepLimit is an interrupted computation, never a failed match.
var ErrorStepLimit = errors.New("regexp: instruction step limit exceeded")

// Capture holds UTF-16 offsets. {-1,-1} means undefined, distinct from empty.
type Capture struct{ Start, End int }

// Match contains capture zero followed by the parenthesis captures.
type Match struct {
	Captures []Capture
	Groups   map[string]Capture
}

// Program is immutable bytecode. No syntax tree is retained by the executor.
// Integer targets, range tables, registers and assertion subprograms can be
// serialized for a C executor without Go callbacks or interface dispatch.
type Program struct {
	code        []instruction
	flags       Flags
	captures    int
	names       map[string][]int
	repeats     int
	firstAscii  [2]uint64
	filterFirst bool
	prefix      []rune
	anchored    bool
	regular     *regularProgram
	v8Refusal   error
}

type opcode uint8

const (
	operationAccept opcode = iota
	operationSet
	operationSplit
	operationJump
	operationSave
	operationAssert
	operationLook
	operationReference
	operationRepeatInit
	operationRepeat
	operationRepeatEnd
)

type instruction struct {
	operation  opcode
	x, y       int
	direction  int
	flags      Flags
	set        characterSet
	assertion  AssertionKind
	look       *Program
	negative   bool
	references []int
	minimum    *big.Int
	maximum    *big.Int
	greedy     bool
	clear      []int
}

// Compile parses and compiles with the complete Unicode Character Database provider.
func Compile(pattern, flags string) (*Program, error) {
	return CompileWithProperties(pattern, flags, UnicodeProperties{})
}

// CompileWithProperties supplies the Unicode data seam used by the Unicode Character Database tables.
func CompileWithProperties(pattern, flags string, properties PropertyProvider) (*Program, error) {
	tree, parsePatternError := parsePattern(pattern, flags, true)
	if parsePatternError != nil {
		return nil, parsePatternError
	}
	return compilePattern(tree, properties)
}

// CompileUtf16 accepts an exact JavaScript pattern string, including surrogates.
func CompileUtf16(pattern []uint16, flags string) (*Program, error) {
	return CompileUtf16WithProperties(pattern, flags, UnicodeProperties{})
}

// CompileUtf16WithProperties combines exact pattern strings and the Unicode data seam.
func CompileUtf16WithProperties(pattern []uint16, flags string, properties PropertyProvider) (*Program, error) {
	tree, parsePatternError := parsePattern(patternFromUtf16(pattern), flags, true)
	if parsePatternError != nil {
		return nil, parsePatternError
	}
	return compilePattern(tree, properties)
}
func compilePattern(tree *Pattern, properties PropertyProvider) (*Program, error) {
	program := &Program{flags: tree.Flags, names: map[string][]int{}}
	groups := map[*Group]int{}
	var number func(Node)
	number = func(node Node) {
		switch typed := node.(type) {
		case *Disjunction:
			for _, alternative := range typed.Alternatives {
				for _, term := range alternative.Terms {
					number(term)
				}
			}
		case *Group:
			if typed.Kind == Capturing {
				program.captures++
				groups[typed] = program.captures
				if typed.Name != "" {
					program.names[typed.Name] = append(program.names[typed.Name], program.captures)
				}
			}
			number(typed.Body)
		case *Quantifier:
			number(typed.Atom)
		case *Assertion, *Backreference, *Character, *CharacterClass, *Dot:
			// Leaves hold no group to number.
		}
	}
	number(tree.Body)
	compiler := compiler{program: program, groups: groups, properties: properties}
	if disjunctionError := compiler.disjunction(tree.Body, tree.Flags, 1); disjunctionError != nil {
		return nil, disjunctionError
	}
	program.code = append(program.code, instruction{operation: operationAccept})
	program.firstAscii, program.filterFirst = program.nativeFirstAscii()
	program.prefix = program.nativePrefix()
	program.anchored = program.nativeAnchored()
	program.regular = program.compileRegular()
	program.v8Refusal = v8Divergence(tree, properties)
	return program, nil
}

func boolInt(condition bool) int {
	if condition {
		return 1
	}
	return 0
}
func unicodeMode(flags Flags) bool { return flags.Unicode || flags.UnicodeSets }
func maximumCharacter(flags Flags) rune {
	if unicodeMode(flags) {
		return 0x10ffff
	}
	return 0xffff
}

func (regexpProgram *Program) New() *RegExp { return &RegExp{Program: regexpProgram} }

type repeatRegister struct {
	count *big.Int
	start int
}

func (regexpProgram *Program) run(
	input []uint16,
	position int,
	caps []int,
	budget *executionBudget,
) (machineState, bool, error) {
	state := machineState{
		position: position,
		caps:     slices.Clone(caps),
		repeats:  make([]repeatRegister, regexpProgram.repeats),
	}
	var stack []machineState
	one := big.NewInt(1)
	for {
		if stepError := budget.step(); stepError != nil {
			return state, false, stepError
		}
		instruction := regexpProgram.code[state.pc]
		failed := false
		switch instruction.operation {
		case operationAccept:
			return state, true, nil
		case operationJump:
			state.pc = instruction.x
			continue
		case operationSplit:
			alternative := state.clone()
			alternative.pc = instruction.y
			stack = append(stack, alternative)
			state.pc = instruction.x
			continue
		case operationSave:
			state.caps[instruction.x] = state.position
		case operationSet:
			if len(instruction.set.strings) == 0 {
				character, next, exists := readCharacter(
					input,
					state.position,
					instruction.direction,
					unicodeMode(instruction.flags),
				)
				if exists && instruction.set.contains(canonicalize(character, instruction.flags)) {
					state.position = next
				} else {
					failed = true
				}
				break
			}
			positions := instruction.set.match(input, state.position, instruction.direction, instruction.flags)
			if len(positions) == 0 {
				failed = true
			} else {
				for index := len(positions) - 1; index > 0; index-- {
					alt := state.clone()
					alt.pc++
					alt.position = positions[index]
					stack = append(stack, alt)
				}
				state.position = positions[0]
			}
		case operationAssert:
			before := state.position > 0 && lineTerminator(rune(input[state.position-1]))
			after := state.position < len(input) && lineTerminator(rune(input[state.position]))
			switch instruction.assertion {
			case Start:
				failed = !(state.position == 0 || instruction.flags.Multiline && before)
			case End:
				failed = !(state.position == len(input) || instruction.flags.Multiline && after)
			default:
				left, _, leftReadable := readCharacter(input, state.position, -1, unicodeMode(instruction.flags))
				right, _, rightReadable := readCharacter(input, state.position, 1, unicodeMode(instruction.flags))
				boundary := (leftReadable && wordCharacter(left, instruction.flags)) !=
					(rightReadable && wordCharacter(right, instruction.flags))
				failed = boundary == (instruction.assertion == NotWordBoundary)
			}
		case operationLook:
			sub, ok, runError := instruction.look.run(input, state.position, state.caps, budget)
			if runError != nil {
				return state, false, runError
			}
			failed = ok == instruction.negative
			if ok && !instruction.negative {
				state.caps = sub.caps
			}
		case operationReference:
			capture := Capture{-1, -1}
			for _, id := range instruction.references {
				if state.caps[2*id] >= 0 && state.caps[2*id+1] >= 0 {
					capture = Capture{state.caps[2*id], state.caps[2*id+1]}
				}
			}
			if capture.Start >= 0 {
				at, end := capture.Start, capture.End
				if instruction.direction < 0 {
					at, end = end, at
				}
				for at != end {
					expected, next, ok := readCharacter(
						input,
						at,
						instruction.direction,
						unicodeMode(instruction.flags),
					)
					actual, target, exists := readCharacter(
						input,
						state.position,
						instruction.direction,
						unicodeMode(instruction.flags),
					)
					if !ok ||
						!exists ||
						canonicalize(expected, instruction.flags) != canonicalize(actual, instruction.flags) {
						failed = true
						break
					}
					at = next
					state.position = target
				}
			}
		case operationRepeatInit:
			state.repeats[instruction.x] = repeatRegister{count: new(big.Int)}
		case operationRepeat:
			reg := state.repeats[instruction.x]
			canExit := reg.count.Cmp(instruction.minimum) >= 0
			canBody := instruction.maximum == nil || reg.count.Cmp(instruction.maximum) < 0
			if !canBody && !canExit {
				failed = true
				break
			}
			enter := func(state *machineState) {
				state.pc++
				state.repeats[instruction.x].start = state.position
				for _, id := range instruction.clear {
					state.caps[2*id] = -1
					state.caps[2*id+1] = -1
				}
			}
			if canBody && canExit {
				alternative := state.clone()
				if instruction.greedy {
					alternative.pc = instruction.y
				} else {
					enter(&alternative)
				}
				stack = append(stack, alternative)
			}
			if canBody && (!canExit || instruction.greedy) {
				enter(&state)
			} else {
				state.pc = instruction.y
			}
			continue
		case operationRepeatEnd:
			reg := state.repeats[instruction.x]
			if reg.count.Cmp(instruction.minimum) >= 0 && reg.start == state.position {
				failed = true
			} else {
				state.repeats[instruction.x].count = new(big.Int).Add(reg.count, one)
				state.pc = instruction.y
				continue
			}
		}
		if failed {
			if len(stack) == 0 {
				return state, false, nil
			}
			state = stack[len(stack)-1]
			stack = stack[:len(stack)-1]
		} else {
			state.pc++
		}
	}
}
func high(unit uint16) bool { return unit >= 0xd800 && unit <= 0xdbff }
func low(unit uint16) bool  { return unit >= 0xdc00 && unit <= 0xdfff }
func readCharacter(input []uint16, position, dir int, unicode bool) (rune, int, bool) {
	if unicode && position > 0 && position < len(input) && high(input[position-1]) && low(input[position]) {
		return 0, position, false
	}
	if dir > 0 {
		if position >= len(input) {
			return 0, position, false
		}
		unit := input[position]
		if unicode && high(unit) && position+1 < len(input) && low(input[position+1]) {
			return utf16.DecodeRune(rune(unit), rune(input[position+1])), position + 2, true
		}
		return rune(unit), position + 1, true
	}
	if position <= 0 {
		return 0, position, false
	}
	unit := input[position-1]
	if unicode && low(unit) && position > 1 && high(input[position-2]) {
		return utf16.DecodeRune(rune(input[position-2]), rune(unit)), position - 2, true
	}
	return rune(unit), position - 1, true
}
func lineTerminator(character rune) bool {
	return character == 10 || character == 13 || character == 0x2028 || character == 0x2029
}

// NativeDeclarations serializes this already compiled program for the C VM.
// Bounds beyond the C counter width are refused before emitting any C.
func (regexpProgram *Program) NativeDeclarations(name string) (string, error) {
	if nativeCompatibilityError := regexpProgram.NativeCompatibility(); nativeCompatibilityError != nil {
		return "", nativeCompatibilityError
	}
	var out strings.Builder
	var emit func(*Program, string) error
	emit = func(program *Program, name string) error {
		for index, instruction := range program.code {
			if instruction.minimum != nil && !instruction.minimum.IsUint64() ||
				instruction.maximum != nil && !instruction.maximum.IsUint64() {
				return fmt.Errorf("native regexp quantifier bounds above uint64 are not yet supported")
			}
			if instruction.look != nil {
				if emitError := emit(instruction.look, fmt.Sprintf("%s_look_%d", name, index)); emitError != nil {
					return emitError
				}
			}
			if len(instruction.set.ranges) > 0 {
				fmt.Fprintf(&out, "static const adamic_regex_range %s_ranges_%d[] = {", name, index)
				for _, runeRange := range instruction.set.ranges {
					fmt.Fprintf(&out, "{%d,%d},", runeRange.From, runeRange.To)
				}
				out.WriteString("};\n")
			}
			for sequenceIndex, sequence := range instruction.set.strings {
				fmt.Fprintf(&out, "static const uint32_t %s_text_%d_%d[] = {", name, index, sequenceIndex)
				if len(sequence) == 0 {
					out.WriteString("0")
				}
				for _, character := range sequence {
					fmt.Fprintf(&out, "%d,", character)
				}
				out.WriteString("};\n")
			}
			if len(instruction.set.strings) > 0 {
				fmt.Fprintf(&out, "static const adamic_regex_text %s_strings_%d[] = {", name, index)
				for sequenceIndex, sequence := range instruction.set.strings {
					fmt.Fprintf(&out, "{%s_text_%d_%d,%d},", name, index, sequenceIndex, len(sequence))
				}
				out.WriteString("};\n")
			}
			ids := instruction.references
			if instruction.operation == operationRepeat {
				ids = instruction.clear
			}
			if len(ids) > 0 {
				fmt.Fprintf(&out, "static const size_t %s_ids_%d[] = {", name, index)
				for _, id := range ids {
					fmt.Fprintf(&out, "%d,", id)
				}
				out.WriteString("};\n")
			}
		}
		fmt.Fprintf(&out, "static const adamic_regex_instruction %s_code[] = {\n", name)
		for index, instruction := range program.code {
			rangeName, stringName, idName, lookName := "NULL", "NULL", "NULL", "NULL"
			if len(instruction.set.ranges) > 0 {
				rangeName = fmt.Sprintf("%s_ranges_%d", name, index)
			}
			if len(instruction.set.strings) > 0 {
				stringName = fmt.Sprintf("%s_strings_%d", name, index)
			}
			ids := instruction.references
			if instruction.operation == operationRepeat {
				ids = instruction.clear
			}
			if len(ids) > 0 {
				idName = fmt.Sprintf("%s_ids_%d", name, index)
			}
			if instruction.look != nil {
				lookName = fmt.Sprintf("&%s_look_%d", name, index)
			}
			var minimum uint64
			if instruction.minimum != nil {
				minimum = instruction.minimum.Uint64()
			}
			var maximum uint64
			if instruction.maximum != nil {
				maximum = instruction.maximum.Uint64()
			}
			fmt.Fprintf(
				&out,
				"{%d,%d,%d,%d,%d,%d,%t,%t,%t,UINT64_C(%d),UINT64_C(%d),%s,%d,%s,%d,%s,%d,%s},\n",
				instruction.operation,
				instruction.x,
				instruction.y,
				instruction.direction,
				nativeFlags(instruction.flags),
				instruction.assertion,
				instruction.negative,
				instruction.greedy,
				instruction.maximum == nil,
				minimum,
				maximum,
				rangeName,
				len(instruction.set.ranges),
				stringName,
				len(instruction.set.strings),
				idName,
				len(ids),
				lookName,
			)
		}
		out.WriteString("};\n")
		names := make([]string, 0, len(program.names))
		for key := range program.names {
			names = append(names, key)
		}
		sort.Strings(names)
		groupNames := "NULL"
		if len(names) > 0 {
			groupNames = name + "_groups"
			for index, groupName := range names {
				fmt.Fprintf(&out, "static const size_t %s_group_%d[] = {", name, index)
				for _, id := range program.names[groupName] {
					fmt.Fprintf(&out, "%d,", id)
				}
				out.WriteString("};\n")
			}
			fmt.Fprintf(&out, "static const adamic_regex_group %s[] = {", groupNames)
			for index, groupName := range names {
				fmt.Fprintf(
					&out,
					"{%s,%s_group_%d,%d},",
					strconv.QuoteToASCII(groupName),
					name,
					index,
					len(program.names[groupName]),
				)
			}
			out.WriteString("};\n")
		}
		shape := "NULL"
		if len(names) > 0 {
			shape = "&" + name + "_group_shape"
			fmt.Fprintf(&out, "static const char *const %s_group_names[] = {", name)
			for _, name := range names {
				fmt.Fprintf(&out, "%s,", strconv.QuoteToASCII(name))
			}
			out.WriteString("};\n")
			fmt.Fprintf(&out, "static const bool %s_group_references[] = {", name)
			for range names {
				out.WriteString("true,")
			}
			out.WriteString("};\n")
			fmt.Fprintf(&out, "static const adamic_field_kind %s_group_kinds[] = {", name)
			for range names {
				out.WriteString("adamic_field_reference,")
			}
			out.WriteString("};\n")
			fmt.Fprintf(
				&out,
				"static const adamic_shape %s_group_shape = {%d,%s_group_names,%s_group_references,&adamic_groups_methods,%s_group_kinds};\n",
				name,
				len(names),
				name,
				name,
				name,
			)
		}
		bits, filter := program.nativeFirstAscii()
		prefix := program.nativePrefix()
		prefixName := "NULL"
		if len(prefix) > 0 {
			prefixName = name + "_prefix"
			fmt.Fprintf(&out, "static const uint16_t %s[] = {", prefixName)
			for _, character := range prefix {
				fmt.Fprintf(&out, "%d,", character)
			}
			out.WriteString("};\n")
		}
		fast := "NULL"
		ascii := "NULL"
		if body := program.nativeStraightLine(name); body != "" {
			out.WriteString(body)
			fast = name + "_fast"
		}
		if body := program.nativeStraightLineAscii(name); body != "" {
			out.WriteString(body)
			ascii = name + "_ascii"
		}
		behind := program.nativeLookbehindPrefix()
		behindName := "NULL"
		if len(behind) > 0 {
			behindName = name + "_before"
			fmt.Fprintf(&out, "static const uint16_t %s[] = {", behindName)
			for _, character := range behind {
				fmt.Fprintf(&out, "%d,", character)
			}
			out.WriteString("};\n")
		}
		firstBody, firstName := program.nativeSparseFirst(name)
		out.WriteString(firstBody)
		testName := "NULL"
		if body := program.nativeBooleanAscii(name, firstName); body != "" {
			out.WriteString(body)
			testName = name + "_test"
		}
		regularBody, regularName := program.nativeRegular(name)
		out.WriteString(regularBody)
		_, endAnchored := program.nativeBooleanWidth()
		testPrefix := testName != "NULL" &&
			!program.nativeAnchored() &&
			!program.flags.Sticky &&
			len(prefix) != 0 &&
			!endAnchored
		fmt.Fprintf(
			&out,
			"static const adamic_regex_program %s __attribute__((aligned(64))) = {%s_code,%s,%t,%d,%d,%d,%s,%d,%s,{UINT64_C(%d),UINT64_C(%d)},%t,%s,%d,%s,%t,%s,%s,%s,%d,%s};\n",
			name,
			name,
			testName,
			testPrefix,
			program.captures,
			program.repeats,
			nativeFlags(program.flags),
			groupNames,
			len(names),
			shape,
			bits[0],
			bits[1],
			filter,
			prefixName,
			len(prefix),
			fast,
			program.nativeAnchored(),
			ascii,
			regularName,
			behindName,
			len(behind),
			firstName,
		)
		return nil
	}
	if emitError := emit(regexpProgram, name); emitError != nil {
		return "", emitError
	}
	return out.String(), nil
}

// NativeCompatibility also gates stage 0's JavaScript backend, which lowers
// through the same compiled program. A refused program emits neither backend.
func (regexpProgram *Program) NativeCompatibility() error { return regexpProgram.v8Refusal }
