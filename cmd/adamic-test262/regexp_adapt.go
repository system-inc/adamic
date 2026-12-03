package main

import (
	"encoding/json"
	"strings"
)

// The matcher validates the current ECMAScript grammar and Unicode properties;
// the pinned TypeScript checker still rejects some of those literal spellings.
// Under the pristine intrinsic binding, an equivalent constant constructor has
// the same source, flags, identity, captures and evaluation position.
func adaptRegExpLiterals(source string) adapted {
	tokens := tokenize(source)
	counts := map[string]int{}
	if !regexpPristine(tokens) {
		return adapted{Source: source, Counts: counts}
	}
	var edits []edit
	for _, token := range tokens {
		if token.kind != "regexp" {
			continue
		}
		last := strings.LastIndex(token.text, "/")
		if last <= 0 {
			continue
		}
		pattern := token.text[1:last]
		flags := token.text[last+1:]
		// A JSON string is a JavaScript string literal, so the constructor gets the literal's exact pattern and flags.
		patternLiteral, patternEncodeError := json.Marshal(pattern)
		flagsLiteral, flagsEncodeError := json.Marshal(flags)
		if patternEncodeError != nil || flagsEncodeError != nil {
			continue
		}
		edits = append(edits, edit{
			token.start,
			token.end,
			"(new RegExp(" + string(patternLiteral) + ", " + string(flagsLiteral) + "))",
		})
		counts["regex-literal-constructor"]++
	}
	return adapted{Source: applyEdits(source, edits), Counts: counts}
}

// These adapters preserve each assertion. Expected arrays with immediately
// assigned literal metadata become a fixed object holding the array and those
// fields. Match reads use a checked unwrap, never a cast asserting they exist.
// The original Node test is an independent prerequisite for every reported pass.
func adaptRegExp(source string) adapted {
	counts := map[string]int{}
	rewritten := adaptRegExpNull(source, counts)
	rewritten = adaptRegExpExpected(rewritten, counts)
	rewritten = adaptRegExpReads(rewritten, counts)
	rewritten = adaptRegExpCodePoint(rewritten, counts)
	rewritten = adaptRegExpStringCollector(rewritten, counts)
	rewritten = adaptRegExpHarnessRecord(rewritten, counts)
	return adapted{Source: rewritten, Counts: counts}
}

// Empty diagnostic collectors are otherwise typed never[] at their declaration.
// Prove all uses are string-producing pushes or length/join reads; no alias or
// reassignment is accepted. The annotation changes no evaluation or assertion.
//
// Mutates: counts the caller's tally of adaptations, one entry per kind this adapter applied
func adaptRegExpStringCollector(source string, counts map[string]int) string {
	tokens := tokenize(source)
	var edits []edit
	for declaration := 0; declaration+5 < len(tokens); declaration++ {
		if (tokens[declaration].text != "const" && tokens[declaration].text != "let") ||
			tokens[declaration+1].kind != "ident" ||
			tokens[declaration+2].text != "=" ||
			tokens[declaration+3].text != "[" ||
			tokens[declaration+4].text != "]" ||
			tokens[declaration+5].text != ";" {
			continue
		}
		name := tokens[declaration+1].text
		valid, pushes := true, 0
		for use := 0; use < len(tokens); use++ {
			if tokens[use].text != name || use == declaration+1 {
				continue
			}
			if use <= declaration+5 || use+2 >= len(tokens) || tokens[use+1].text != "." {
				valid = false
				break
			}
			switch tokens[use+2].text {
			case "length":
				if use+3 < len(tokens) && (tokens[use+3].text == "=" ||
					tokens[use+3].text == "++" ||
					tokens[use+3].text == "--" ||
					tokens[use+3].text == "+=" ||
					tokens[use+3].text == "-=") {
					valid = false
				}
			case "push", "join":
				pushArguments, _, ok := tokenArguments(tokens, use+3)
				if !ok ||
					len(pushArguments) != 1 ||
					pushArguments[0][0] >= pushArguments[0][1] ||
					tokens[pushArguments[0][0]].kind != "str" {
					valid = false
					break
				}
				if tokens[use+2].text == "push" {
					pushes++
					if pushArguments[0][1]-pushArguments[0][0] > 1 && tokens[pushArguments[0][0]+1].text != "+" {
						valid = false
					}
				} else if pushArguments[0][1]-pushArguments[0][0] != 1 {
					valid = false
				}
			default:
				valid = false
			}
			if !valid {
				break
			}
		}
		if valid && pushes > 0 {
			edits = append(edits, edit{tokens[declaration+1].end, tokens[declaration+1].end, ": string[]"})
			counts["regex-string-collector"]++
		}
	}
	return applyEdits(source, edits)
}

