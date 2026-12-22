package native

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

// The normalization sweep: native normalize against Node's, in all four forms, byte for byte as
// WTF-8, over every code point on its own and in four places composition looks at its neighbours
// (between a starter and a mark, before marks out of canonical order, after a Hangul leading
// consonant, after a Hangul syllable), and over every short string of the characters that decide
// composition. The harness and the oracle are case_test.go's, asking normalize instead.

const normalizeHarness = `#include "adamic.h"

#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

static void put_hex(const adamic_string *string) {
	static const char digits[] = "0123456789abcdef";
	for (size_t index = 0; index < string->length; index++) {
		unsigned char byte = (unsigned char)string->bytes[index];
		putchar(digits[byte >> 4]);
		putchar(digits[byte & 15]);
	}
}

// encode writes a code point as WTF-8: a surrogate as its three bytes, as the runtime stores one.
static size_t encode(uint32_t point, char *out) {
	if (point < 0x80) {
		out[0] = (char)point;
		return 1;
	}
	if (point < 0x800) {
		out[0] = (char)(0xc0 | (point >> 6));
		out[1] = (char)(0x80 | (point & 0x3f));
		return 2;
	}
	if (point < 0x10000) {
		out[0] = (char)(0xe0 | (point >> 12));
		out[1] = (char)(0x80 | ((point >> 6) & 0x3f));
		out[2] = (char)(0x80 | (point & 0x3f));
		return 3;
	}
	out[0] = (char)(0xf0 | (point >> 18));
	out[1] = (char)(0x80 | ((point >> 12) & 0x3f));
	out[2] = (char)(0x80 | ((point >> 6) & 0x3f));
	out[3] = (char)(0x80 | (point & 0x3f));
	return 4;
}

// text is the string of these code points, made the way the runtime makes strings: a lone high
// surrogate met by a lone low one becomes the pair's character, as in JavaScript.
static adamic_string *text(const uint32_t *points, size_t count) {
	adamic_string *parts[8];
	char bytes[8][4];
	adamic_string pieces[8];
	for (size_t index = 0; index < count; index++) {
		size_t size = encode(points[index], bytes[index]);
		adamic_string piece = {{0, adamic_kind_string, 0}, size, bytes[index], 0, NULL, NULL, 0};
		pieces[index] = piece;
		parts[index] = &pieces[index];
	}
	return adamic_string_concat(count, parts);
}

static adamic_string forms[4] = {ADAMIC_STRING("NFC"), ADAMIC_STRING("NFD"), ADAMIC_STRING("NFKC"), ADAMIC_STRING("NFKD")};

static void answer(const uint32_t *points, size_t count) {
	adamic_string *string = text(points, count);
	for (size_t form = 0; form < 4; form++) {
		adamic_string *normalized = adamic_string_normalize(string, &forms[form]);
		putchar(' ');
		put_hex(normalized);
		adamic_release(normalized);
	}
	adamic_release(string);
}

static const uint32_t alphabet[] = {ALPHABET};
#define LETTERS (sizeof alphabet / sizeof alphabet[0])

int main(int count, char **arguments) {
	static char buffer[1 << 20];
	setvbuf(stdout, buffer, _IOFBF, sizeof buffer);
	if (count >= 2 && strcmp(arguments[1], "points") == 0) {
		uint32_t first = count == 4 ? (uint32_t)strtoul(arguments[2], NULL, 10) : 0;
		uint32_t last = count == 4 ? (uint32_t)strtoul(arguments[3], NULL, 10) : 0x110000;
		for (uint32_t point = first; point < last; point++) {
			printf("%x", point);
			answer((uint32_t[]){point}, 1);
			answer((uint32_t[]){'a', point, 0x301}, 3);
			answer((uint32_t[]){point, 0x301, 0x323}, 3);
			answer((uint32_t[]){0x1100, point}, 2);
			answer((uint32_t[]){0xac00, point}, 2);
			putchar('\n');
		}
		return 0;
	}
	// Every string of one to four letters of the alphabet, or those numbered first up to last in that order.
	size_t first = count == 4 ? (size_t)strtoull(arguments[2], NULL, 10) : 0;
	size_t last = count == 4 ? (size_t)strtoull(arguments[3], NULL, 10) : SIZE_MAX;
	size_t ordinal = 0;
	for (size_t length = 1; length <= 4; length++) {
		size_t total = 1;
		for (size_t index = 0; index < length; index++) {
			total *= LETTERS;
		}
		for (size_t number = 0; number < total; number++, ordinal++) {
			if (ordinal < first || ordinal >= last) {
				continue;
			}
			uint32_t points[4];
			size_t rest = number;
			for (size_t index = length; index-- > 0;) {
				points[index] = alphabet[rest % LETTERS];
				rest /= LETTERS;
			}
			adamic_string *string = text(points, length);
			put_hex(string);
			adamic_release(string);
			answer(points, length);
			putchar('\n');
		}
	}
	return 0;
}
`

