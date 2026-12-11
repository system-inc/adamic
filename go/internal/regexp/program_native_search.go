package regexp

import (
	"fmt"
	"strings"
)

// nativeFirstAscii computes a necessary first-character condition from bytecode.
// Unknown or nullable paths disable it. Non-ASCII input always uses the VM.
func (regexpProgram *Program) nativeFirstAscii() ([2]uint64, bool) {
	var visit func(int, map[int]bool) ([2]uint64, bool)
	visit = func(pc int, path map[int]bool) ([2]uint64, bool) {
		var bits [2]uint64
		if pc < 0 || pc >= len(regexpProgram.code) || path[pc] {
			return bits, false
		}
		path[pc] = true
		defer delete(path, pc)
		instruction := regexpProgram.code[pc]
		switch instruction.operation {
		case operationSave, operationAssert, operationLook, operationRepeatInit:
			return visit(pc+1, path)
		case operationJump:
			return visit(instruction.x, path)
		case operationSplit:
			primary, ok := visit(instruction.x, path)
			secondary, yes := visit(instruction.y, path)
			return [2]uint64{primary[0] | secondary[0], primary[1] | secondary[1]}, ok && yes
		case operationRepeat:
			primary, ok := visit(pc+1, path)
			if instruction.minimum.Sign() > 0 {
				return primary, ok
			}
			secondary, yes := visit(instruction.y, path)
			return [2]uint64{primary[0] | secondary[0], primary[1] | secondary[1]}, ok && yes
		case operationSet:
			if instruction.direction != 1 {
				return bits, false
			}
			for _, sequence := range instruction.set.strings {
				if len(sequence) == 0 {
					return bits, false
				}
			}
			for character := rune(0); character < 128; character++ {
				fold := canonicalize(character, instruction.flags)
				contains := false
				for _, runeRange := range instruction.set.ranges {
					if fold >= runeRange.From && fold <= runeRange.To {
						contains = true
					}
				}
				for _, sequence := range instruction.set.strings {
					if fold == sequence[0] {
						contains = true
					}
				}
				if contains {
					bits[character/64] |= 1 << uint(character%64)
				}
			}
			return bits, true
		}
		return bits, false
	}
	return visit(0, map[int]bool{})
}
func (regexpProgram *Program) nativePrefix() []rune {
	var prefix []rune
	for _, instruction := range regexpProgram.code {
		switch instruction.operation {
		case operationSave, operationAssert, operationLook:
			continue
		case operationSet:
			if instruction.direction != 1 ||
				instruction.flags.IgnoreCase ||
				len(instruction.set.strings) != 0 ||
				len(instruction.set.ranges) != 1 ||
				instruction.set.ranges[0].From != instruction.set.ranges[0].To ||
				instruction.set.ranges[0].To >= 128 {
				return prefix
			}
			prefix = append(prefix, instruction.set.ranges[0].From)
		default:
			return prefix
		}
	}
	return prefix
}

// Small, forward ASCII programs have no choice points and need no VM state.
func (regexpProgram *Program) nativeStraightLine(name string) string {
	if len(regexpProgram.code) > 32 {
		return ""
	}
	for _, instruction := range regexpProgram.code {
		switch instruction.operation {
		case operationAccept, operationSave:
		case operationAssert:
			if instruction.flags.Multiline || instruction.assertion > End {
				return ""
			}
		case operationSet:
			if instruction.direction != 1 || instruction.flags.IgnoreCase || len(instruction.set.strings) != 0 {
				return ""
			}
			for _, runeRange := range instruction.set.ranges {
				if runeRange.To >= 128 {
					return ""
				}
			}
		default:
			return ""
		}
	}
	out := fmt.Sprintf(
		"static bool %s_fast(const uint16_t *input,size_t length,ptrdiff_t *position,ptrdiff_t *captures,uint64_t *steps) {ptrdiff_t at=*position;\n",
		name,
	)
	for pc, instruction := range regexpProgram.code {
		fail := fmt.Sprintf("{*steps+=%d;return false;}", pc+1)
		switch instruction.operation {
		case operationSave:
			out += fmt.Sprintf("captures[%d]=at;\n", instruction.x)
		case operationAssert:
			if instruction.assertion == Start {
				out += "if(at!=0)" + fail + "\n"
			} else {
				out += "if((size_t)at!=length)" + fail + "\n"
			}
		case operationSet:
			out += "if((size_t)at>=length)" + fail + "\nif(!("
			for index, runeRange := range instruction.set.ranges {
				if index > 0 {
					out += "||"
				}
				out += fmt.Sprintf("(input[at]>=%d && input[at]<=%d)", runeRange.From, runeRange.To)
			}
			if len(instruction.set.ranges) == 0 {
				out += "false"
			}
			out += "))" + fail + "\nat++;\n"
		case operationAccept:
			out += fmt.Sprintf("*position=at;*steps+=%d;return true;\n", pc+1)
		}
	}
	return out + "}\n"
}

