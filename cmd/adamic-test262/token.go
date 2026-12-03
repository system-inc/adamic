package main

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// token is one lexical token of a test body, as tokenize reads it: a string, template, regular expression,
// number, identifier or punctuator, with its place in the source and whether a line break comes before it.
type token struct {
	kind          string
	text          string
	start         int
	end           int
	newlineBefore bool
}

func tokenize(source string) []token {
	var tokens []token
	lineStart := true
	for index := 0; index < len(source); {
		character := source[index]
		if character == ' ' || character == '\t' || character == '\r' || character == '\n' {
			if character == '\n' {
				lineStart = true
			}
			index++
			continue
		}
		if character == '/' && index+1 < len(source) && source[index+1] == '/' {
			end := strings.IndexByte(source[index:], '\n')
			if end < 0 {
				break
			}
			index += end
			continue
		}
		if character == '/' && index+1 < len(source) && source[index+1] == '*' {
			end := strings.Index(source[index+2:], "*/")
			if end < 0 {
				return nil
			}
			if strings.Contains(source[index:index+2+end+2], "\n") {
				lineStart = true
			}
			index += 2 + end + 2
			continue
		}
		newline := lineStart
		lineStart = false
		if character == '\'' || character == '"' {
			end := endOfString(source, index)
			tokens = append(
				tokens,
				token{kind: "str", text: source[index:end], start: index, end: end, newlineBefore: newline},
			)
			index = end
			continue
		}
		if character == '`' {
			end := endOfTemplate(source, index)
			if end < 0 {
				return nil
			}
			tokens = append(
				tokens,
				token{kind: "tmpl", text: source[index:end], start: index, end: end, newlineBefore: newline},
			)
			index = end
			continue
		}
		if character == '/' && allowsRegex(tokens) {
			end := endOfRegex(source, index)
			if end < 0 {
				return nil
			}
			tokens = append(
				tokens,
				token{kind: "regexp", text: source[index:end], start: index, end: end, newlineBefore: newline},
			)
			index = end
			continue
		}
		if isDigit(character) || (character == '.' && index+1 < len(source) && isDigit(source[index+1])) {
			end := endOfNumber(source, index)
			tokens = append(
				tokens,
				token{kind: "num", text: source[index:end], start: index, end: end, newlineBefore: newline},
			)
			index = end
			continue
		}
		runeValue, size := utf8.DecodeRuneInString(source[index:])
		if isIdentifierStart(runeValue) || (runeValue >= 0x80 && unicode.IsLetter(runeValue)) {
			end := endOfIdent(source, index)
			tokens = append(
				tokens,
				token{kind: "ident", text: source[index:end], start: index, end: end, newlineBefore: newline},
			)
			index = end
			continue
		}
		_ = size
		end := index + 1
		if index+2 < len(source) {
			three := source[index : index+3]
			if three == "===" || three == "!==" || three == ">>>" || three == "..." {
				end = index + 3
			}
		}
		if end == index+1 && index+1 < len(source) {
			two := source[index : index+2]
			switch two {
			case "==", "!=", "<=", ">=", "=>", "++", "--", "&&", "||", "??", "+=", "-=", "*=", "/=",
				"%=", "&=", "|=", "^=", "**", "?.", "<<", ">>":
				end = index + 2
			}
		}
		tokens = append(
			tokens,
			token{kind: "punct", text: source[index:end], start: index, end: end, newlineBefore: newline},
		)
		index = end
	}
	return tokens
}

func allowsRegex(tokens []token) bool {
	if len(tokens) == 0 {
		return true
	}
	previous := tokens[len(tokens)-1]
	switch previous.kind {
	case "num", "str", "regexp", "tmpl":
		return false
	case "ident":
		switch previous.text {
		case "return", "throw", "case", "else", "do", "typeof", "void", "in", "of", "new",
			"delete", "yield", "await", "instanceof", "extends":
			return true
		default:
			return false
		}
	}
	switch previous.text {
	case ")", "]", "}", "++", "--":
		return false
	default:
		return true
	}
}

func endOfRegex(source string, start int) int {
	index := start + 1
	inClass := false
	for index < len(source) {
		character := source[index]
		if character == '\\' && index+1 < len(source) {
			index += 2
			continue
		}
		if character == '[' {
			inClass = true
		} else if character == ']' {
			inClass = false
		} else if character == '/' && !inClass {
			index++
			for index < len(source) && isIdentByte(source[index]) {
				index++
			}
			return index
		} else if character == '\n' {
			return -1
		}
		index++
	}
	return -1
}

func endOfTemplate(source string, start int) int {
	index := start + 1
	for index < len(source) {
		if source[index] == '\\' && index+1 < len(source) {
			index += 2
			continue
		}
		if source[index] == '`' {
			return index + 1
		}
		if source[index] == '$' && index+1 < len(source) && source[index+1] == '{' {
			_, next, ok := expressionInside(source, index+2, 1)
			if !ok {
				return -1
			}
			index = next
			continue
		}
		index++
	}
	return -1
}

func endOfNumber(source string, start int) int {
	index := start
	if source[index] == '0' && index+1 < len(source) {
		switch source[index+1] {
		case 'x', 'X', 'b', 'B', 'o', 'O':
			index += 2
			for index < len(source) && (isHex(source[index]) || source[index] == '_') {
				index++
			}
			return index
		}
	}
	sawDigit := false
	for index < len(source) && (isDigit(source[index]) || source[index] == '_') {
		if isDigit(source[index]) {
			sawDigit = true
		}
		index++
	}
	if index < len(source) && source[index] == '.' {
		index++
		for index < len(source) && (isDigit(source[index]) || source[index] == '_') {
			if isDigit(source[index]) {
				sawDigit = true
			}
			index++
		}
	}
	if !sawDigit {
		return index
	}
	if index < len(source) && (source[index] == 'e' || source[index] == 'E') {
		next := index + 1
		if next < len(source) && (source[next] == '+' || source[next] == '-') {
			next++
		}
		if next < len(source) && isDigit(source[next]) {
			index = next + 1
			for index < len(source) && isDigit(source[index]) {
				index++
			}
		}
	}
	if index < len(source) && (source[index] == 'n') {
		index++
	}
	return index
}

func endOfIdent(source string, start int) int {
	index := start
	for index < len(source) {
		runeValue, size := utf8.DecodeRuneInString(source[index:])
		if runeValue < 0x80 && !isIdentifierPart(runeValue) {
			break
		}
		if runeValue >= 0x80 &&
			!unicode.IsLetter(runeValue) &&
			!unicode.IsDigit(runeValue) &&
			runeValue != '_' &&
			runeValue != '$' {
			break
		}
		index += size
	}
	return index
}

func isDigit(character byte) bool { return character >= '0' && character <= '9' }
func isHex(character byte) bool {
	return isDigit(character) || (character >= 'a' && character <= 'f') || (character >= 'A' && character <= 'F')
}
func isIdentByte(character byte) bool { return isIdentifierPart(rune(character)) }