// Generated character-class tests format a code point from the nonempty string
// yielded by for-of. Retain an explicit runtime check, without a type assertion.
//
// Mutates: counts the caller's tally of adaptations, one entry per kind this adapter applied
func adaptRegExpCodePoint(source string, counts map[string]int) string {
	tokens := tokenize(source)
	for _, token := range tokens {
		if token.text == "try" || token.text == "catch" {
			return source
		}
	}
	var edits []edit
	for index := 0; index+8 < len(tokens); index++ {
		if tokens[index].kind != "ident" ||
			(index > 0 && (tokens[index-1].text == "." || tokens[index-1].text == "?.")) ||
			tokens[index+1].text != "." ||
			tokens[index+2].text != "codePointAt" ||
			tokens[index+3].text != "(" ||
			tokens[index+4].text != "0" ||
			tokens[index+5].text != ")" ||
			tokens[index+6].text != "." ||
			tokens[index+7].text != "toString" ||
			tokens[index+8].text != "(" {
			continue
		}
		edits = append(edits, edit{
			tokens[index].start,
			tokens[index+5].end,
			"requiredCodePoint(" + source[tokens[index].start:tokens[index+5].end] + ")",
		})
		counts["regex-checked-code-point"]++
		index += 5
	}
	return applyEdits(source, edits)
}

// The upstream helper reads this optional field only. A fresh literal can
// supply its absent value explicitly without exposing a changed object shape.
//
// Mutates: counts the caller's tally of adaptations, one entry per kind this adapter applied
func adaptRegExpHarnessRecord(source string, counts map[string]int) string {
	tokens := tokenize(source)
	var edits []edit
	for index := 1; index < len(tokens); index++ {
		if (tokens[index].text == "testPropertyOfStrings" || tokens[index].text == "testExtendedCharacterClass") &&
			(tokens[index-1].text == "function" ||
				tokens[index-1].text == "const" ||
				tokens[index-1].text == "let" ||
				tokens[index-1].text == "var" ||
				(index+1 < len(tokens) && tokens[index+1].text == "=")) {
			return source
		}
	}
	for call := 0; call+2 < len(tokens); call++ {
		if tokens[call].text != "testPropertyOfStrings" && tokens[call].text != "testExtendedCharacterClass" {
			continue
		}
		if call > 0 && tokens[call-1].text == "." {
			continue
		}
		callArguments, end, ok := tokenArguments(tokens, call+1)
		if !ok || len(callArguments) != 1 {
			continue
		}
		record := callArguments[0]
		if record[1]-record[0] < 2 || tokens[record[0]].text != "{" || tokens[record[1]-1].text != "}" {
			continue
		}
		found, unsafe := false, false
		depth := 0
		for field := record[0] + 1; field < record[1]-1; field++ {
			if depth == 0 && (field == record[0]+1 || tokens[field-1].text == ",") {
				if tokens[field].text == "nonMatchStrings" {
					found = true
				}
				if tokens[field].kind != "ident" || field+1 >= record[1] || tokens[field+1].text != ":" {
					unsafe = true
				}
			}
			if matchingClose(tokens[field].text) != "" {
				depth++
			}
			if tokens[field].text == "}" || tokens[field].text == "]" || tokens[field].text == ")" {
				depth--
			}
		}
		if !found && !unsafe {
			comma := ", "
			if record[1]-record[0] == 2 || tokens[record[1]-2].text == "," {
				comma = " "
			}
			edits = append(
				edits,
				edit{tokens[record[1]-1].start, tokens[record[1]-1].start, comma + "nonMatchStrings: undefined "},
			)
			counts["regex-harness-optional-field"]++
		}
		call = end
	}
	return applyEdits(source, edits)
}

