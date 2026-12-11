// generate_tables writes tables.go and its tables_*.go siblings, the v flag's properties of strings, from the
// Unicode Character Database of the version cohere's unicodeproperties is
// built from, which is the version Node reports (process.versions.unicode).
// Node 24 says 17.0, and the files for that version are published as 17.0.0.
// The code-point properties are cohere's alone: this package reads them
// through cohere's Lookup and generates no copy. The same run writes
// canonicalize_tables.go and its canonicalize_tables_*.go siblings: simple case folding for the u and v flags, and
// the legacy single-code-unit Canonicalize for the i flag without them. Each table goes in a file of its own, and a
// table of more than tableFileRows rows is cut into equal parts across files, so every file stays under the 2000
// lines a file may hold.
//
// Run from go/internal/unicode_properties, as go generate does there, since the
// output paths are relative to it:
//
//	go run ./generate_tables              downloads the files into a scratch directory
//	go run ./generate_tables -data DIR    reads them from DIR instead
//
// The scratch directory is not the repository: only the generated Go files are
// written, and each input is pinned by SHA-256 so a different file cannot be
// silent.
package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"go/format"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	cohere "github.com/system-inc/cohere/modules/unicode_properties"
)

// unicodeVersion is cohere's, so these tables and the code-point ones Lookup
// reads from cohere are one Unicode. A cohere on a new version makes this run
// fetch that version's files, which the pins below then refuse until they are
// updated.
const unicodeVersion = cohere.Version

// pinned is each Unicode Character Database file's SHA-256. UnicodeData.txt's hash is the same pin
// go/compiler/native's case tables use, so the two generators cannot drift apart
// onto different copies of Unicode 17.
var pinned = map[string]string{
	"UnicodeData.txt":         "2e1efc1dcb59c575eedf5ccae60f95229f706ee6d031835247d843c11d96470c",
	"CaseFolding.txt":         "ff8d8fefbf123574205085d6714c36149eb946d717a0c585c27f0f4ef58c4183",
	"SpecialCasing.txt":       "efc25faf19de21b92c1194c111c932e03d2a5eaf18194e33f1156e96de4c9588",
	"emoji-sequences.txt":     "12cc8267dc33cbd11ed32bcf6fc5dc2ad9c7a77bae1bdfba2f41b1b9b3ead8dd",
	"emoji-zwj-sequences.txt": "5b25441daed2322b068c5e70cda522946a4f0274df864445a1965a92e5fc5cad",
}

var sourceUrl = map[string]string{
	"UnicodeData.txt":         "https://www.unicode.org/Public/" + unicodeVersion + "/ucd/UnicodeData.txt",
	"CaseFolding.txt":         "https://www.unicode.org/Public/" + unicodeVersion + "/ucd/CaseFolding.txt",
	"SpecialCasing.txt":       "https://www.unicode.org/Public/" + unicodeVersion + "/ucd/SpecialCasing.txt",
	"emoji-sequences.txt":     "https://www.unicode.org/Public/" + unicodeVersion + "/emoji/emoji-sequences.txt",
	"emoji-zwj-sequences.txt": "https://www.unicode.org/Public/" + unicodeVersion + "/emoji/emoji-zwj-sequences.txt",
}

// stringProperties are ECMA-262's table of binary Unicode properties of strings,
// in the table's order. RGI_Emoji is the union of the other six, which is how
// Unicode Technical Standard #51 defines it and how emoji-sequences.txt's header says a regular
// expression should read it. None of them has an alias.
var stringPropertyNames = []string{
	"Basic_Emoji",
	"Emoji_Keycap_Sequence",
	"RGI_Emoji_Modifier_Sequence",
	"RGI_Emoji_Flag_Sequence",
	"RGI_Emoji_Tag_Sequence",
	"RGI_Emoji_ZWJ_Sequence",
	"RGI_Emoji",
}