const normalizeOracle = `const hex = [];
for (let byte = 0; byte < 256; byte++) {
	hex.push(byte.toString(16).padStart(2, '0'));
}
// wtf8 is a string's UTF-16 as WTF-8 bytes in hexadecimal: pairs joined, lone surrogates as themselves.
function wtf8(string) {
	let out = '';
	for (let index = 0; index < string.length; index++) {
		let unit = string.charCodeAt(index);
		if (unit >= 0xd800 && unit <= 0xdbff && index + 1 < string.length) {
			const low = string.charCodeAt(index + 1);
			if (low >= 0xdc00 && low <= 0xdfff) {
				unit = 0x10000 + ((unit - 0xd800) << 10) + (low - 0xdc00);
				index++;
			}
		}
		if (unit < 0x80) {
			out += hex[unit];
		} else if (unit < 0x800) {
			out += hex[0xc0 | (unit >> 6)] + hex[0x80 | (unit & 63)];
		} else if (unit < 0x10000) {
			out += hex[0xe0 | (unit >> 12)] + hex[0x80 | ((unit >> 6) & 63)] + hex[0x80 | (unit & 63)];
		} else {
			out += hex[0xf0 | (unit >> 18)] + hex[0x80 | ((unit >> 12) & 63)] + hex[0x80 | ((unit >> 6) & 63)] + hex[0x80 | (unit & 63)];
		}
	}
	return out;
}
const character = (point) => (point >= 0xd800 && point <= 0xdfff ? String.fromCharCode(point) : String.fromCodePoint(point));
const answer = (points) => {
	const string = points.map(character).join('');
	return ' ' + ['NFC', 'NFD', 'NFKC', 'NFKD'].map((form) => wtf8(string.normalize(form))).join(' ');
};
const alphabet = [ALPHABET];
let chunk = '';
const flush = () => {
	process.stdout.write(chunk);
	chunk = '';
};
if (process.argv[1] === 'points') {
	const first = process.argv.length === 4 ? Number(process.argv[2]) : 0;
	const last = process.argv.length === 4 ? Number(process.argv[3]) : 0x110000;
	for (let point = first; point < last; point++) {
		chunk += point.toString(16) + answer([point]) + answer([0x61, point, 0x301]) + answer([point, 0x301, 0x323]) +
			answer([0x1100, point]) + answer([0xac00, point]) + '\n';
		if (chunk.length > 1 << 20) {
			flush();
		}
	}
} else {
	const first = process.argv.length === 4 ? Number(process.argv[2]) : 0;
	const last = process.argv.length === 4 ? Number(process.argv[3]) : Infinity;
	let ordinal = 0;
	for (let length = 1; length <= 4; length++) {
		const total = alphabet.length ** length;
		for (let number = 0; number < total; number++, ordinal++) {
			if (ordinal < first || ordinal >= last) {
				continue;
			}
			const points = [];
			let rest = number;
			for (let index = 0; index < length; index++) {
				points.unshift(alphabet[rest % alphabet.length]);
				rest = Math.floor(rest / alphabet.length);
			}
			chunk += wtf8(points.map(character).join('')) + answer(points) + '\n';
			if (chunk.length > 1 << 20) {
				flush();
			}
		}
	}
}
flush();
`

