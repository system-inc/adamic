package oracles

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// RangeTable is a generated TypeScript table under stage1/cohere/markdown_blocks that RangeEdges reads ranges from:
// File, and Array, the one array of it read, or every array of it when Array is empty.
type RangeTable struct{ File, Array string }

// rangeTableArray reads the arrays of a generated TypeScript table, `export const <name>: readonly number[] = [...]`,
// each a run of ranges as first and last code point.
var rangeTableArray = regexp.MustCompile(`(?s)export const (\w+): readonly number\[\] = \[(.*?)\];`)

// RangeEdges is every Unicode scalar at an edge of ranges or of a range tables hold, in order: each range's first and
// last scalar and the scalar on either side of it. A family whose answers about every scalar are too many to record
// keeps these, the scalars whose answer changes when a range moves by a scalar at either end. The text family and the
// width family each read their own tables through it, so their recordings keep their edges by one rule.
func RangeEdges(test *testing.T, root string, ranges [][2]rune, tables []RangeTable) []rune {
	test.Helper()
	edgeRanges := append([][2]rune{}, ranges...)
	for _, table := range tables {
		source, readError := os.ReadFile(filepath.Join(root, "stage1/cohere/markdown_blocks", table.File))
		if readError != nil {
			test.Fatal(readError)
		}
		found := 0
		for _, match := range rangeTableArray.FindAllStringSubmatch(string(source), -1) {
			if table.Array != "" && match[1] != table.Array {
				continue
			}
			found++
			var bounds []rune
			for _, field := range strings.FieldsFunc(match[2], func(character rune) bool {
				return character == ',' || character == ' ' || character == '\n'
			}) {
				bound, parseError := strconv.ParseInt(field, 10, 32)
				if parseError != nil {
					test.Fatalf("%s's %s holds %q, which is no number: %v", table.File, match[1], field, parseError)
				}
				bounds = append(bounds, rune(bound))
			}
			if len(bounds)%2 != 0 {
				test.Fatalf("%s's %s holds %d bounds, which pair into no ranges", table.File, match[1], len(bounds))
			}
			for index := 0; index < len(bounds); index += 2 {
				edgeRanges = append(edgeRanges, [2]rune{bounds[index], bounds[index+1]})
			}
		}
		if found == 0 {
			test.Fatalf("%s holds no range table", table.File)
		}
	}
	kept := map[rune]bool{}
	for _, edge := range edgeRanges {
		for _, code := range []rune{edge[0] - 1, edge[0], edge[1], edge[1] + 1} {
			if code >= 0 && code <= 0x10ffff && (code < 0xd800 || code > 0xdfff) {
				kept[code] = true
			}
		}
	}
	codes := make([]rune, 0, len(kept))
	for code := range kept {
		codes = append(codes, code)
	}
	sort.Slice(codes, func(left, right int) bool { return codes[left] < codes[right] })
	return codes
}
