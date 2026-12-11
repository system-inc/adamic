package regexp

import "math/bits"

// The regular engine forgets capture history only while locating a candidate.
// Backreferences and lookaround therefore cannot enter it. The ordered VM runs
// once at the earliest successful start to recover ECMAScript's chosen end and
// captures against the full input (not a slice with different assertion context).
const regularLimit = 768

type regularInstruction struct {
	operation    opcode
	x, y, source int
}
type regularProgram struct {
	code            []regularInstruction
	start           int
	classes         [128]uint8
	representatives []byte
}

func (regexpProgram *Program) compileRegular() *regularProgram {
	for _, instruction := range regexpProgram.code {
		// Unicode boundary assertions can match a pair interior in V8; retain its VM walk.
		if instruction.operation == operationAssert &&
			instruction.assertion >= WordBoundary &&
			unicodeMode(instruction.flags) {
			return nil
		}
		if instruction.operation == operationReference || instruction.operation == operationLook {
			return nil
		}
		if instruction.operation == operationSet && (instruction.direction != 1 || len(instruction.set.strings) != 0) {
			return nil
		}
		if instruction.operation == operationRepeat && (!instruction.minimum.IsUint64() ||
			instruction.minimum.Uint64() > 32 ||
			instruction.maximum != nil && (!instruction.maximum.IsUint64() || instruction.maximum.Uint64() > 32)) {
			return nil
		}
	}
	regularProgram := &regularProgram{}
	add := func(instruction regularInstruction) int {
		if len(regularProgram.code) >= regularLimit {
			return -1
		}
		regularProgram.code = append(regularProgram.code, instruction)
		return len(regularProgram.code) - 1
	}
	accept := add(regularInstruction{operation: operationAccept})
	// Empty bounded bodies can expand exponentially without adding states.
	// Bound construction work as well as output size, then retain the VM.
	work := 0
	var segment func(int, int, int) int
	segment = func(lo, hi, exit int) int {
		// entry is where the code from pc to hi begins, built backward from exit.
		entry := exit
		work++
		if work > regularLimit*8 {
			return -1
		}
		mapped := map[int]int{hi: exit}
		for pc := hi - 1; pc >= lo; pc-- {
			instruction := regexpProgram.code[pc]
			switch instruction.operation {
			case operationRepeatEnd:
				choice := instruction.y
				instruction := regexpProgram.code[choice]
				if instruction.maximum == nil {
					loop := add(regularInstruction{operation: operationSplit, y: entry})
					if loop < 0 {
						return -1
					}
					body := segment(choice+1, pc, loop)
					if body < 0 {
						return -1
					}
					regularProgram.code[loop].x = body
					entry = loop
				} else {
					for count := instruction.maximum.Uint64(); count > instruction.minimum.Uint64(); count-- {
						body := segment(choice+1, pc, entry)
						if body < 0 {
							return -1
						}
						entry = add(regularInstruction{operation: operationSplit, x: body, y: entry})
						if entry < 0 {
							return -1
						}
					}
				}
				for count := uint64(0); count < instruction.minimum.Uint64(); count++ {
					entry = segment(choice+1, pc, entry)
					if entry < 0 {
						return -1
					}
				}
				pc = choice - 1
			case operationSet, operationAssert:
				entry = add(regularInstruction{operation: instruction.operation, x: entry, source: pc})
			case operationSplit:
				preferred, preferredMapped := mapped[instruction.x]
				alternative, alternativeMapped := mapped[instruction.y]
				if !preferredMapped || !alternativeMapped {
					return -1
				}
				entry = add(regularInstruction{operation: operationSplit, x: preferred, y: alternative})
			case operationJump:
				var ok bool
				entry, ok = mapped[instruction.x]
				if !ok {
					return -1
				}
			case operationSave, operationReference:
				// operationReference is unreachable unless the eligibility guard is mutated.
			case operationAccept:
				entry = accept
			default:
				return -1
			}
			if entry < 0 {
				return -1
			}
			mapped[pc] = entry
		}
		return entry
	}
	regularProgram.start = segment(0, len(regexpProgram.code), accept)
	if regularProgram.start < 0 {
		return nil
	}
	// ASCII alphabet classes preserve every consuming predicate and assertion.
	// Folding is performed at compile time with exactly the VM's Canonicalize.
	keys := map[string]uint8{}
	for character := 0; character < 128; character++ {
		key := make([]byte, (len(regularProgram.code)+7)/8+2)
		for pc, regularInstruction := range regularProgram.code {
			if regularInstruction.operation == operationSet {
				setInstruction := regexpProgram.code[regularInstruction.source]
				if setInstruction.set.contains(canonicalize(rune(character), setInstruction.flags)) {
					key[pc/8] |= 1 << uint(pc%8)
				}
			}
		}
		if wordCharacter(rune(character), Flags{}) {
			key[len(key)-2] = 1
		}
		if lineTerminator(rune(character)) {
			key[len(key)-1] = 1
		}
		id, ok := keys[string(key)]
		if !ok {
			id = uint8(len(regularProgram.representatives))
			keys[string(key)] = id
			regularProgram.representatives = append(regularProgram.representatives, byte(character))
		}
		regularProgram.classes[character] = id
	}
	return regularProgram
}