func main() {
	data := flag.String("data", "", "a directory holding the UCD files, instead of downloading them")
	output := flag.String("output", "tables.go", "where to write the tables")
	flag.Parse()
	if runError := run(*data, *output); runError != nil {
		log.Fatal(runError)
	}
}

// run writes the tables to output from the files in data, or from a scratch directory it downloads them into and
// removes when it returns, with an error or without one.
func run(data string, output string) (runError error) {
	directory := data
	if directory == "" {
		scratch, temporaryDirectoryError := os.MkdirTemp("", "adamic-ucd-")
		if temporaryDirectoryError != nil {
			return temporaryDirectoryError
		}
		defer func() {
			runError = errors.Join(runError, os.RemoveAll(scratch))
		}()
		directory = scratch
		log.Printf("downloading Unicode %s into %s", unicodeVersion, directory)
		for name, url := range sourceUrl {
			if downloadError := download(url, filepath.Join(directory, name)); downloadError != nil {
				return downloadError
			}
		}
	}

	files := map[string][]byte{}
	for name, sum := range pinned {
		contents, readError := os.ReadFile(filepath.Join(directory, name))
		if readError != nil {
			return readError
		}
		hash := sha256.Sum256(contents)
		if got := hex.EncodeToString(hash[:]); got != sum {
			return fmt.Errorf("%s: SHA-256 %s, want %s", name, got, sum)
		}
		files[name] = contents
	}
	for _, name := range []string{"emoji-sequences.txt", "emoji-zwj-sequences.txt"} {
		if !bytes.Contains(files[name][:400], []byte("Version: 17.0")) {
			return fmt.Errorf("%s does not say Version: 17.0", name)
		}
	}

	sequences := emojiSequences(files["emoji-sequences.txt"], files["emoji-zwj-sequences.txt"])

	if writeTablesError := writeTables(output, sequences); writeTablesError != nil {
		return writeTablesError
	}
	writeCanonicalize(
		filepath.Join(filepath.Dir(output), "canonicalize_tables.go"),
		files["CaseFolding.txt"],
		files["SpecialCasing.txt"],
		files["UnicodeData.txt"],
	)
	return nil
}

func download(url string, path string) error {
	client := &http.Client{Timeout: 120 * time.Second}
	request, newRequestError := http.NewRequest(http.MethodGet, url, nil)
	if newRequestError != nil {
		return newRequestError
	}
	request.Header.Set("User-Agent", "adamic-unicodeproperties-generate")
	response, requestError := client.Do(request)
	if requestError != nil {
		return requestError
	}
	contents, readError := io.ReadAll(response.Body)
	closeError := response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %s", url, response.Status)
	}
	if bodyError := errors.Join(readError, closeError); bodyError != nil {
		return bodyError
	}
	return os.WriteFile(path, contents, 0o644)
}

func point(field string) uint32 {
	value, parseError := strconv.ParseUint(strings.TrimSpace(field), 16, 32)
	if parseError != nil || value > 0x10FFFF {
		log.Fatalf("not a code point: %q", field)
	}
	return uint32(value)
}

// span parses "0041" or "0041..005A".
func span(field string) (uint32, uint32) {
	loField, hiField, ranged := strings.Cut(strings.TrimSpace(field), "..")
	lo := point(loField)
	hi := lo
	if ranged {
		hi = point(hiField)
	}
	if lo > hi {
		log.Fatalf("range %04X..%04X is backwards", lo, hi)
	}
	return lo, hi
}

// dataLines is each line's fields, split at semicolons, with comments and
// blank lines dropped and every field trimmed. A field that is only a comment
// marker is dropped.
func dataLines(contents []byte) [][]string {
	var lines [][]string
	scanner := bufio.NewScanner(bytes.NewReader(contents))
	// Emoji names in a comment can be long, and the default 64KiB token is
	// enough, but a raised buffer costs nothing.
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		if comment := strings.IndexByte(line, '#'); comment >= 0 {
			line = line[:comment]
		}
		if strings.TrimSpace(line) == "" {
			continue
		}
		fields := strings.Split(line, ";")
		for index := range fields {
			fields[index] = strings.TrimSpace(fields[index])
		}
		lines = append(lines, fields)
	}
	if scanError := scanner.Err(); scanError != nil {
		log.Fatal(scanError)
	}
	return lines
}

