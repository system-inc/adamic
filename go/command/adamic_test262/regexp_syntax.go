package main

import (
	"errors"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/scanner"
	regex "github.com/system-inc/adamic/go/internal/regexp"
)

// Constructor identity is provable here without a general prototype model:
// literal strings cannot throw during argument evaluation, and the pristine
// intrinsic is the only operation in the callback. Its syntax failures are
// intrinsic SyntaxErrors. All other callbacks retain the harness refusal.
func adaptRegExpSyntaxAssertions(source string) adapted {
	counts := map[string]int{}
	tokens := tokenize(source)
	if !regexpPristine(tokens) {
		return adapted{Source: source, Counts: counts}
	}
	for index, token := range tokens {
		if token.text == "assertRegExpSyntaxError" ||
			token.text == "globalThis" ||
			token.text == "Object" ||
			token.text == "Reflect" ||
			token.text == "eval" ||
			token.text == "Function" {
			return adapted{Source: source, Counts: counts}
		}
		if token.text == "SyntaxError" &&
			(index < 4 ||
				tokens[index-1].text != "(" ||
				tokens[index-2].text != "throws" ||
				tokens[index-3].text != "." ||
				tokens[index-4].text != "assert") {
			return adapted{Source: source, Counts: counts}
		}
		if token.text == "RegExp" && (index+1 >= len(tokens) || tokens[index+1].text != "(") {
			return adapted{Source: source, Counts: counts}
		}
		if token.text == "assert" &&
			(index+3 >= len(tokens) || tokens[index+1].text != "." || tokens[index+3].text != "(") {
			return adapted{Source: source, Counts: counts}
		}
	}
	var edits []edit
	for index := 0; index+3 < len(tokens); index++ {
		if tokens[index].text != "assert" || tokens[index+1].text != "." || tokens[index+2].text != "throws" {
			continue
		}
		callArguments, end, ok := tokenArguments(tokens, index+3)
		if !ok ||
			len(callArguments) < 2 ||
			len(callArguments) > 3 ||
			callArguments[0][1]-callArguments[0][0] != 1 ||
			tokens[callArguments[0][0]].text != "SyntaxError" {
			continue
		}
		bodyStart, bodyEnd := callArguments[1][0], callArguments[1][1]
		if bodyEnd-bodyStart >= 5 &&
			tokens[bodyStart].text == "function" &&
			tokens[bodyStart+1].text == "(" &&
			tokens[bodyStart+2].text == ")" &&
			tokens[bodyStart+3].text == "{" &&
			tokens[bodyEnd-1].text == "}" {
			bodyStart += 4
			bodyEnd--
		} else if bodyEnd-bodyStart >= 4 &&
			tokens[bodyStart].text == "(" &&
			tokens[bodyStart+1].text == ")" &&
			tokens[bodyStart+2].text == "=>" {
			bodyStart += 3
			if tokens[bodyStart].text == "{" && tokens[bodyEnd-1].text == "}" {
				bodyStart++
				bodyEnd--
			}
		} else {
			continue
		}
		if bodyStart < bodyEnd && tokens[bodyEnd-1].text == ";" {
			bodyEnd--
		}
		// A sole local declaration cannot be observed when construction throws.
		if bodyEnd-bodyStart >= 3 &&
			(tokens[bodyStart].text == "let" || tokens[bodyStart].text == "const" || tokens[bodyStart].text == "var") &&
			tokens[bodyStart+1].kind == "ident" &&
			tokens[bodyStart+2].text == "=" {
			bodyStart += 3
		}
		if bodyStart < bodyEnd && tokens[bodyStart].text == "return" {
			bodyStart++
		}
		if bodyStart < bodyEnd && tokens[bodyStart].text == "new" {
			bodyStart++
		}
		if bodyStart >= bodyEnd || tokens[bodyStart].text != "RegExp" {
			continue
		}
		values, close, ok := tokenArguments(tokens, bodyStart+1)
		if !ok || close != bodyEnd-1 || len(values) < 1 || len(values) > 2 {
			continue
		}
		literal := func(argumentRange [2]int) (string, bool) {
			if argumentRange[1]-argumentRange[0] != 1 || tokens[argumentRange[0]].kind != "str" {
				return "", false
			}
			stringScanner := scanner.NewScanner()
			stringScanner.SetText(tokens[argumentRange[0]].text)
			if stringScanner.Scan() != ast.KindStringLiteral {
				return "", false
			}
			text := stringScanner.TokenValue()
			return text, stringScanner.Scan() == ast.KindEndOfFile
		}
		pattern, ok := literal(values[0])
		if !ok {
			continue
		}
		flags := ""
		if len(values) == 2 {
			flags, ok = literal(values[1])
			if !ok {
				continue
			}
		}
		_, compileError := regex.Compile(pattern, flags)
		var syntax *regex.SyntaxError
		if !errors.As(compileError, &syntax) {
			continue
		}
		replacement := "assertRegExpSyntaxError(" + tokens[values[0][0]].text + ", "
		if len(values) == 2 {
			replacement += tokens[values[1][0]].text
		} else {
			replacement += `""`
		}
		if len(callArguments) == 3 {
			if _, ok = literal(callArguments[2]); !ok {
				continue
			}
			replacement += ", " + tokens[callArguments[2][0]].text
		}
		replacement += ")"
		edits = append(edits, edit{tokens[index].start, tokens[end].end, replacement})
		counts["regex-intrinsic-syntax-assertion"]++
		index = end
	}
	return adapted{Source: applyEdits(source, edits), Counts: counts}
}

const regexpSyntaxPrelude = `
function assertRegExpSyntaxError(pattern: string, flags: string, message?: string): void {
 let threw = false;
 try { new RegExp(pattern, flags); }
 catch (caught) {
  threw = true;
  if (!(caught instanceof Error)) { throw new Error("RegExp threw a non-Error"); }
  if (caught.name !== "SyntaxError") { throw new Error("RegExp threw " + caught.name); }
 }
 if (!threw) { throw new Error(message ?? "RegExp did not throw SyntaxError"); }
}
`