// normalizeAlphabet is starters that compose with marks (a, A), marks of four classes (U+0300 and
// U+0301 and U+0302 at 230, U+0323 at 220, U+0338 at 1, U+0345 at 240), Hangul's leading consonant,
// vowel and trailing consonant and two syllables, two Bengali starters that compose with each other,
// a singleton (Å as the Angstrom sign), decompositions that start with a non-starter (U+0344,
// U+0F73), a composition exclusion beyond the BMP (U+1D15E), compatibility characters (ﬁ, ẛ), and
// both halves of a lone surrogate, which meet as a pair.
var normalizeAlphabet = []string{
	"0x61", "0x41",
	"0x300", "0x301", "0x302", "0x323", "0x338", "0x345",
	"0x1100", "0x1161", "0x11a8", "0xac00", "0xac01",
	"0x9c7", "0x9be",
	"0x212b", "0x344", "0xf73", "0x1d15e",
	"0xfb01", "0x1e9b",
	"0xd800", "0xdc00", "0xc5",
}

// normalizeHarnessBinary is the harness every test of the sweep runs, Build's sanitized binary of
// normalizeHarness over the alphabet, a product built ahead by TestProduct_NormalizationProbe, and the
// oracle that enumerates the same strings. Every test used to build it into a cache keyed by the test
// binary's hash, which no product declares, so a runner that reads products never found it.
func normalizeHarnessBinary(test *testing.T) (binary, oracle string) {
	test.Helper()
	alphabet := strings.Join(normalizeAlphabet, ", ")
	source := strings.Replace(normalizeHarness, "ALPHABET", alphabet, 1)
	options := native_runtime.Options{Sanitize: true}
	// Build reads ADAMIC_NATIVE_SPLIT, and the harness's own #defines choose the runtime's features, so
	// the source's bytes key it beside the flags.
	// Reads: go/compiler/native/*
	// Reads: go/compiler/native_runtime/*
	// The compiler's folders are named whole: the build runs native's code and what it imports.
	directory := build_cache.Product(test, build_cache.Inputs{
		Name: "normalization-probe",
		Files: []string{
			"go/compiler",
			"go/internal",
		},
		Flags: append(
			native_runtime.Flags(options),
			fmt.Sprintf("source=%x", sha256.Sum256([]byte(source))),
			"ADAMIC_NATIVE_SPLIT="+os.Getenv("ADAMIC_NATIVE_SPLIT"),
		),
		Toolchain: []string{build_cache.CompilerReport("clang")},
	}, func(directory string) error {
		return Build(source, filepath.Join(directory, "harness"), options)
	})
	return filepath.Join(directory, "harness"), strings.Replace(normalizeOracle, "ALPHABET", alphabet, 1)
}

// TestProduct_NormalizationProbe builds the harness every normalize sweep runs, so the tree build
// builds it ahead.
func TestProduct_NormalizationProbe(test *testing.T) {
	test.Parallel()
	normalizeHarnessBinary(test)
}

func runNormalizeUnit(test *testing.T, index int) {
	test.Helper()
	pieces := unitRanges(0x110000, normalizePointUnitSize)
	if index >= len(pieces) {
		test.Fatalf("no code point unit %d", index)
	}
	binary, oracle := normalizeHarnessBinary(test)
	// The unit's clock starts after the fetch, as a product's build is its own unit's.
	defer logUnitElapsed(test)()
	piece := pieces[index]
	first, last := strconv.Itoa(piece.first), strconv.Itoa(piece.last)
	compareStreams(
		test,
		piece.last-piece.first,
		[]string{binary, "points", first, last},
		[]string{"node", "--eval", oracle, "points", first, last},
	)
}

func TestNormalizeMatchesNodePoints00(test *testing.T) {
	test.Parallel()
	runNormalizeUnit(test, 0)
}

func TestNormalizeMatchesNodePoints01(test *testing.T) {
	test.Parallel()
	runNormalizeUnit(test, 1)
}

func TestNormalizeMatchesNodePoints02(test *testing.T) {
	test.Parallel()
	runNormalizeUnit(test, 2)
}

func TestNormalizeMatchesNodePoints03(test *testing.T) {
	test.Parallel()
	runNormalizeUnit(test, 3)
}

func TestNormalizeMatchesNodePoints04(test *testing.T) {
	test.Parallel()
	runNormalizeUnit(test, 4)
}

