package regexp

import (
	"fmt"
	"slices"
	"strings"
)

// V8DivergenceError is a backend compatibility refusal, not an ECMAScript
// SyntaxError. Keep parsing and reference bytecode available for diagnosis.
type V8DivergenceError struct {
	Behavior string
	Section  string
}

func (divergenceError *V8DivergenceError) Error() string {
	return fmt.Sprintf(
		"RegExp refused: V8 %s departs from ECMA-262 %s; native and JavaScript must agree",
		divergenceError.Behavior,
		divergenceError.Section,
	)
}

// NativeCompatibility also gates stage 0's JavaScript backend, which lowers
// through the same compiled program. A refused program emits neither backend.
func (regexpProgram *Program) NativeCompatibility() error { return regexpProgram.v8Refusal }

func modifiedFlags(flags Flags, group *Group) Flags {
	flags.IgnoreCase = (flags.IgnoreCase || group.Enable.IgnoreCase) && !group.Disable.IgnoreCase
	flags.Multiline = (flags.Multiline || group.Enable.Multiline) && !group.Disable.Multiline
	flags.DotAll = (flags.DotAll || group.Enable.DotAll) && !group.Disable.DotAll
	return flags
}

func v8Divergence(tree *Pattern, properties PropertyProvider) error {
	// RegExpParserImpl::flags_ changes on '(' but not ')', unlike each
	// builder's scoped flags. Track source order, including alternatives and
	// lookbehind, not the VM's execution order. An ordinary '(' resets it.
	parserFlags := tree.Flags
	legacyAlternative := false
	var visit func(Node, Flags) error
	visit = func(node Node, flags Flags) error {
		switch node := node.(type) {
		case *Disjunction:
			outerAlternative := legacyAlternative
			defer func() { legacyAlternative = outerAlternative }()
			for index, alternative := range node.Alternatives {
				legacyAlternative = outerAlternative || index != 0
				for _, term := range alternative.Terms {
					if visitError := visit(term, flags); visitError != nil {
						return visitError
					}
				}
			}
		case *Quantifier:
			return visit(node.Atom, flags)
		case *Group:
			groupFlags := modifiedFlags(flags, node)
			parserFlags = groupFlags
			return visit(node.Body, groupFlags)
		case *CharacterClass:
			set, compileClassError := compileClass(node.Expr, flags, properties)
			if compileClassError != nil {
				return compileClassError
			}
			// In legacy mode V8 loses an enabled scoped i when compiling
			// a negated class on a later alternative. The first branch and
			// case-closed classes are controls, not blanket refusals.
			if !unicodeMode(flags) && flags.IgnoreCase && !tree.Flags.IgnoreCase && legacyAlternative && node.Negated {
				actualFlags := flags
				actualFlags.IgnoreCase = false
				actual, compileClassError := compileClass(node.Expr, actualFlags, properties)
				if compileClassError != nil {
					return compileClassError
				}
				if !sameCharacterSets(matchedCharacters(set, flags), actual) {
					return &V8DivergenceError{
						"drops scoped i on a later alternative's negated legacy class",
						"22.2.2.7 CompileAtom and 22.2.2.7.4 UpdateModifiers",
					}
				}
			}
			if flags.UnicodeSets {
				// The reported ab|a| shape also hangs V8's replacement slow
				// path when an empty match is advanced into a surrogate pair.
				// Direct exec ordering agrees with 22.2.2.7; do not call it a
				// demonstrated ordering bug. Refuse the ruled-on mixed shape.
				if len(set.ranges) > 0 &&
					slices.ContainsFunc(set.strings, func(text []rune) bool { return len(text) == 0 }) &&
					slices.ContainsFunc(set.strings, func(text []rune) bool { return len(text) > 1 }) {
					return &V8DivergenceError{
						"can repeat an earlier empty match and hang replacement for mixed-length \\q alternatives",
						"22.2.2.7 CompileAtom and 22.2.6.11 RegExp.prototype [ Symbol.replace ] / AdvanceStringIndex",
					}
				}
				actual, v8ClassError := v8Class(node.Expr, parserFlags, properties)
				if v8ClassError != nil {
					return v8ClassError
				}
				// V8 parses class strings with its stale flags, but the
				// string matcher uses the builder's correctly scoped flags.
				// Canonicalize strings again for this comparison only; do
				// not expand singleton ranges, which carry the other bug.
				actual.strings = foldSet(characterSet{strings: actual.strings}, flags).strings
				if node.Negated {
					set = negateSet(set, flags)
					actual.ranges = subtractRanges([]RuneRange{{0, maximumCharacter(flags)}}, actual.ranges)
				}
				if !sameCharacterSets(matchedCharacters(set, flags), actual) {
					if parserFlags.IgnoreCase != flags.IgnoreCase {
						return modifierDivergence()
					}
					return &V8DivergenceError{
						"does not case-fold singleton \\q class strings under iv",
						"22.2.2.9 CompileToCharSet and 22.2.2.10 CompileClassSetString",
					}
				}
			} else if flags.Unicode &&
				parserFlags.IgnoreCase != flags.IgnoreCase &&
				classWordEscape(node.Expr, !parserFlags.IgnoreCase) {
				actual, v8UnicodeClassError := v8UnicodeClass(node.Expr, flags, parserFlags, properties)
				if v8UnicodeClassError != nil {
					return v8UnicodeClassError
				}
				actual = foldSet(actual, flags)
				if node.Negated {
					set = negateSet(set, flags)
					actual = negateSet(actual, flags)
				}
				if !sameCharacterSets(matchedCharacters(set, flags), matchedCharacters(actual, flags)) {
					return modifierDivergence()
				}
			}
		case *Character:
			if unicodeMode(flags) && parserFlags.IgnoreCase != flags.IgnoreCase {
				if flags.UnicodeSets && node.Kind == PropertyEscape {
					expected, compileCharacterError := compileCharacter(node, flags, properties)
					if compileCharacterError != nil {
						return compileCharacterError
					}
					actual, compileCharacterError := compileCharacter(node, parserFlags, properties)
					if compileCharacterError != nil {
						return compileCharacterError
					}
					if !sameCharacterSets(matchedCharacters(expected, flags), matchedCharacters(actual, parserFlags)) {
						return modifierDivergence()
					}
				} else if node.Kind == ClassEscape &&
					(node.Raw == `\W` || parserFlags.IgnoreCase && strings.EqualFold(node.Raw, `\w`)) {
					return modifierDivergence()
				}
			}
		case *Assertion, *Backreference, *Dot:
			// No ruled-on divergence involves these atoms.
		}
		return nil
	}
	return visit(tree.Body, tree.Flags)
}