func emojiSequences(sequencesFile, zwjFile []byte) map[string][]string {
	out := map[string][]string{}
	take := func(contents []byte) {
		for _, fields := range dataLines(contents) {
			if len(fields) < 2 {
				log.Fatalf("emoji sequence line %q", fields)
			}
			name := fields[1]
			out[name] = append(out[name], expandSequence(fields[0])...)
		}
	}
	take(sequencesFile)
	take(zwjFile)
	for _, name := range stringPropertyNames {
		if name == "RGI_Emoji" {
			continue
		}
		if len(out[name]) == 0 {
			log.Fatalf("no sequences for %s", name)
		}
		out[name] = uniqueSorted(out[name])
	}
	var union []string
	for _, name := range stringPropertyNames {
		if name == "RGI_Emoji" {
			continue
		}
		union = append(union, out[name]...)
	}
	out["RGI_Emoji"] = uniqueSorted(union)
	return out
}

func expandSequence(field string) []string {
	if strings.Contains(field, "..") {
		if strings.Contains(field, " ") {
			log.Fatalf("emoji range with a space: %q", field)
		}
		lo, hi := span(field)
		var sequences []string
		for cp := lo; ; cp++ {
			sequences = append(sequences, string(rune(cp)))
			if cp == hi {
				break
			}
		}
		return sequences
	}
	parts := strings.Fields(field)
	runes := make([]rune, len(parts))
	for index, part := range parts {
		cp := point(part)
		if cp >= 0xD800 && cp <= 0xDFFF {
			log.Fatalf("emoji sequence has a surrogate: %q", field)
		}
		runes[index] = rune(cp)
	}
	return []string{string(runes)}
}

func uniqueSorted(sequences []string) []string {
	sort.Strings(sequences)
	out := sequences[:0]
	previous := ""
	for index, sequence := range sequences {
		if index > 0 && sequence == previous {
			continue
		}
		out = append(out, sequence)
		previous = sequence
	}
	return out
}

// tableFileRows is the most rows of one table a generated file holds, which leaves a file with its header under the
// 2000 lines a file may hold. A table with more rows is cut into the fewest parts of at most this many, as equal as
// they divide, each in a file of its own.
const tableFileRows = 1900

// writeGenerated writes one generated file at path: header, the package clause, then body, formatted.
func writeGenerated(path string, header []byte, body []byte) error {
	var source bytes.Buffer
	source.Write(header)
	source.WriteString("\npackage unicode_properties\n\n")
	source.Write(body)
	formatted, formatError := format.Source(source.Bytes())
	if formatError != nil {
		return fmt.Errorf("%s does not format: %w", filepath.Base(path), formatError)
	}
	return os.WriteFile(path, formatted, 0o644)
}

// tableParts is rows cut into the fewest parts of at most tableFileRows rows each, as equal as they divide.
func tableParts(rows []string) [][]string {
	count := (len(rows) + tableFileRows - 1) / tableFileRows
	size := (len(rows) + count - 1) / count
	var parts [][]string
	for start := 0; start < len(rows); start += size {
		parts = append(parts, rows[start:min(start+size, len(rows))])
	}
	return parts
}