func TestNormalizeMatchesNodePoints05(test *testing.T) {
	test.Parallel()
	runNormalizeUnit(test, 5)
}

func TestNormalizeMatchesNodePoints06(test *testing.T) {
	test.Parallel()
	runNormalizeUnit(test, 6)
}

func TestNormalizeMatchesNodePoints07(test *testing.T) {
	test.Parallel()
	runNormalizeUnit(test, 7)
}

func TestNormalizeMatchesNodePoints08(test *testing.T) {
	test.Parallel()
	runNormalizeUnit(test, 8)
}

func TestNormalizeMatchesNodePoints09(test *testing.T) {
	test.Parallel()
	runNormalizeUnit(test, 9)
}

func TestNormalizeMatchesNodePoints10(test *testing.T) {
	test.Parallel()
	runNormalizeUnit(test, 10)
}

func TestNormalizeMatchesNodePoints11(test *testing.T) {
	test.Parallel()
	runNormalizeUnit(test, 11)
}

func TestNormalizeMatchesNodePoints12(test *testing.T) {
	test.Parallel()
	runNormalizeUnit(test, 12)
}

func TestNormalizeMatchesNodePoints13(test *testing.T) {
	test.Parallel()
	runNormalizeUnit(test, 13)
}

func TestNormalizeMatchesNodePoints14(test *testing.T) {
	test.Parallel()
	runNormalizeUnit(test, 14)
}

func TestNormalizeMatchesNodePoints15(test *testing.T) {
	test.Parallel()
	runNormalizeUnit(test, 15)
}

func TestNormalizeMatchesNodePoints16(test *testing.T) {
	test.Parallel()
	runNormalizeUnit(test, 16)
}

// The strings the contexts sweep is cut into, numbered in the order the harness and the oracle
// enumerate them (every string of one letter, then of two, three and four), by their bounds, first
// to last, both included. The whole sweep is more than one test should carry alone, so each range is
// its own top-level test below, and TestNormalizeContextRangesTile holds the ranges to every string
// once and to their tests.
var normalizeContextRanges = map[string]testUnitRange{
	"0 to 86549":       {0, 86550},
	"86550 to 173099":  {86550, 173100},
	"173100 to 259649": {173100, 259650},
	"259650 to 346199": {259650, 346200},
}

func TestNormalizeMatchesNodeContexts0To86549(test *testing.T) {
	test.Parallel()
	runNormalizeContexts(test, "0 to 86549")
}

func TestNormalizeMatchesNodeContexts86550To173099(test *testing.T) {
	test.Parallel()
	runNormalizeContexts(test, "86550 to 173099")
}

func TestNormalizeMatchesNodeContexts173100To259649(test *testing.T) {
	test.Parallel()
	runNormalizeContexts(test, "173100 to 259649")
}

func TestNormalizeMatchesNodeContexts259650To346199(test *testing.T) {
	test.Parallel()
	runNormalizeContexts(test, "259650 to 346199")
}

// A range that leaves a string out or sweeps one twice, a range without its test, or a test naming a
// range that isn't there fails here without building anything.
func TestNormalizeContextRangesTile(test *testing.T) {
	test.Parallel()
	letters := len(normalizeAlphabet)
	checkRangesTile(
		test,
		"%d to %d",
		letters+letters*letters+letters*letters*letters+letters*letters*letters*letters,
		normalizeContextRanges,
	)
	checkNamedWrappers(
		test,
		"normalize_test.go",
		"TestNormalizeMatchesNodeContexts",
		"runNormalizeContexts",
		normalizeContextRanges,
	)
}

func runNormalizeContexts(test *testing.T, name string) {
	test.Helper()
	contexts, ok := normalizeContextRanges[name]
	if !ok {
		test.Fatalf("no context range %q", name)
	}
	binary, oracle := normalizeHarnessBinary(test)
	// The unit's clock starts after the fetch, as a product's build is its own unit's.
	defer logUnitElapsed(test)()
	first, last := strconv.Itoa(contexts.first), strconv.Itoa(contexts.last)
	compareStreams(
		test,
		contexts.last-contexts.first,
		[]string{binary, "contexts", first, last},
		[]string{"node", "--eval", oracle, "contexts", first, last},
	)
}