// A non-v Unicode class uses the builder's flags for literals and ranges,
// but V8 expands word escapes with its parser flags first. Combine the raw
// operands before the builder folds them, preserving masks such as [\w\W].
func v8UnicodeClass(
	expression ClassExpression,
	flags, parserFlags Flags,
	properties PropertyProvider,
) (characterSet, error) {
	switch typed := expression.(type) {
	case *ClassCharacter:
		operandFlags := flags
		if typed.Character.Kind == ClassEscape && strings.EqualFold(typed.Character.Raw, `\w`) {
			operandFlags = parserFlags
		}
		set, compileCharacterError := compileCharacter(typed.Character, operandFlags, properties)
		return matchedCharacters(set, operandFlags), compileCharacterError
	case *ClassUnion:
		var result characterSet
		for _, operand := range typed.Operands {
			set, v8UnicodeClassError := v8UnicodeClass(operand, flags, parserFlags, properties)
			if v8UnicodeClassError != nil {
				return result, v8UnicodeClassError
			}
			result.ranges = append(result.ranges, set.ranges...)
		}
		result.ranges = normalizeRanges(result.ranges)
		return result, nil
	default:
		set, compileClassError := compileClass(typed, flags, properties)
		return matchedCharacters(set, flags), compileClassError
	}
}

