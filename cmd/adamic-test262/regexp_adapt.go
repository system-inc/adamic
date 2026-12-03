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
		if patternEncodeError != nil {
			// Invariant: a string always encodes as JSON, invalid UTF-8 included, which becomes U+FFFD.
			panic(patternEncodeError)
		}
		flagsLiteral, flagsEncodeError := json.Marshal(flags)
		if flagsEncodeError != nil {
			// Invariant: a string always encodes as JSON, invalid UTF-8 included, which becomes U+FFFD.
			panic(flagsEncodeError)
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
	adapters := []struct {
		kind  string
		adapt func(string) (string, int)
	}{
		{"regex-null-assert", adaptRegExpNull},
		{"regex-expected-metadata", adaptRegExpExpected},
		{"regex-checked-match-read", adaptRegExpReads},
		{"regex-checked-code-point", adaptRegExpCodePoint},
		{"regex-string-collector", adaptRegExpStringCollector},
		{"regex-harness-optional-field", adaptRegExpHarnessRecord},
	}
	counts := map[string]int{}
	rewritten := source
	for _, adapter := range adapters {
		var applied int
		rewritten, applied = adapter.adapt(rewritten)
		if applied > 0 {
			counts[adapter.kind] = applied
		}
	}
	return adapted{Source: rewritten, Counts: counts}
}

// Empty diagnostic collectors are otherwise typed never[] at their declaration.
// Prove all uses are string-producing pushes or length/join reads; no alias or
// reassignment is accepted. The annotation changes no evaluation or assertion.
//
// It returns the rewritten source and how many rewrites it made.
func adaptRegExpStringCollector(source string) (string, int) {
	tokens := tokenize(source)
	var edits []edit
	applied := 0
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
			applied++
		}
	}
	return applyEdits(source, edits), applied
}

// Generated character-class tests format a code point from the nonempty string
// yielded by for-of. Retain an explicit runtime check, without a type assertion.
//
// It returns the rewritten source and how many rewrites it made.
func adaptRegExpCodePoint(source string) (string, int) {
	tokens := tokenize(source)
	for _, token := range tokens {
		if token.text == "try" || token.text == "catch" {
			return source, 0
		}
	}
	var edits []edit
	applied := 0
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
		applied++
		index += 5
	}
	return applyEdits(source, edits), applied
}

// The upstream helper reads this optional field only. A fresh literal can
// supply its absent value explicitly without exposing a changed object shape.
//
// It returns the rewritten source and how many rewrites it made.
func adaptRegExpHarnessRecord(source string) (string, int) {
	tokens := tokenize(source)
	var edits []edit
	applied := 0
	for index := 1; index < len(tokens); index++ {
		if (tokens[index].text == "testPropertyOfStrings" || tokens[index].text == "testExtendedCharacterClass") &&
			(tokens[index-1].text == "function" ||
				tokens[index-1].text == "const" ||
				tokens[index-1].text == "let" ||
				tokens[index-1].text == "var" ||
				(index+1 < len(tokens) && tokens[index+1].text == "=")) {
			return source, 0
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
			applied++
		}
		call = end
	}
	return applyEdits(source, edits), applied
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
// It returns the rewritten source and how many rewrites it made.
func adaptRegExpNull(source string) (string, int) {
	tokens := tokenize(source)
	var edits []edit
	applied := 0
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
		applied++
		tokenIndex = end
	}
	return applyEdits(source, edits), applied
}

// adaptRegExpExpected folds an expected match array and its index and input writes into one object literal.
//
// It returns the rewritten source and how many rewrites it made.
func adaptRegExpExpected(source string) (string, int) {
	tokens := tokenize(source)
	var edits []edit
	applied := 0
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
		applied++
		declaration = inputWrite + 5
	}
	return applyEdits(source, edits), applied
}

// adaptRegExpReads wraps each read of an exec or match result in its checked unwrap.
//
// It returns the rewritten source and how many rewrites it made.
func adaptRegExpReads(source string) (string, int) {
	parsed := parseBody(source)
	if parsed.failed {
		return source, 0
	}
	// A changed exception constructor could be observed by a catch. Such
	// programs stay unchanged and can be refused by the checker.
	for _, tok := range parsed.toks {
		if tok.text == "try" || tok.text == "catch" {
			return source, 0
		}
	}
	tokens := parsed.toks
	var edits []edit
	applied := 0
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
		applied++
	}
	return applyEdits(source, edits), applied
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