// tokenArguments returns half-open token ranges, with nested delimiters intact.
func tokenArguments(tokens []token, open int) ([][2]int, int, bool) {
	if open >= len(tokens) || tokens[open].text != "(" {
		return nil, 0, false
	}
	stack := []string{")"}
	start := open + 1
	var argumentRanges [][2]int
	for index := start; index < len(tokens); index++ {
		text := tokens[index].text
		if close := matchingClose(text); close != "" {
			stack = append(stack, close)
			continue
		}
		if text == ")" || text == "]" || text == "}" {
			if len(stack) == 0 || stack[len(stack)-1] != text {
				return nil, 0, false
			}
			stack = stack[:len(stack)-1]
			if len(stack) == 0 {
				if index > start {
					argumentRanges = append(argumentRanges, [2]int{start, index})
				}
				return argumentRanges, index, true
			}
		}
		if text == "," && len(stack) == 1 {
			argumentRanges = append(argumentRanges, [2]int{start, index})
			start = index + 1
		}
	}
	return nil, 0, false
}

// adaptRegExpNull rewrites assert.sameValue and notSameValue against null into a checked comparison with true.
//
// Mutates: counts the caller's tally of adaptations, one entry per kind this adapter applied
func adaptRegExpNull(source string, counts map[string]int) string {
	tokens := tokenize(source)
	var edits []edit
	for tokenIndex := 0; tokenIndex+3 < len(tokens); tokenIndex++ {
		if tokens[tokenIndex].text != "assert" ||
			tokens[tokenIndex+1].text != "." ||
			(tokens[tokenIndex+2].text != "sameValue" && tokens[tokenIndex+2].text != "notSameValue") {
			continue
		}
		assertArguments, end, ok := tokenArguments(tokens, tokenIndex+3)
		if !ok || len(assertArguments) < 2 || len(assertArguments) > 3 {
			continue
		}
		null := -1
		for side := 0; side < 2; side++ {
			if assertArguments[side][1]-assertArguments[side][0] == 1 &&
				tokens[assertArguments[side][0]].text == "null" {
				null = side
			}
		}
		if null < 0 {
			continue
		}
		other := assertArguments[1-null]
		if other[0] == other[1] {
			continue
		}
		comparison := " === null"
		if tokens[tokenIndex+2].text == "notSameValue" {
			comparison = " !== null"
		}
		replacement := "assert.sameValue((" +
			source[tokens[other[0]].start:tokens[other[1]-1].end] +
			")" +
			comparison +
			", true"
		if len(assertArguments) == 3 {
			message := assertArguments[2]
			replacement += ", " + source[tokens[message[0]].start:tokens[message[1]-1].end]
		}
		replacement += ")"
		edits = append(edits, edit{tokens[tokenIndex].start, tokens[end].end, replacement})
		counts["regex-null-assert"]++
		tokenIndex = end
	}
	return applyEdits(source, edits)
}