func modifierDivergence() error {
	return &V8DivergenceError{
		"leaks or drops a scoped i modifier in a later Unicode class or word escape",
		"22.2.2.7 CompileAtom and 22.2.2.7.4 UpdateModifiers",
	}
}

// Convert canonical-domain ranges into the actual code points accepted by a
// matcher. This lets us retain classes whose other operands mask V8's bug.
func matchedCharacters(set characterSet, flags Flags) characterSet {
	if flags.IgnoreCase {
		ranges := slices.Clone(set.ranges)
		table := simpleCaseFold[:]
		if !unicodeMode(flags) {
			table = legacyUppercase[:]
		}
		for _, pair := range table {
			if set.contains(pair[1]) {
				ranges = append(ranges, RuneRange{pair[0], pair[0]})
			}
		}
		set.ranges = normalizeRanges(ranges)
	}
	return set
}

func sameCharacterSets(left, right characterSet) bool {
	if !slices.Equal(left.ranges, right.ranges) || len(left.strings) != len(right.strings) {
		return false
	}
	for _, text := range left.strings {
		if !slices.ContainsFunc(right.strings, func(other []rune) bool { return slices.Equal(text, other) }) {
			return false
		}
	}
	return true
}

// V8 expands ordinary v operands to their equivalence classes, but puts a
// one-code-point ClassString directly in the ranges as its folded spelling.
func v8Class(expression ClassExpression, flags Flags, properties PropertyProvider) (characterSet, error) {
	switch typed := expression.(type) {
	case *ClassString:
		return compileClass(typed, flags, properties)
	case *ClassUnion:
		var result characterSet
		for _, operand := range typed.Operands {
			set, v8ClassError := v8Class(operand, flags, properties)
			if v8ClassError != nil {
				return result, v8ClassError
			}
			result.ranges = append(result.ranges, set.ranges...)
			result.strings = append(result.strings, set.strings...)
		}
		result.ranges = normalizeRanges(result.ranges)
		return result, nil
	case *ClassIntersection:
		left, v8ClassError := v8Class(typed.Left, flags, properties)
		if v8ClassError != nil {
			return left, v8ClassError
		}
		right, v8ClassError := v8Class(typed.Right, flags, properties)
		return combineSets(left, right, true), v8ClassError
	case *ClassSubtraction:
		left, v8ClassError := v8Class(typed.Left, flags, properties)
		if v8ClassError != nil {
			return left, v8ClassError
		}
		right, v8ClassError := v8Class(typed.Right, flags, properties)
		return combineSets(left, right, false), v8ClassError
	case *ClassNegation:
		set, v8ClassError := v8Class(typed.Operand, flags, properties)
		set.ranges = subtractRanges([]RuneRange{{0, maximumCharacter(flags)}}, set.ranges)
		return set, v8ClassError
	default:
		set, compileClassError := compileClass(typed, flags, properties)
		return matchedCharacters(set, flags), compileClassError
	}
}

func classWordEscape(expression ClassExpression, uppercaseOnly bool) bool {
	switch typed := expression.(type) {
	case *ClassCharacter:
		return typed.Character.Kind == ClassEscape &&
			(typed.Character.Raw == `\W` || !uppercaseOnly && typed.Character.Raw == `\w`)
	case *ClassUnion:
		return slices.ContainsFunc(
			typed.Operands,
			func(operand ClassExpression) bool { return classWordEscape(operand, uppercaseOnly) },
		)
	case *ClassNegation:
		return classWordEscape(typed.Operand, uppercaseOnly)
	case *ClassIntersection, *ClassRange, *ClassString, *ClassSubtraction:
		// A range holds no class escape, and set operations and class strings exist only under v, which
		// this non-v check never sees.
	}
	return false
}
