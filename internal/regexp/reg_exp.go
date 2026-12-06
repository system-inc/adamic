package regexp

import "unicode/utf16"

// RegExp owns JavaScript's mutable lastIndex. Programs can be shared by instances.
// LastIndex is already converted by ToLength by the embedding runtime.
type RegExp struct {
	Program        *Program
	LastIndex      uint64
	StepLimit      uint64
	DisableRegular bool
}

// Exec accepts exact UTF-16, including lone surrogates. A zero StepLimit is unlimited.
func (exp *RegExp) Exec(input []uint16) (*Match, error) {
	program := exp.Program
	start := uint64(0)
	stateful := program.flags.Global || program.flags.Sticky
	if stateful {
		start = exp.LastIndex
	}
	budget := executionBudget{limit: exp.StepLimit}
	// V8 first rewinds a lastIndex inside a pair, but its assertion-only
	// paths can subsequently try the low-half position. ECMA-262 22.2.2.2
	// and 22.2.7.2 describe a code-point Input list with no such position.
	if unicodeMode(program.flags) &&
		start > 0 &&
		start < uint64(len(input)) &&
		high(input[start-1]) &&
		low(input[start]) {
		start--
	}
	stickyEnd := start
	if stateful &&
		exp.LastIndex == start+1 &&
		start+1 < uint64(len(input)) &&
		high(input[start]) &&
		low(input[start+1]) {
		stickyEnd++
	}
	for start <= uint64(len(input)) {
		position := int(start)
		if program.anchored && position != 0 {
			break
		}
		if program.regular != nil && exp.StepLimit == 0 && !exp.DisableRegular {
			position = program.regularFind(input, position, program.flags.Sticky)
			if position < 0 {
				break
			}
		}
		if !program.anchored && !program.flags.Sticky {
			for position < len(input) {
				unit := input[position]
				possible := !program.filterFirst ||
					unit >= 128 ||
					program.firstAscii[unit/64]&(uint64(1)<<uint(unit%64)) != 0
				prefix := len(program.prefix) == 0
				if len(program.prefix) > 0 && position+len(program.prefix) <= len(input) {
					prefix = true
					for index, character := range program.prefix {
						if input[position+index] != uint16(character) {
							prefix = false
							break
						}
					}
				}
				if possible && prefix {
					break
				}
				_, next, readable := readCharacter(input, position, 1, unicodeMode(program.flags))
				if !readable {
					next = position + 1
				}
				position = next
			}
		}
		caps := make([]int, 2*(program.captures+1))
		for index := range caps {
			caps[index] = -1
		}
		caps[0] = position
		state, ok, runError := program.run(input, position, caps, &budget)
		if runError != nil {
			return nil, runError
		}
		if ok {
			state.caps[1] = state.position
			match := &Match{Captures: make([]Capture, program.captures+1), Groups: map[string]Capture{}}
			for index := range match.Captures {
				match.Captures[index] = Capture{state.caps[2*index], state.caps[2*index+1]}
			}
			for name, ids := range program.names {
				capture := Capture{-1, -1}
				for _, id := range ids {
					if match.Captures[id].Start >= 0 {
						capture = match.Captures[id]
					}
				}
				match.Groups[name] = capture
			}
			if stateful {
				exp.LastIndex = uint64(state.position)
			}
			return match, nil
		}
		if program.anchored || program.flags.Sticky && start >= stickyEnd {
			break
		}
		// Irregexp searches UTF-16 positions even under u/v. A consuming
		// matcher rejects pair interiors; \B and negative lookaround can
		// accept there. Match Node rather than AdvanceStringIndex's spec walk.
		start = uint64(position + 1)
	}
	if stateful {
		exp.LastIndex = 0
	}
	return nil, nil
}

// ExecString is a convenience for well-formed UTF-8; use Exec for lone surrogates.
func (exp *RegExp) ExecString(input string) (*Match, error) {
	return exp.Exec(utf16.Encode([]rune(input)))
}