// adaptRegExpExpected folds an expected match array and its index and input writes into one object literal.
//
// Mutates: counts the caller's tally of adaptations, one entry per kind this adapter applied
func adaptRegExpExpected(source string, counts map[string]int) string {
	tokens := tokenize(source)
	var edits []edit
	for declaration := 0; declaration+3 < len(tokens); declaration++ {
		if (tokens[declaration].text != "let" && tokens[declaration].text != "const") ||
			tokens[declaration+2].text != "=" ||
			tokens[declaration+3].text != "[" {
			continue
		}
		name := tokens[declaration+1].text
		end := declaration + 3
		depth := 0
		for ; end < len(tokens); end++ {
			if tokens[end].text == "[" {
				depth++
			}
			if tokens[end].text == "]" {
				depth--
				if depth == 0 {
					break
				}
			}
		}
		// The two writes must immediately follow, with literal RHSs. Evaluation
		// order is then the array first, index second, input third on both sides.
		if end+13 >= len(tokens) || tokens[end+1].text != ";" {
			continue
		}
		indexWrite := end + 2
		inputWrite := end + 8
		if tokens[indexWrite].text != name ||
			tokens[indexWrite+1].text != "." ||
			tokens[indexWrite+2].text != "index" ||
			tokens[indexWrite+3].text != "=" ||
			tokens[indexWrite+4].kind != "num" ||
			tokens[indexWrite+5].text != ";" ||
			tokens[inputWrite].text != name ||
			tokens[inputWrite+1].text != "." ||
			tokens[inputWrite+2].text != "input" ||
			tokens[inputWrite+3].text != "=" ||
			tokens[inputWrite+4].kind != "str" ||
			tokens[inputWrite+5].text != ";" {
			continue
		}
		valid := true
		var reads []edit
		for use := 0; use < len(tokens); use++ {
			if tokens[use].text != name || use == declaration+1 || use == indexWrite || use == inputWrite {
				continue
			}
			if use < inputWrite+6 || use+1 >= len(tokens) {
				valid = false
				break
			}
			if tokens[use+1].text == "." && use+2 < len(tokens) {
				if (tokens[use+2].text == "index" || tokens[use+2].text == "input") &&
					use+3 < len(tokens) &&
					tokens[use+3].text != "=" {
					continue
				}
				if tokens[use+2].text != "length" {
					valid = false
					break
				}
			} else if tokens[use+1].text != "[" {
				valid = false
				break
			}
			reads = append(reads, edit{tokens[use].end, tokens[use].end, ".entries"})
		}
		if !valid {
			continue
		}
		replacement := "{ entries: " +
			source[tokens[declaration+3].start:tokens[end].end] +
			", index: " +
			tokens[indexWrite+4].text +
			", input: " +
			tokens[inputWrite+4].text +
			" }"
		edits = append(edits, edit{tokens[declaration+3].start, tokens[inputWrite+5].end, replacement + ";"})
		edits = append(edits, reads...)
		counts["regex-expected-metadata"]++
		declaration = inputWrite + 5
	}
	return applyEdits(source, edits)
}

// adaptRegExpReads wraps each read of an exec or match result in its checked unwrap.
//
// Mutates: counts the caller's tally of adaptations, one entry per kind this adapter applied
func adaptRegExpReads(source string, counts map[string]int) string {
	parsed := parseBody(source)
	if parsed.failed {
		return source
	}
	// A changed exception constructor could be observed by a catch. Such
	// programs stay unchanged and can be refused by the checker.
	for _, tok := range parsed.toks {
		if tok.text == "try" || tok.text == "catch" {
			return source
		}
	}
	tokens := parsed.toks
	var edits []edit
	for _, reference := range parsed.refs {
		binding := lookup(reference.scope, reference.name)
		if binding == nil ||
			binding.poison ||
			len(binding.assigns) != 0 ||
			binding.init == nil ||
			binding.init.kind != "call" ||
			binding.init.left == nil ||
			binding.init.left.kind != "member" {
			continue
		}
		method := binding.init.left.property
		if method != "exec" && method != "match" {
			continue
		}
		index := reference.at
		if index < 0 || index+1 >= len(tokens) || (tokens[index+1].text != "." && tokens[index+1].text != "[") {
			continue
		}
		if tokens[index+1].text == "." &&
			index+2 < len(tokens) &&
			!strings.Contains("|length|index|input|groups|indices|", "|"+tokens[index+2].text+"|") {
			continue
		}
		checkedRead := "requiredRegexExec"
		if method == "match" {
			checkedRead = "requiredRegexMatch"
		}
		edits = append(edits, edit{tokens[index].start, tokens[index].end, checkedRead + "(" + reference.name + ")"})
		counts["regex-checked-match-read"]++
	}
	return applyEdits(source, edits)
}

func regexpPristine(tokens []token) bool {
	for index, token := range tokens {
		if token.text != "RegExp" {
			continue
		}
		if index > 0 && (strings.Contains("|const|let|var|function|class|.|...|", "|"+tokens[index-1].text+"|") ||
			(strings.Contains("|[|{|:|", "|"+tokens[index-1].text+"|") &&
				(index+1 >= len(tokens) || tokens[index+1].text != "(")) ||
			((tokens[index-1].text == "(" || tokens[index-1].text == ",") &&
				(index+1 >= len(tokens) || tokens[index+1].text != "("))) {
			return false
		}
		if index+1 < len(tokens) {
			switch tokens[index+1].text {
			case "=", "+=", "-=", "*=", "/=", "%=", "**=", "&=", "^=", "|=", "&&=", "||=", "??=", "<<=", ">>=", ">>>=",
				"=>", ".", "[", "++", "--":
				return false
			}
		}
	}
	return true
}