// A non-multiline start assertion before consumption permits only position zero.
func (regexpProgram *Program) nativeAnchored() bool {
	for _, instruction := range regexpProgram.code {
		switch instruction.operation {
		case operationSave, operationLook:
			continue
		case operationAssert:
			if instruction.assertion == Start && !instruction.flags.Multiline {
				return true
			}
		default:
			return false
		}
	}
	return false
}

// ASCII strings admit a separate straight-line runner even when Unicode folding
// or a wide character class requires the general VM on other strings.
func (regexpProgram *Program) nativeStraightLineAscii(name string) string {
	copyProgram := *regexpProgram
	copyProgram.code = append([]instruction(nil), regexpProgram.code...)
	for pc, instruction := range copyProgram.code {
		if instruction.operation != operationSet {
			continue
		}
		if instruction.direction != 1 || len(instruction.set.strings) != 0 {
			return ""
		}
		var ranges []RuneRange
		for character := rune(0); character < 128; character++ {
			if instruction.set.contains(canonicalize(character, instruction.flags)) {
				ranges = append(ranges, RuneRange{character, character})
			}
		}
		instruction.set.ranges = normalizeRanges(ranges)
		instruction.flags.IgnoreCase = false
		copyProgram.code[pc] = instruction
	}
	body := copyProgram.nativeStraightLine(name)
	return strings.ReplaceAll(strings.ReplaceAll(body, name+"_fast", name+"_ascii"), "uint16_t", "unsigned char")
}