// writeTables writes tables.go at path, the map Lookup reads the properties of strings from, and beside it each
// property's sequences, sorted, in tables_<property>.go, or across tables_<property>_<n>.go when they're more than
// tableFileRows, joined back in tables.go.
func writeTables(path string, sequences map[string][]string) error {
	var header bytes.Buffer
	fmt.Fprintf(&header, "// Code generated by generate_tables/main.go from Unicode %s. Do not edit.\n", unicodeVersion)
	fmt.Fprintf(&header, "// Run go generate in go/internal/unicode_properties.\n")
	fmt.Fprintf(&header, "//\n")
	fmt.Fprintf(&header, "// The v flag's properties of strings. The code-point properties are cohere's\n")
	fmt.Fprintf(&header, "// unicodeproperties, which Lookup reads.\n")
	fmt.Fprintf(&header, "//\n")
	names := make([]string, 0, len(pinned))
	for name := range pinned {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		fmt.Fprintf(&header, "// %s SHA-256 %s\n", name, pinned[name])
	}

	directory := filepath.Dir(path)
	var joined bytes.Buffer
	for _, name := range stringPropertyNames {
		variable := sequencesVariable(name)
		file := filepath.Join(directory, "tables_"+strings.ToLower(name))
		parts := tableParts(sequences[name])
		if len(parts) == 1 {
			declaration := sequencesDeclaration(variable, parts[0])
			if writeError := writeGenerated(file+".go", header.Bytes(), declaration); writeError != nil {
				return writeError
			}
			continue
		}
		partVariables := make([]string, 0, len(parts))
		for index, part := range parts {
			partVariable := fmt.Sprintf("%s%d", variable, index+1)
			partVariables = append(partVariables, partVariable)
			partFile := fmt.Sprintf("%s_%d.go", file, index+1)
			declaration := sequencesDeclaration(partVariable, part)
			if writeError := writeGenerated(partFile, header.Bytes(), declaration); writeError != nil {
				return writeError
			}
		}
		fmt.Fprintf(&joined, "var %s = slices.Concat(%s)\n\n", variable, strings.Join(partVariables, ", "))
	}

	var body bytes.Buffer
	if joined.Len() > 0 {
		fmt.Fprintf(&body, "import \"slices\"\n\n")
		body.Write(joined.Bytes())
	}
	fmt.Fprintf(&body, "var stringProperties = map[string][]string{\n")
	for _, name := range stringPropertyNames {
		fmt.Fprintf(&body, "\t%q: %s,\n", name, sequencesVariable(name))
	}
	fmt.Fprintf(&body, "}\n")
	if writeError := writeGenerated(path, header.Bytes(), body.Bytes()); writeError != nil {
		return writeError
	}

	for _, name := range stringPropertyNames {
		log.Printf("%s sequences %d", name, len(sequences[name]))
	}
	return nil
}

// sequencesDeclaration is the declaration of variable holding sequences, one quoted sequence to a line.
func sequencesDeclaration(variable string, sequences []string) []byte {
	var declaration bytes.Buffer
	fmt.Fprintf(&declaration, "var %s = []string{\n", variable)
	for _, sequence := range sequences {
		fmt.Fprintf(&declaration, "\t%s,\n", strconv.Quote(sequence))
	}
	fmt.Fprintf(&declaration, "}\n")
	return declaration.Bytes()
}

// sequencesVariable is the Go name tables.go holds a property's sequences under: sequences and the property's words,
// each capitalized at its first letter alone, as Basic_Emoji's sequencesBasicEmoji and RGI_Emoji's sequencesRgiEmoji.
func sequencesVariable(name string) string {
	var variable strings.Builder
	variable.WriteString("sequences")
	for _, word := range strings.Split(name, "_") {
		variable.WriteString(strings.ToUpper(word[:1]) + strings.ToLower(word[1:]))
	}
	return variable.String()
}