func regularAssertion(instruction instruction, input []uint16, at int) bool {
	switch instruction.assertion {
	case Start:
		return at == 0 || instruction.flags.Multiline && lineTerminator(rune(input[at-1]))
	case End:
		return at == len(input) || instruction.flags.Multiline && lineTerminator(rune(input[at]))
	default:
		left, _, leftReadable := readCharacter(input, at, -1, unicodeMode(instruction.flags))
		right, _, rightReadable := readCharacter(input, at, 1, unicodeMode(instruction.flags))
		boundary := (leftReadable && wordCharacter(left, instruction.flags)) !=
			(rightReadable && wordCharacter(right, instruction.flags))
		return boundary != (instruction.assertion == NotWordBoundary)
	}
}

// Merging threads keeps the earliest start at each state. With no references or
// lookaround their future languages are identical. Once a candidate accepts,
// only threads from earlier starts need finish before capture recovery.
func (regexpProgram *Program) regularFind(input []uint16, start int, sticky bool) int {
	regularProgram := regexpProgram.regular
	current := make([]int, len(regularProgram.code))
	next := make([]int, len(regularProgram.code))
	for index := range current {
		current[index] = -1
		next[index] = -1
	}
	best := -1
	for at := start; ; {
		var pending [12]uint64
		put := func(pc, origin int) {
			if current[pc] < 0 || origin < current[pc] {
				current[pc] = origin
				pending[pc/64] |= uint64(1) << uint(pc%64)
			}
		}
		if best < 0 && (at == start || !sticky && !regexpProgram.anchored) {
			put(regularProgram.start, at)
		}
		for pc, origin := range current {
			if origin >= 0 {
				pending[pc/64] |= uint64(1) << uint(pc%64)
			}
		}
		for {
			pc := -1
			for index, word := range pending {
				if word != 0 {
					pc = index*64 + bits.TrailingZeros64(word)
					pending[index] &= pending[index] - 1
					break
				}
			}
			if pc < 0 {
				break
			}
			instruction := regularProgram.code[pc]
			origin := current[pc]
			if best >= 0 && origin >= best {
				continue
			}
			switch instruction.operation {
			case operationAccept:
				best = origin
			case operationSplit:
				put(instruction.x, origin)
				put(instruction.y, origin)
			case operationAssert:
				if regularAssertion(regexpProgram.code[instruction.source], input, at) {
					put(instruction.x, origin)
				}
			}
		}
		if at == len(input) {
			return best
		}
		character, to, readable := readCharacter(input, at, 1, unicodeMode(regexpProgram.flags))
		if !readable {
			to = at + 1
		}
		alive := false
		for pc, origin := range current {
			if origin < 0 || best >= 0 && origin >= best {
				continue
			}
			regularInstruction := regularProgram.code[pc]
			if regularInstruction.operation == operationSet && readable {
				setInstruction := regexpProgram.code[regularInstruction.source]
				if setInstruction.set.contains(canonicalize(character, setInstruction.flags)) &&
					(next[regularInstruction.x] < 0 || origin < next[regularInstruction.x]) {
					next[regularInstruction.x] = origin
					alive = true
				}
			}
		}
		if !alive && (best >= 0 || sticky || regexpProgram.anchored) {
			return best
		}
		current, next = next, current
		for index := range next {
			next[index] = -1
		}
		at = to
	}
}