// Boolean calls need neither capture registers nor instruction accounting in
// unlimited mode. Emit their entire search, so flags and first sets are compile
// time constants rather than tests in the shared runtime loop.
func (regexpProgram *Program) nativeBooleanAscii(name, first string) string {
	if regexpProgram.nativeStraightLineAscii(name) == "" {
		return regexpProgram.nativeRepeatedAscii(name)
	}
	var out strings.Builder
	minimum, endAnchored := regexpProgram.nativeBooleanWidth()
	bits, filter := regexpProgram.nativeFirstAscii()
	if filter && first == "NULL" && !endAnchored && !regexpProgram.nativeAnchored() && !regexpProgram.flags.Sticky {
		fmt.Fprintf(
			&out,
			"static const uint64_t %s_test_first[2]={UINT64_C(%d),UINT64_C(%d)};\n",
			name,
			bits[0],
			bits[1],
		)
	}
	fmt.Fprintf(
		&out,
		"static bool %s_test(const unsigned char *input,size_t length,ptrdiff_t *position) {size_t start=(size_t)*position;(void)input;\n",
		name,
	)
	if minimum > 0 {
		fmt.Fprintf(&out, "if(start>length||length-start<%d)return false;size_t last=length-%d;\n", minimum, minimum)
	} else {
		out.WriteString("if(start>length)return false;size_t last=length;\n")
	}
	if regexpProgram.nativeAnchored() {
		out.WriteString("if(start!=0)return false;\n")
	}
	if endAnchored {
		// A trailing non-multiline end assertion and a fixed width admit only
		// this start. Sticky calls must already be at that start.
		if regexpProgram.flags.Sticky {
			out.WriteString("if(start!=last)return false;\n")
		} else {
			out.WriteString("if(start>last)return false;start=last;\n")
		}
	}
	out.WriteString("while(start<=last){size_t at=start;\n")
	if !endAnchored && !regexpProgram.nativeAnchored() && !regexpProgram.flags.Sticky && first != "NULL" {
		fmt.Fprintf(
			&out,
			"ptrdiff_t candidate=%s(input,length,start);if(candidate<0)return false;start=(size_t)candidate;if(start>last)return false;at=start;\n",
			first,
		)
	} else if filter && !endAnchored && !regexpProgram.nativeAnchored() && !regexpProgram.flags.Sticky {
		fmt.Fprintf(
			&out,
			"while(start<=last&&start<length&&!(%s_test_first[input[start]/64]&(UINT64_C(1)<<(input[start]%%64))))start++;if(start>last)return false;at=start;\n",
			name,
		)
	}
	hasFailure := false
	firstSet := true
	firstProven := !endAnchored &&
		!regexpProgram.nativeAnchored() &&
		!regexpProgram.flags.Sticky &&
		filter &&
		(first == "NULL" || regexpProgram.nativeLiteralWindow(name) == "")
	for _, instruction := range regexpProgram.code {
		switch instruction.operation {
		case operationSave:
		case operationAssert:
			hasFailure = true
			if instruction.assertion == Start {
				out.WriteString("if(at!=0)goto failed;\n")
			} else {
				out.WriteString("if(at!=length)goto failed;\n")
			}
		case operationSet:
			if firstSet && firstProven {
				// The emitted first-set scan already proved this predicate.
				out.WriteString("at++;\n")
				firstSet = false
				continue
			}
			firstSet = false
			hasFailure = true
			var ranges []RuneRange
			for character := rune(0); character < 128; character++ {
				fold := canonicalize(character, instruction.flags)
				if instruction.set.contains(fold) {
					ranges = append(ranges, RuneRange{character, character})
				}
			}
			out.WriteString("if(at>=length||!(")
			for index, runeRange := range normalizeRanges(ranges) {
				if index > 0 {
					out.WriteString("||")
				}
				fmt.Fprintf(&out, "(input[at]>=%d&&input[at]<=%d)", runeRange.From, runeRange.To)
			}
			if len(ranges) == 0 {
				out.WriteString("false")
			}
			out.WriteString("))goto failed;at++;\n")
		case operationAccept:
			out.WriteString("*position=(ptrdiff_t)at;return true;\n")
		}
	}
	if hasFailure {
		out.WriteString("failed:;")
		if endAnchored || regexpProgram.nativeAnchored() || regexpProgram.flags.Sticky {
			out.WriteString("return false;")
		} else {
			out.WriteString("start++;")
		}
	}
	out.WriteString("}return false;}\n")
	return out.String()
}

func (regexpProgram *Program) nativeBooleanWidth() (int, bool) {
	minimum, endOffset := 0, -1
	for _, instruction := range regexpProgram.code {
		if instruction.operation == operationSet {
			minimum++
		} else if instruction.operation == operationAssert && instruction.assertion == End {
			endOffset = minimum
		}
	}
	return minimum, endOffset == minimum
}