// writeCanonicalize writes canonicalize_tables.go. Unicode mode is simple case
// folding: CaseFolding.txt status C and S, which the file's own header says is
// how to fold when a string must not grow. Legacy mode is the full uppercase of
// one UTF-16 code unit (UnicodeData.txt's simple uppercase, overridden by
// SpecialCasing.txt where the uppercase is more than one code point), dropped
// when that uppercase is not a single code unit or when it would turn a
// non-ASCII unit into ASCII.
func writeCanonicalize(path string, caseFolding, specialCasing, unicodeData []byte) {
	if !bytes.HasPrefix(caseFolding, []byte("# CaseFolding-"+unicodeVersion+".txt")) {
		log.Fatalf("CaseFolding.txt is not version %s", unicodeVersion)
	}
	if !bytes.HasPrefix(specialCasing, []byte("# SpecialCasing-"+unicodeVersion+".txt")) {
		log.Fatalf("SpecialCasing.txt is not version %s", unicodeVersion)
	}

	fold := simpleCaseFold(caseFolding)
	legacy := legacyCanonical(unicodeData, specialCasing)

	type pair struct{ from, to uint32 }
	unicodePairs := make([]pair, 0, len(fold))
	for from, to := range fold {
		unicodePairs = append(unicodePairs, pair{from, to})
	}
	sort.Slice(unicodePairs, func(left, right int) bool { return unicodePairs[left].from < unicodePairs[right].from })
	for _, mapping := range unicodePairs {
		if next, mapped := fold[mapping.to]; mapped && next != mapping.to {
			log.Fatalf(
				"simple case fold of U+%04X is U+%04X, which itself folds to U+%04X",
				mapping.from,
				mapping.to,
				next,
			)
		}
	}

	type class struct {
		canon   uint32
		members []uint32
	}
	unicodeGroups := map[uint32][]uint32{}
	for _, mapping := range unicodePairs {
		unicodeGroups[mapping.to] = append(unicodeGroups[mapping.to], mapping.from)
	}
	unicodeClasses := make([]class, 0, len(unicodeGroups))
	for canon, members := range unicodeGroups {
		members = append(members, canon)
		sort.Slice(members, func(left, right int) bool { return members[left] < members[right] })
		unicodeClasses = append(unicodeClasses, class{canon, members})
	}
	sort.Slice(unicodeClasses, func(left, right int) bool {
		return unicodeClasses[left].canon < unicodeClasses[right].canon
	})

	legacyPairs := make([]pair, 0)
	legacyGroups := map[uint32][]uint32{}
	for cu := uint32(0); cu <= 0xFFFF; cu++ {
		canon := uint32(legacy[cu])
		if canon == cu {
			continue
		}
		legacyPairs = append(legacyPairs, pair{cu, canon})
		legacyGroups[canon] = append(legacyGroups[canon], cu)
	}
	keptAscii := legacyAsciiKept(unicodeData, specialCasing)
	legacyClasses := make([]class, 0, len(legacyGroups))
	for canon, members := range legacyGroups {
		members = append(members, canon)
		sort.Slice(members, func(left, right int) bool { return members[left] < members[right] })
		legacyClasses = append(legacyClasses, class{canon, members})
	}
	sort.Slice(legacyClasses, func(left, right int) bool {
		return legacyClasses[left].canon < legacyClasses[right].canon
	})

	var header bytes.Buffer
	fmt.Fprintf(&header, "// Code generated by generate_tables/main.go from Unicode %s. Do not edit.\n", unicodeVersion)
	fmt.Fprintf(&header, "// Run go generate in go/internal/unicode_properties.\n")
	fmt.Fprintf(&header, "//\n")
	fmt.Fprintf(&header, "// Canonicalize (ECMA-262 22.2.2.7.3). unicodeFold is simple case folding,\n")
	fmt.Fprintf(&header, "// the C and S lines of CaseFolding.txt, used when the u or v flag is set.\n")
	fmt.Fprintf(&header, "// legacyFold is the i flag without them: full uppercase of one UTF-16 code\n")
	fmt.Fprintf(&header, "// unit, kept only when that uppercase is one code unit and does not map a\n")
	fmt.Fprintf(&header, "// non-ASCII unit to ASCII. Each class lists every code point that shares a\n")
	fmt.Fprintf(&header, "// canonical value, which is what a character class under i has to close over.\n")
	fmt.Fprintf(&header, "//\n")
	for _, name := range []string{"CaseFolding.txt", "SpecialCasing.txt", "UnicodeData.txt"} {
		fmt.Fprintf(&header, "// %s SHA-256 %s\n", name, pinned[name])
	}
	fmt.Fprintf(&header, "//\n")
	if len(keptAscii) == 0 {
		fmt.Fprintf(&header, "// No code unit has an uppercase in ASCII that the non-ASCII filter kept.\n")
	} else {
		fmt.Fprintf(&header, "// Non-ASCII code units whose uppercase is ASCII, kept unchanged:")
		for _, cu := range keptAscii {
			fmt.Fprintf(&header, " U+%04X", cu)
		}
		fmt.Fprintf(&header, ".\n")
	}

	directory := filepath.Dir(path)
	var unicodeFoldTable bytes.Buffer
	fmt.Fprintf(&unicodeFoldTable, "// unicodeFold is from, to. Only mappings that change the code point are stored.\n")
	fmt.Fprintf(&unicodeFoldTable, "var unicodeFold = [][2]uint32{\n")
	for _, mapping := range unicodePairs {
		fmt.Fprintf(&unicodeFoldTable, "\t{0x%04X, 0x%04X},\n", mapping.from, mapping.to)
	}
	fmt.Fprintf(&unicodeFoldTable, "}\n")

	var unicodeClassCanonTable bytes.Buffer
	fmt.Fprintf(&unicodeClassCanonTable, "// unicodeClassCanon[i] is the simple case fold shared by unicodeClass[i].\n")
	fmt.Fprintf(&unicodeClassCanonTable, "var unicodeClassCanon = []uint32{\n")
	for _, group := range unicodeClasses {
		fmt.Fprintf(&unicodeClassCanonTable, "\t0x%04X,\n", group.canon)
	}
	fmt.Fprintf(&unicodeClassCanonTable, "}\n")

	var unicodeClassTable bytes.Buffer
	fmt.Fprintf(&unicodeClassTable, "var unicodeClass = [][]uint32{\n")
	for _, group := range unicodeClasses {
		fmt.Fprintf(&unicodeClassTable, "\t{")
		for index, member := range group.members {
			if index > 0 {
				fmt.Fprintf(&unicodeClassTable, ", ")
			}
			fmt.Fprintf(&unicodeClassTable, "0x%04X", member)
		}
		fmt.Fprintf(&unicodeClassTable, "},\n")
	}
	fmt.Fprintf(&unicodeClassTable, "}\n")

	var legacyFoldTable bytes.Buffer
	fmt.Fprintf(&legacyFoldTable, "// legacyFold is from, to, for one UTF-16 code unit. Identity is not stored.\n")
	fmt.Fprintf(&legacyFoldTable, "var legacyFold = [][2]uint16{\n")
	for _, mapping := range legacyPairs {
		fmt.Fprintf(&legacyFoldTable, "\t{0x%04X, 0x%04X},\n", mapping.from, mapping.to)
	}
	fmt.Fprintf(&legacyFoldTable, "}\n")

	var legacyClassCanonTable bytes.Buffer
	fmt.Fprintf(
		&legacyClassCanonTable,
		"// legacyClassCanon[i] is the legacy canonical value shared by legacyClass[i].\n",
	)
	fmt.Fprintf(&legacyClassCanonTable, "var legacyClassCanon = []uint16{\n")
	for _, group := range legacyClasses {
		fmt.Fprintf(&legacyClassCanonTable, "\t0x%04X,\n", group.canon)
	}
	fmt.Fprintf(&legacyClassCanonTable, "}\n")

	var legacyClassTable bytes.Buffer
	fmt.Fprintf(&legacyClassTable, "var legacyClass = [][]uint16{\n")
	for _, group := range legacyClasses {
		fmt.Fprintf(&legacyClassTable, "\t{")
		for index, member := range group.members {
			if index > 0 {
				fmt.Fprintf(&legacyClassTable, ", ")
			}
			fmt.Fprintf(&legacyClassTable, "0x%04X", member)
		}
		fmt.Fprintf(&legacyClassTable, "},\n")
	}
	fmt.Fprintf(&legacyClassTable, "}\n")

	for _, table := range []struct {
		file string
		body *bytes.Buffer
	}{
		{path, &unicodeFoldTable},
		{filepath.Join(directory, "canonicalize_tables_unicode_class_canon.go"), &unicodeClassCanonTable},
		{filepath.Join(directory, "canonicalize_tables_unicode_class.go"), &unicodeClassTable},
		{filepath.Join(directory, "canonicalize_tables_legacy_fold.go"), &legacyFoldTable},
		{filepath.Join(directory, "canonicalize_tables_legacy_class_canon.go"), &legacyClassCanonTable},
		{filepath.Join(directory, "canonicalize_tables_legacy_class.go"), &legacyClassTable},
	} {
		if writeError := writeGenerated(table.file, header.Bytes(), table.body.Bytes()); writeError != nil {
			log.Fatal(writeError)
		}
	}
	log.Printf("simple case folds %d, unicode classes %d", len(unicodePairs), len(unicodeClasses))
	log.Printf(
		"legacy non-identity %d, legacy classes %d, non-ASCII-to-ASCII kept %d",
		len(legacyPairs),
		len(legacyClasses),
		len(keptAscii),
	)
}

