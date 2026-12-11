package main

import (
	"encoding/json"
	"errors"
	"unicode/utf8"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/scanner"
	regex "github.com/system-inc/adamic/go/internal/regexp"
)

func regexpStringToken(token token) (string, bool) {
	if token.kind != "str" {
		return "", false
	}
	stringScanner := scanner.NewScanner()
	stringScanner.SetText(token.text)
	if stringScanner.Scan() != ast.KindStringLiteral {
		return "", false
	}
	value := stringScanner.TokenValue()
	return value, stringScanner.Scan() == ast.KindEndOfFile && utf8.ValidString(value)
}

// Only literal arguments and fresh intrinsic RegExp constructions are pure.
// This proof is also used to remove diagnostic operations after a constructor
// whose exact Go reference result is an ECMAScript SyntaxError.
func regexpPureConstructor(tokens []token, start, end, depth int) (string, string, int, bool) {
	if depth > 16 {
		return "", "", 0, false
	}
	callee := start
	if callee < end && tokens[callee].text == "new" {
		callee++
	}
	if callee >= end || tokens[callee].text != "RegExp" {
		return "", "", 0, false
	}
	constructorArguments, close, ok := tokenArguments(tokens, callee+1)
	if !ok || close >= end || len(constructorArguments) > 2 {
		return "", "", 0, false
	}
	pattern, flags := "", ""
	if len(constructorArguments) > 0 {
		patternArgument := constructorArguments[0]
		if patternArgument[1]-patternArgument[0] == 1 && tokens[patternArgument[0]].text == "undefined" {
		} else if patternArgument[1]-patternArgument[0] == 1 {
			pattern, ok = regexpStringToken(tokens[patternArgument[0]])
			if !ok {
				return "", "", 0, false
			}
		} else {
			var inner int
			pattern, flags, inner, ok = regexpPureConstructor(tokens, patternArgument[0], patternArgument[1], depth+1)
			if !ok || inner != patternArgument[1]-1 {
				return "", "", 0, false
			}
			program, compileError := regex.Compile(pattern, flags)
			if compileError != nil {
				return "", "", 0, false
			}
			if _, nativeDeclarationsError := program.NativeDeclarations("pure"); nativeDeclarationsError != nil {
				return "", "", 0, false
			}
		}
	}
	if len(constructorArguments) > 1 {
		flagsArgument := constructorArguments[1]
		if flagsArgument[1]-flagsArgument[0] != 1 {
			return "", "", 0, false
		}
		if tokens[flagsArgument[0]].text != "undefined" {
			flags, ok = regexpStringToken(tokens[flagsArgument[0]])
			if !ok {
				return "", "", 0, false
			}
		}
	}
	return pattern, flags, close, true
}

// Sputnik's legacy tests build a failure diagnostic after the invalid
// constructor. Once the intrinsic constructor is proven to throw, neither
// RegExp-to-string coercion nor exec in that diagnostic can execute. Normalize
// this exact complete test to the equivalent upstream assert.throws form;
// untouched Node still executes the original diagnostic and constructor check.
func adaptRegExpConstructorErrors(source string) adapted {
	counts := map[string]int{}
	unchanged := adapted{Source: source, Counts: counts}
	tokens := tokenize(source)
	if !regexpPristine(tokens) || len(tokens) < 22 {
		return unchanged
	}
	prefix := []string{"try", "{", "throw", "new", "Test262Error", "("}
	for index, text := range prefix {
		if tokens[index].text != text {
			return unchanged
		}
	}
	payload, throwClose, ok := tokenArguments(tokens, 5)
	if !ok || len(payload) != 1 {
		return unchanged
	}
	payloadStart, payloadEnd := payload[0][0], payload[0][1]
	if payloadEnd-payloadStart < 3 || tokens[payloadStart].kind != "str" || tokens[payloadStart+1].text != "+" {
		return unchanged
	}
	payloadStart += 2
	for payloadStart < payloadEnd && tokens[payloadStart].text == "(" {
		wrapped, close, ok := tokenArguments(tokens, payloadStart)
		if !ok || close != payloadEnd-1 || len(wrapped) != 1 {
			break
		}
		payloadStart++
		payloadEnd--
	}
	pattern, flags, close, ok := regexpPureConstructor(tokens, payloadStart, payloadEnd, 0)
	if !ok {
		return unchanged
	}
	next := close + 1
	if next < payloadEnd {
		if next+2 >= payloadEnd || tokens[next].text != "." || tokens[next+1].text != "exec" {
			return unchanged
		}
		execArguments, end, ok := tokenArguments(tokens, next+2)
		if !ok || len(execArguments) != 1 || end != payloadEnd-1 || execArguments[0][1]-execArguments[0][0] != 1 {
			return unchanged
		}
		if _, ok = regexpStringToken(tokens[execArguments[0][0]]); !ok {
			return unchanged
		}
		next = end + 1
	}
	if next != payloadEnd {
		return unchanged
	}
	var syntax *regex.SyntaxError
	if _, compileError := regex.Compile(pattern, flags); !errors.As(compileError, &syntax) {
		return unchanged
	}
	at := throwClose + 1
	if at < len(tokens) && tokens[at].text == ";" {
		at++
	}
	if at+7 >= len(tokens) ||
		tokens[at].text != "}" ||
		tokens[at+1].text != "catch" ||
		tokens[at+2].text != "(" ||
		tokens[at+3].kind != "ident" ||
		tokens[at+4].text != ")" ||
		tokens[at+5].text != "{" ||
		tokens[at+6].text != "assert" ||
		tokens[at+7].text != "." {
		return unchanged
	}
	name := tokens[at+3].text
	at += 8
	if at+1 >= len(tokens) || tokens[at].text != "sameValue" {
		return unchanged
	}
	sameValueArguments, end, ok := tokenArguments(tokens, at+1)
	if !ok || len(sameValueArguments) != 3 {
		return unchanged
	}
	first := sameValueArguments[0]
	if first[1]-first[0] != 3 ||
		tokens[first[0]].text != name ||
		tokens[first[0]+1].text != "instanceof" ||
		tokens[first[0]+2].text != "SyntaxError" {
		return unchanged
	}
	if sameValueArguments[1][1]-sameValueArguments[1][0] != 1 ||
		tokens[sameValueArguments[1][0]].text != "true" ||
		sameValueArguments[2][1]-sameValueArguments[2][0] != 1 ||
		tokens[sameValueArguments[2][0]].kind != "str" {
		return unchanged
	}
	end++
	if end < len(tokens) && tokens[end].text == ";" {
		end++
	}
	if end != len(tokens)-1 || tokens[end].text != "}" {
		return unchanged
	}
	// A JSON string is a JavaScript string literal, so the proven pattern and flags are written back exactly.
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
	counts["regex-unreachable-constructor-diagnostic"] = 1
	return adapted{Source: "assert.throws(SyntaxError, function() { new RegExp(" +
		string(patternLiteral) +
		", " +
		string(flagsLiteral) +
		"); }, " +
		tokens[sameValueArguments[2][0]].text +
		");", Counts: counts}
}