// An anchored scalar star followed by one scalar needs no choice points for a
// stateless boolean result. Captures and stateful calls retain the VM, because
// their preferred end depends on greediness. Saves do not affect existence.
func (regexpProgram *Program) nativeRepeatedAscii(name string) string {
	if regexpProgram.flags.Global || regexpProgram.flags.Sticky {
		return ""
	}
	pc := 0
	skipSaves := func() {
		for pc < len(regexpProgram.code) && regexpProgram.code[pc].operation == operationSave {
			pc++
		}
	}
	skipSaves()
	if pc >= len(regexpProgram.code) ||
		regexpProgram.code[pc].operation != operationAssert ||
		regexpProgram.code[pc].assertion != Start ||
		regexpProgram.code[pc].flags.Multiline {
		return ""
	}
	pc++
	skipSaves()
	if pc+2 >= len(regexpProgram.code) || regexpProgram.code[pc].operation != operationRepeatInit {
		return ""
	}
	id := regexpProgram.code[pc].x
	pc++
	choice := pc
	repeat := regexpProgram.code[pc]
	if repeat.operation != operationRepeat ||
		repeat.x != id ||
		repeat.minimum == nil ||
		repeat.minimum.Sign() != 0 ||
		repeat.maximum != nil {
		return ""
	}
	pc++
	skipSaves()
	if pc >= len(regexpProgram.code) {
		return ""
	}
	body := regexpProgram.code[pc]
	pc++
	skipSaves()
	if pc >= len(regexpProgram.code) ||
		regexpProgram.code[pc].operation != operationRepeatEnd ||
		regexpProgram.code[pc].x != id ||
		regexpProgram.code[pc].y != choice ||
		repeat.y != pc+1 {
		return ""
	}
	pc++
	skipSaves()
	if pc >= len(regexpProgram.code) {
		return ""
	}
	tail := regexpProgram.code[pc]
	pc++
	skipSaves()
	if pc != len(regexpProgram.code)-1 || regexpProgram.code[pc].operation != operationAccept {
		return ""
	}
	var out strings.Builder
	for index, instruction := range []instruction{body, tail} {
		if instruction.operation != operationSet || instruction.direction != 1 || len(instruction.set.strings) != 0 {
			return ""
		}
		var bits [2]uint64
		for character := rune(0); character < 128; character++ {
			if instruction.set.contains(canonicalize(character, instruction.flags)) {
				bits[character/64] |= uint64(1) << uint(character%64)
			}
		}
		label := "repeat"
		if index == 1 {
			label = "tail"
		}
		fmt.Fprintf(
			&out,
			"static const uint64_t %s_%s[2]={UINT64_C(%d),UINT64_C(%d)};\n",
			name,
			label,
			bits[0],
			bits[1],
		)
	}
	fmt.Fprintf(
		&out,
		"static bool %s_test(const unsigned char *input,size_t length,ptrdiff_t *position){if(*position!=0)return false;for(size_t at=0;at<length;at++){unsigned c=input[at];\n",
		name,
	)
	// The tail may match after zero repetitions, even outside the body set.
	fmt.Fprintf(&out, "if(%s_tail[c/64]&(UINT64_C(1)<<(c%%64))){*position=(ptrdiff_t)at+1;return true;}\n", name)
	fmt.Fprintf(&out, "if(!(%s_repeat[c/64]&(UINT64_C(1)<<(c%%64))))return false;}return false;}\n", name)
	return out.String()
}

// A leading positive literal lookbehind supplies a necessary context filter.
// The VM still evaluates the assertion, including any captures. Negative,
// branching, folded and non-ASCII lookbehind remain completely general.
func (regexpProgram *Program) nativeLookbehindPrefix() []rune {
	for _, instruction := range regexpProgram.code {
		if instruction.operation == operationSave {
			continue
		}
		if instruction.operation != operationLook || instruction.negative {
			return nil
		}
		var reverse []rune
		for _, sub := range instruction.look.code {
			switch sub.operation {
			case operationSave, operationAccept:
			case operationSet:
				if sub.direction != -1 ||
					sub.flags.IgnoreCase ||
					len(sub.set.strings) != 0 ||
					len(sub.set.ranges) != 1 ||
					sub.set.ranges[0].From != sub.set.ranges[0].To ||
					sub.set.ranges[0].To >= 128 {
					return nil
				}
				reverse = append(reverse, sub.set.ranges[0].From)
			default:
				return nil
			}
		}
		for left, right := 0, len(reverse)-1; left < right; left, right = left+1, right-1 {
			reverse[left], reverse[right] = reverse[right], reverse[left]
		}
		return reverse
	}
	return nil
}