// simpleCaseFold is CaseFolding.txt's C and S mappings, which together are the
// simple case folding. F grows the string and T is Turkic; neither is Canonicalize.
func simpleCaseFold(contents []byte) map[uint32]uint32 {
	fold := map[uint32]uint32{}
	counts := map[string]int{}
	for _, fields := range dataLines(contents) {
		if len(fields) < 3 {
			log.Fatalf("CaseFolding.txt: %q", fields)
		}
		status := fields[1]
		counts[status]++
		switch status {
		case "C", "S", "F", "T":
		default:
			log.Fatalf("CaseFolding.txt: status %q", status)
		}
		if status != "C" && status != "S" {
			continue
		}
		from := point(fields[0])
		parts := strings.Fields(fields[2])
		if len(parts) != 1 {
			log.Fatalf("CaseFolding.txt: %s mapping of U+%04X is not one code point: %q", status, from, fields[2])
		}
		to := point(parts[0])
		if _, exists := fold[from]; exists {
			log.Fatalf("CaseFolding.txt: two simple mappings for U+%04X", from)
		}
		if to != from {
			fold[from] = to
		}
	}
	if counts["C"] == 0 || counts["S"] == 0 {
		log.Fatalf("CaseFolding.txt: expected both C and S mappings, got %v", counts)
	}
	return fold
}

