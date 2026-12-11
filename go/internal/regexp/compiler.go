package regexp

import (
	"fmt"
	"slices"
	"unicode/utf16"
)

type compiler struct {
	program    *Program
	groups     map[*Group]int
	properties PropertyProvider
}

func (regexpCompiler *compiler) emit(instruction instruction) int {
	at := len(regexpCompiler.program.code)
	regexpCompiler.program.code = append(regexpCompiler.program.code, instruction)
	return at
}

func (regexpCompiler *compiler) disjunction(disjunction *Disjunction, flags Flags, dir int) error {
	var jumps []int
	for index, alternative := range disjunction.Alternatives {
		split := -1
		if index+1 < len(disjunction.Alternatives) {
			split = regexpCompiler.emit(instruction{operation: operationSplit, x: len(regexpCompiler.program.code) + 1})
		}
		terms := slices.Clone(alternative.Terms)
		// The parser preserves raw astral literals. In legacy mode they are two
		// atoms; a suffix quantifier applies only to the trailing code unit.
		var normalized []Node
		for _, term := range terms {
			if character, ok := term.(*Character); ok && character.Value > 0xffff && !unicodeMode(flags) {
				highSurrogate, lowSurrogate := utf16.EncodeRune(character.Value)
				normalized = append(normalized, &Character{Value: highSurrogate}, &Character{Value: lowSurrogate})
				continue
			}
			if quantifier, ok := term.(*Quantifier); ok && !unicodeMode(flags) {
				if character, ok := quantifier.Atom.(*Character); ok && character.Value > 0xffff {
					highSurrogate, lowSurrogate := utf16.EncodeRune(character.Value)
					copyQ := *quantifier
					copyQ.Atom = &Character{Value: lowSurrogate}
					normalized = append(normalized, &Character{Value: highSurrogate}, &copyQ)
					continue
				}
			}
			normalized = append(normalized, term)
		}
		terms = normalized
		if dir < 0 {
			slices.Reverse(terms)
		}
		for _, term := range terms {
			if nodeError := regexpCompiler.node(term, flags, dir); nodeError != nil {
				return nodeError
			}
		}
		if split >= 0 {
			jumps = append(jumps, regexpCompiler.emit(instruction{operation: operationJump}))
			regexpCompiler.program.code[split].y = len(regexpCompiler.program.code)
		}
	}
	for _, jump := range jumps {
		regexpCompiler.program.code[jump].x = len(regexpCompiler.program.code)
	}
	return nil
}

func (regexpCompiler *compiler) node(node Node, flags Flags, dir int) error {
	base := instruction{direction: dir, flags: flags}
	switch typed := node.(type) {
	case *Disjunction:
		return regexpCompiler.disjunction(typed, flags, dir)
	case *Character:
		set, compileCharacterError := compileCharacter(typed, flags, regexpCompiler.properties)
		if compileCharacterError != nil {
			return compileCharacterError
		}
		base.operation = operationSet
		base.set = set
		regexpCompiler.emit(base)
	case *CharacterClass:
		set, compileClassError := compileClass(typed.Expression, flags, regexpCompiler.properties)
		if compileClassError != nil {
			return compileClassError
		}
		if typed.Negated {
			set = negateSet(set, flags)
		}
		base.operation = operationSet
		base.set = set
		regexpCompiler.emit(base)
	case *Dot:
		base.operation = operationSet
		base.set = characterSet{ranges: []RuneRange{{0, maximumCharacter(flags)}}}
		if !flags.DotAll {
			base.set.ranges = subtractRanges(base.set.ranges, []RuneRange{{10, 10}, {13, 13}, {0x2028, 0x2029}})
		}
		regexpCompiler.emit(base)
	case *Assertion:
		base.operation = operationAssert
		base.assertion = typed.Kind
		regexpCompiler.emit(base)
	case *Backreference:
		base.operation = operationReference
		if typed.Name != "" {
			base.references = regexpCompiler.program.names[typed.Name]
		} else {
			base.references = []int{typed.Index}
		}
		regexpCompiler.emit(base)
	case *Group:
		flags.IgnoreCase = (flags.IgnoreCase || typed.Enable.IgnoreCase) && !typed.Disable.IgnoreCase
		flags.Multiline = (flags.Multiline || typed.Enable.Multiline) && !typed.Disable.Multiline
		flags.DotAll = (flags.DotAll || typed.Enable.DotAll) && !typed.Disable.DotAll
		if typed.Kind >= PositiveLookahead {
			direction := 1
			if typed.Kind == PositiveLookbehind || typed.Kind == NegativeLookbehind {
				direction = -1
			}
			sub := &Program{
				flags:    flags,
				captures: regexpCompiler.program.captures,
				names:    regexpCompiler.program.names,
			}
			child := compiler{program: sub, groups: regexpCompiler.groups, properties: regexpCompiler.properties}
			if disjunctionError := child.disjunction(typed.Body, flags, direction); disjunctionError != nil {
				return disjunctionError
			}
			child.emit(instruction{operation: operationAccept})
			base.operation = operationLook
			base.look = sub
			base.negative = typed.Kind == NegativeLookahead || typed.Kind == NegativeLookbehind
			regexpCompiler.emit(base)
		} else {
			id := regexpCompiler.groups[typed]
			if id != 0 {
				regexpCompiler.emit(instruction{operation: operationSave, x: 2*id + boolInt(dir < 0)})
			}
			if disjunctionError := regexpCompiler.disjunction(typed.Body, flags, dir); disjunctionError != nil {
				return disjunctionError
			}
			if id != 0 {
				regexpCompiler.emit(instruction{operation: operationSave, x: 2*id + boolInt(dir > 0)})
			}
		}
	case *Quantifier:
		id := regexpCompiler.program.repeats
		regexpCompiler.program.repeats++
		regexpCompiler.emit(instruction{operation: operationRepeatInit, x: id})
		choice := regexpCompiler.emit(instruction{
			operation: operationRepeat,
			x:         id,
			minimum:   typed.Minimum,
			maximum:   typed.Maximum,
			greedy:    typed.Greedy,
		})
		var collect func(Node)
		collect = func(node Node) {
			switch typed := node.(type) {
			case *Group:
				if group := regexpCompiler.groups[typed]; group != 0 {
					regexpCompiler.program.code[choice].clear = append(regexpCompiler.program.code[choice].clear, group)
				}
				collect(typed.Body)
			case *Quantifier:
				collect(typed.Atom)
			case *Disjunction:
				for _, alternative := range typed.Alternatives {
					for _, term := range alternative.Terms {
						collect(term)
					}
				}
			case *Assertion, *Backreference, *Character, *CharacterClass, *Dot:
				// Leaves hold no capture for an iteration to clear.
			}
		}
		collect(typed.Atom)
		if nodeError := regexpCompiler.node(typed.Atom, flags, dir); nodeError != nil {
			return nodeError
		}
		regexpCompiler.emit(instruction{operation: operationRepeatEnd, x: id, y: choice, minimum: typed.Minimum})
		regexpCompiler.program.code[choice].y = len(regexpCompiler.program.code)
	default:
		return fmt.Errorf("regexp: unsupported syntax %T", typed)
	}
	return nil
}
