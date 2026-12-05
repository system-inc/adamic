package naming

import "strings"

// The prefix is a framework namespace, removed only before an uppercase word.
// NS: Foundation and AppKit legacy NeXT namespace; UI: UIKit; CG: CoreGraphics;
// CF: CoreFoundation; CA: QuartzCore Core Animation; AV: AVFoundation.
// No other prefixes are inferred: adding one needs a documented namespace.
var prefixes = []string{"NS", "UI", "CG", "CF", "CA", "AV"}

func dropPrefix(text string) string {
	for _, prefix := range prefixes {
		if strings.HasPrefix(text, prefix) && len(text) > len(prefix) && upper(text[len(prefix)]) {
			return text[len(prefix):]
		}
	}
	return text
}

// Full-word expansions intentionally do not contain max, min, or index.
var expansions = map[string]string{
	"rect": "Rectangle",  // Apple's geometric abbreviation means rectangle.
	"id":   "Identifier", // Identifier suffixes name identity, not a new acronym.
}

func upper(character byte) bool { return character >= 'A' && character <= 'Z' }
func lower(character byte) bool { return character >= 'a' && character <= 'z' }
func digit(character byte) bool { return character >= '0' && character <= '9' }

// words ports camel_case::WordIterator::computeNextPosition from
// swift/lib/Basic/StringExtras.cpp at f79ab15f11ffea6cad859da22b17da6cd9252167
// (`swift-6.0-RELEASE`). Changed to return Go slices instead of LLVM iterators.
// Copyright (c) 2014 - 2017 Apple Inc. and the Swift project authors.
// `Apache-2.0 WITH Swift-exception`; see THIRD_PARTY_NOTICES.md.
func words(text string) []string {
	var result []string
	for start := 0; start < len(text); {
		index := start
		if text[index] == '_' {
			result = append(result, "_")
			start++
			continue
		}
		for index < len(text) && upper(text[index]) {
			index++
		}
		if index-start > 1 {
			end := index
			for end < len(text) && lower(text[end]) {
				end++
			}
			suffix := text[index:end]
			if index == len(text) ||
				((suffix == "s" || suffix == "es" || suffix == "ies") && text[index-1:end] != "Is") {
				index = end
			} else if lower(text[index]) {
				index--
			}
		} else {
			for index < len(text) && !upper(text[index]) && text[index] != '_' {
				index++
			}
		}
		result = append(result, text[start:index])
		start = index
	}
	return result
}

// Adamic recognizes adjacent initialisms within an uppercase run. Swift's word
// iterator deliberately treats `HTTPURL` as one word; splitting it is rule 3.
var acronyms = []string{
	"HTTPS",
	"HTTP",
	"JSON",
	"UTF",
	"URL",
	"XML",
	"UUID",
	"ASCII",
	"PDF",
	"PNG",
	"JPEG",
	"TIFF",
	"HTML",
	"CPU",
	"GPU",
	"TCP",
	"IP",
	"DNS",
	"ID",
	"RGBA",
	"RGB",
	"API",
	"OS",
}

func adamicWords(text string) []string {
	var out []string
	for _, word := range words(text) {
		if word == "_" {
			continue
		}
		for len(word) > 0 {
			found := false
			for _, acronym := range acronyms {
				if strings.HasPrefix(word, acronym) {
					out = append(out, acronym)
					word = word[len(acronym):]
					found = true
					break
				}
			}
			if !found {
				out = append(out, word)
				break
			}
		}
	}
	return out
}
func normalize(text string, pascal bool) string {
	ws := adamicWords(dropPrefix(text))
	for index, word := range ws {
		word = strings.ToLower(word)
		if full, ok := expansions[word]; ok && (word != "id" || index == len(ws)-1) {
			word = strings.ToLower(full)
		}
		if index > 0 || pascal {
			word = strings.ToUpper(word[:1]) + word[1:]
		}
		ws[index] = word
	}
	return strings.Join(ws, "")
}
func kebab(text string) string {
	ws := adamicWords(text)
	for index, word := range ws {
		ws[index] = strings.ToLower(word)
	}
	return strings.Join(ws, "-")
}

// Swift lowercases only initial acronym words, preserving later URL spelling.
func swiftLower(text string) string {
	ws := words(text)
	if len(ws) == 0 {
		return text
	}
	return strings.ToLower(ws[0]) + strings.Join(ws[1:], "")
}