// legacyCanonical is Canonicalize of every UTF-16 code unit. Full uppercase
// comes from SpecialCasing.txt when that mapping has more than one code point,
// and from UnicodeData.txt's simple uppercase otherwise. A single-code-point
// unconditional line in SpecialCasing.txt has to agree with UnicodeData.txt;
// the generator stops rather than pick one.
func legacyCanonical(unicodeData, specialCasing []byte) []uint16 {
	simple := simpleUpper(unicodeData)
	full := specialUpper(specialCasing, simple)
	canon := make([]uint16, 0x10000)
	for cu := uint32(0); cu <= 0xFFFF; cu++ {
		mapped, expanded := full[cu]
		if !expanded {
			if upper, has := simple[cu]; has {
				mapped = []uint32{upper}
			} else {
				mapped = []uint32{cu}
			}
		}
		canon[cu] = uint16(keepLegacyUpper(cu, mapped))
	}
	for cu := uint32(0); cu <= 0xFFFF; cu++ {
		next := canon[cu]
		if canon[next] != next {
			log.Fatalf("legacy Canonicalize is not idempotent: U+%04X -> U+%04X -> U+%04X", cu, next, canon[next])
		}
	}
	return canon
}

func simpleUpper(contents []byte) map[uint32]uint32 {
	upper := map[uint32]uint32{}
	for _, fields := range dataLines(contents) {
		if len(fields) != 15 {
			log.Fatalf("UnicodeData.txt: %d fields in %q", len(fields), fields)
		}
		if fields[12] == "" {
			continue
		}
		name := fields[1]
		if strings.HasSuffix(name, ", First>") || strings.HasSuffix(name, ", Last>") {
			log.Fatalf("UnicodeData.txt: %s carries an uppercase mapping; a range would have to be expanded", name)
		}
		upper[point(fields[0])] = point(fields[12])
	}
	return upper
}

// specialUpper is SpecialCasing.txt's unconditional uppercase mappings of more
// than one code point. Conditional lines are the language tailoring (lt, tr,
// az) and Final_Sigma, which is a lowercase context; toUpperCase uses none of
// them. Anything else stops the generator instead of being skipped quietly.
func specialUpper(contents []byte, simple map[uint32]uint32) map[uint32][]uint32 {
	full := map[uint32][]uint32{}
	finalSigma := false
	for _, fields := range dataLines(contents) {
		if len(fields) < 4 {
			log.Fatalf("SpecialCasing.txt: %q", fields)
		}
		code := point(fields[0])
		condition := ""
		if len(fields) >= 5 {
			condition = fields[4]
		}
		if condition != "" {
			language := strings.Fields(condition)[0]
			if language == strings.ToLower(language) && len(language) <= 3 {
				continue
			}
			if condition == "Final_Sigma" && code == 0x03A3 {
				finalSigma = true
				continue
			}
			log.Fatalf("SpecialCasing.txt: a condition the legacy mapping doesn't know: %q", fields)
		}
		mapped := codePoints(fields[3])
		if len(mapped) == 0 {
			log.Fatalf("SpecialCasing.txt: empty uppercase %q", fields)
		}
		if len(mapped) == 1 {
			want := code
			if upper, has := simple[code]; has {
				want = upper
			}
			if mapped[0] != want {
				log.Fatalf(
					"SpecialCasing.txt: U+%04X uppercases to U+%04X where UnicodeData.txt says U+%04X",
					code,
					mapped[0],
					want,
				)
			}
			continue
		}
		full[code] = mapped
	}
	if !finalSigma {
		log.Fatal("SpecialCasing.txt: no Final_Sigma mapping for U+03A3")
	}
	return full
}

func codePoints(field string) []uint32 {
	parts := strings.Fields(field)
	mapped := make([]uint32, len(parts))
	for index, part := range parts {
		mapped[index] = point(part)
	}
	return mapped
}

// keepLegacyUpper applies the two filters in Canonicalize: an uppercase that is
// not exactly one UTF-16 code unit is dropped, and so is one that maps a
// non-ASCII code unit into ASCII. Otherwise the single code unit is the result.
func keepLegacyUpper(cu uint32, mapped []uint32) uint32 {
	units := 0
	for _, cp := range mapped {
		if cp > 0xFFFF {
			units += 2
		} else {
			units++
		}
	}
	if units != 1 {
		return cu
	}
	upper := mapped[0]
	if cu >= 128 && upper < 128 {
		return cu
	}
	return upper
}

// legacyAsciiKept is every non-ASCII code unit whose full uppercase is a single
// ASCII code unit. Canonicalize keeps the original. The list is sorted.
func legacyAsciiKept(unicodeData, specialCasing []byte) []uint32 {
	simple := simpleUpper(unicodeData)
	full := specialUpper(specialCasing, simple)
	var kept []uint32
	for cu := uint32(128); cu <= 0xFFFF; cu++ {
		mapped, expanded := full[cu]
		if !expanded {
			upper, has := simple[cu]
			if !has {
				continue
			}
			mapped = []uint32{upper}
		}
		if keepLegacyUpper(cu, mapped) == cu && utf16Units(mapped) == 1 && mapped[0] < 128 {
			kept = append(kept, cu)
		}
	}
	return kept
}

func utf16Units(mapped []uint32) int {
	units := 0
	for _, cp := range mapped {
		if cp > 0xFFFF {
			units += 2
		} else {
			units++
		}
	}
	return units
}
