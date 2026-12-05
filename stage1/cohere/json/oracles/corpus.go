// Package oracles owns json's compiler-free Go reference products.
// Both test binaries resolve relative paths from stage1/cohere/json.
package oracles

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/system-inc/adamic/internal/build_cache"
	"github.com/system-inc/adamic/internal/tracked"
)

var jsonTrackedSources struct {
	once      sync.Once
	files     []string
	listError error
}

var pinnedCorpusRead struct {
	once                 sync.Once
	tracked, provisioned []ComparisonCase
	readError            error
}

const RepositoryCorpusCommit = "2b4dbde172c1c2f23c065ecae8b906f8fcb72a20"

const ProvisionedCorpusPrefix = "stage3/api/node_modules/"

type CaseIdentity struct {
	Path   string `json:"path"`
	Sha256 string `json:"sha256"`
}

type GroupPin struct {
	Count  int    `json:"count"`
	Sha256 string `json:"sha256"`
}

type CorpusPin struct {
	Count  int                 `json:"count"`
	Sha256 string              `json:"sha256"`
	Groups map[string]GroupPin `json:"groups"`
	Cases  []CaseIdentity      `json:"cases"`
}

// CaseGroup is shared with the parent json tests.
func CaseGroup(path string) string {
	if strings.HasPrefix(path, "generated/") {
		return "generated"
	}
	if strings.HasPrefix(path, "cohere/libraries/typescript_go/") {
		return "TypeScript"
	}
	if strings.HasPrefix(path, "cohere/") {
		return "cohere"
	}
	return "provisioned"
}

// PinForCases is shared with the parent json tests.
func PinForCases(cases []ComparisonCase) CorpusPin {
	pin := CorpusPin{Count: len(cases), Groups: map[string]GroupPin{}}
	for _, item := range cases {
		pin.Cases = append(pin.Cases, CaseIdentity{item.Name, fmt.Sprintf("%x", sha256.Sum256([]byte(item.Text)))})
	}
	sort.Slice(pin.Cases, func(left, right int) bool {
		if pin.Cases[left].Path == pin.Cases[right].Path {
			return pin.Cases[left].Sha256 < pin.Cases[right].Sha256
		}
		return pin.Cases[left].Path < pin.Cases[right].Path
	})
	var all strings.Builder
	groups := map[string]*strings.Builder{}
	for _, item := range pin.Cases {
		line := item.Path + "\t" + item.Sha256 + "\n"
		all.WriteString(line)
		group := CaseGroup(item.Path)
		if groups[group] == nil {
			groups[group] = &strings.Builder{}
		}
		groups[group].WriteString(line)
		record := pin.Groups[group]
		record.Count++
		pin.Groups[group] = record
	}
	pin.Sha256 = fmt.Sprintf("%x", sha256.Sum256([]byte(all.String())))
	for group, lines := range groups {
		record := pin.Groups[group]
		record.Sha256 = fmt.Sprintf("%x", sha256.Sum256([]byte(lines.String())))
		pin.Groups[group] = record
	}
	return pin
}

// CorpusPinError is shared with the parent json tests.
func CorpusPinError(want, got CorpusPin) error {
	// Recompute the committed manifest too: a corrupted count/digest cannot pass.
	summarize := func(pin CorpusPin) CorpusPin {
		var lines strings.Builder
		for _, item := range pin.Cases {
			lines.WriteString(item.Path + "\t" + item.Sha256 + "\n")
		}
		pin.Sha256 = fmt.Sprintf("%x", sha256.Sum256([]byte(lines.String())))
		return pin
	}
	if summarize(want).Sha256 != want.Sha256 || want.Count != len(want.Cases) {
		return fmt.Errorf("corpus pin manifest/count/digest is inconsistent")
	}
	var differences []string
	for _, group := range []string{"provisioned", "TypeScript", "cohere", "generated"} {
		wantGroup, gotGroup := want.Groups[group], got.Groups[group]
		if wantGroup != gotGroup {
			differences = append(differences, fmt.Sprintf(
				"%s: got %d, pinned %d (identity SHA256 got %s, pinned %s)",
				group,
				gotGroup.Count,
				wantGroup.Count,
				gotGroup.Sha256,
				wantGroup.Sha256,
			))
		}
	}
	if want.Count == got.Count && want.Sha256 == got.Sha256 && len(differences) == 0 {
		return nil
	}
	expected, observed := map[string]string{}, map[string]string{}
	for _, item := range want.Cases {
		expected[item.Path] = item.Sha256
	}
	for _, item := range got.Cases {
		observed[item.Path] = item.Sha256
	}
	for _, item := range want.Cases {
		hash, exists := observed[item.Path]
		if !exists {
			differences = append(differences, "missing "+item.Path)
		} else if hash != item.Sha256 {
			differences = append(differences, "changed text "+item.Path)
		}
	}
	for _, item := range got.Cases {
		if _, exists := expected[item.Path]; !exists {
			differences = append(differences, "extra "+item.Path)
		}
	}
	return fmt.Errorf("corpus pin: got %d, pinned %d; %s", got.Count, want.Count, strings.Join(differences, "; "))
}

func verifyCorpusPin(test *testing.T, cases []ComparisonCase) {
	test.Helper()
	encoded, readError := os.ReadFile("testdata/corpus.pin")
	if readError != nil {
		test.Fatalf("%s corpus pin: %v", test.Name(), readError)
	}
	var expected CorpusPin
	if decodeError := json.Unmarshal(encoded, &expected); decodeError != nil {
		test.Fatalf("%s corpus pin: %v", test.Name(), decodeError)
	}
	actual, count, validatePinnedCorpusError := ValidatePinnedCorpus(test, cases, expected)
	test.Logf(
		"corpus repository: %d tracked JSON files; read from the corpus product at Git pin %s",
		count,
		RepositoryCorpusCommit,
	)
	if validatePinnedCorpusError != nil {
		test.Fatalf("%s: %v", test.Name(), validatePinnedCorpusError)
	}
	for _, group := range []string{"provisioned", "TypeScript", "cohere", "generated"} {
		test.Logf("corpus pin group %s: %d, SHA256 %s", group, actual.Groups[group].Count, actual.Groups[group].Sha256)
	}
}

// PinnedCorpusInputs is shared with the parent json tests.
func PinnedCorpusInputs() (build_cache.Inputs, error) {
	return PinnedCorpusInputsAt(RepositoryCorpusCommit)
}

// PinnedCorpusInputsAt is shared with the parent json tests.
func PinnedCorpusInputsAt(pin string) (build_cache.Inputs, error) {
	jsonTrackedSources.once.Do(func() {
		root, absolutePathError := filepath.Abs(repository)
		if absolutePathError != nil {
			jsonTrackedSources.listError = absolutePathError
			return
		}
		entries, filesError := tracked.Files(root)
		if filesError != nil {
			jsonTrackedSources.listError = filesError
			return
		}
		for _, entry := range entries {
			if !entry.Submodule() && strings.HasSuffix(entry.Path, ".json") {
				jsonTrackedSources.files = append(jsonTrackedSources.files, entry.Path)
			}
		}
	})
	if jsonTrackedSources.listError != nil {
		return build_cache.Inputs{}, jsonTrackedSources.listError
	}
	return build_cache.Inputs{
		Name: "json pinned corpus",
		Files: append([]string{
			"stage1/cohere/json/pinned_repository_corpus_test.go",
			"stage1/cohere/json/oracles/corpus.go",
			"stage1/cohere/json/testdata/corpus.pin",
			"stage3/api/package-lock.json",
		}, jsonTrackedSources.files...),
		Flags: []string{
			"repository JSON at " + pin,
			"provisioned " + ProvisionedCorpusPrefix + " inputs named by corpus.pin",
		},
	}, nil
}

// BuildPinnedCorpus is shared with the parent json tests.
func BuildPinnedCorpus(inputs build_cache.Inputs) func(directory string) error {
	return func(directory string) error {
		root, absolutePathError := filepath.Abs(repository)
		if absolutePathError != nil {
			return absolutePathError
		}
		tracked, repositoryCasesAtPinError := RepositoryCasesAtPin(root, inputs, RepositoryCorpusCommit)
		if repositoryCasesAtPinError != nil {
			return repositoryCasesAtPinError
		}
		provisioned, provisionedCorpusFilesError := provisionedCorpusFiles(root)
		if provisionedCorpusFilesError != nil {
			return provisionedCorpusFilesError
		}
		if writeCorpusRecordsError := WriteCorpusRecords(
			filepath.Join(directory, "repository"),
			tracked,
		); writeCorpusRecordsError != nil {
			return writeCorpusRecordsError
		}
		return WriteCorpusRecords(filepath.Join(directory, "provisioned"), provisioned)
	}
}

// PinnedCorpusProduct is shared with the parent json tests.
func PinnedCorpusProduct(test testing.TB) (tracked, provisioned []ComparisonCase) {
	test.Helper()
	pinnedCorpusRead.once.Do(func() {
		inputs, inputsError := PinnedCorpusInputs()
		if inputsError != nil {
			pinnedCorpusRead.readError = fmt.Errorf("json pinned corpus inputs: %w", inputsError)
			return
		}
		directory, productError := build_cache.Get(
			inputs,
			func(string) error { return fmt.Errorf("settle stage1/cohere/json TestProduct_JsonPinnedCorpus first") },
		)
		if productError == nil {
			pinnedCorpusRead.tracked, productError = ReadCorpusRecords(filepath.Join(directory, "repository"))
		}
		if productError == nil {
			pinnedCorpusRead.provisioned, productError = ReadCorpusRecords(filepath.Join(directory, "provisioned"))
		}
		if productError != nil {
			pinnedCorpusRead.readError = fmt.Errorf("json pinned corpus product: %w", productError)
		}
	})
	if pinnedCorpusRead.readError != nil {
		test.Fatal(pinnedCorpusRead.readError)
	}
	return append(
		[]ComparisonCase(nil),
		pinnedCorpusRead.tracked...,
	), append([]ComparisonCase(nil), pinnedCorpusRead.provisioned...)
}

// WriteCorpusRecords is shared with the parent json tests.
func WriteCorpusRecords(path string, cases []ComparisonCase) error {
	var records bytes.Buffer
	for _, item := range cases {
		if item.Name == "" || strings.ContainsAny(item.Name, "\r\n") {
			return fmt.Errorf("corpus product %s: unsupported case name %q", path, item.Name)
		}
		fmt.Fprintf(&records, "%d %s\n", len(item.Text), item.Name)
		records.WriteString(item.Text)
		records.WriteByte('\n')
	}
	return os.WriteFile(path, records.Bytes(), 0o644)
}

// ReadCorpusRecords is shared with the parent json tests.
func ReadCorpusRecords(path string) ([]ComparisonCase, error) {
	data, readError := os.ReadFile(path)
	if readError != nil {
		return nil, readError
	}
	var cases []ComparisonCase
	for len(data) > 0 {
		header, rest, terminated := bytes.Cut(data, []byte("\n"))
		sizeText, name, named := strings.Cut(string(header), " ")
		size, parseError := strconv.Atoi(sizeText)
		if !terminated ||
			!named ||
			name == "" ||
			parseError != nil ||
			size < 0 ||
			len(rest) <= size ||
			rest[size] != '\n' {
			if len(header) > 120 {
				header = header[:120]
			}
			return nil, fmt.Errorf("corpus product %s: malformed record after %d cases at %q", path, len(cases), header)
		}
		cases = append(cases, ComparisonCase{Name: name, Text: string(rest[:size])})
		data = rest[size+1:]
	}
	return cases, nil
}

func corpusPinManifest(root string) (CorpusPin, error) {
	var manifest CorpusPin
	encoded, readError := os.ReadFile(filepath.Join(root, "stage1/cohere/json/testdata/corpus.pin"))
	if readError != nil {
		return manifest, readError
	}
	return manifest, json.Unmarshal(encoded, &manifest)
}

func provisionedCorpusFiles(root string) ([]ComparisonCase, error) {
	manifest, manifestError := corpusPinManifest(root)
	if manifestError != nil {
		return nil, manifestError
	}
	var cases []ComparisonCase
	for _, item := range manifest.Cases {
		if !strings.HasPrefix(item.Path, ProvisionedCorpusPrefix) {
			continue
		}
		var data []byte
		var readError error
		build_cache.Keying(func() { data, readError = os.ReadFile(filepath.Join(root, filepath.FromSlash(item.Path))) })
		if readError != nil {
			return nil, fmt.Errorf(
				"pinned corpus input %s (npm ci --prefix stage3/api provisions it on the corpus product's builder): %w",
				item.Path,
				readError,
			)
		}
		if digest := fmt.Sprintf("%x", sha256.Sum256(data)); digest != item.Sha256 {
			return nil, fmt.Errorf(
				"pinned corpus input %s: SHA256 %s, corpus.pin names %s",
				item.Path,
				digest,
				item.Sha256,
			)
		}
		if !utf8.Valid(data) {
			return nil, fmt.Errorf("non-UTF-8 pinned corpus file %s", item.Path)
		}
		cases = append(cases, ComparisonCase{Name: item.Path, Text: string(data)})
	}
	return cases, nil
}

// RepositoryCasesAtPin is shared with the parent json tests.
func RepositoryCasesAtPin(root string, inputs build_cache.Inputs, pin string) ([]ComparisonCase, error) {
	files, pinnedFilesError := build_cache.PinnedFiles(
		root,
		inputs,
		pin,
		"JSON",
		func(name string) bool { return strings.HasSuffix(name, ".json") },
	)
	if pinnedFilesError != nil {
		return nil, pinnedFilesError
	}
	cases := make([]ComparisonCase, 0, len(files))
	for _, file := range files {
		if !utf8.Valid(file.Data) {
			return nil, fmt.Errorf("non-UTF-8 corpus file %s at pin %s", file.Path, pin)
		}
		cases = append(cases, ComparisonCase{Name: file.Path, Text: string(file.Data)})
	}
	return cases, nil
}

func pinnedCorpusFiles(test testing.TB, root string) ([]ComparisonCase, error) {
	tracked, provisioned := PinnedCorpusProduct(test)
	cases := append(tracked, provisioned...)
	manifest, corpusPinManifestError := corpusPinManifest(root)
	if corpusPinManifestError != nil {
		return nil, corpusPinManifestError
	}
	// Only pinned submodule paths are read from disk. Arbitrary repository JSON,
	// additions, deletions and dirty index entries cannot enter.
	for _, item := range manifest.Cases {
		if strings.HasPrefix(item.Path, "generated/") || strings.HasPrefix(item.Path, ProvisionedCorpusPrefix) {
			continue
		}
		if !strings.HasPrefix(item.Path, "cohere/") {
			return nil, fmt.Errorf("unexpected disk input in corpus pin: %s", item.Path)
		}
		data, readError := os.ReadFile(filepath.Join(root, filepath.FromSlash(item.Path)))
		if readError != nil {
			return nil, fmt.Errorf("pinned corpus input %s: %w", item.Path, readError)
		}
		if !utf8.Valid(data) {
			return nil, fmt.Errorf("non-UTF-8 pinned corpus file %s", item.Path)
		}
		cases = append(cases, ComparisonCase{Name: item.Path, Text: string(data)})
	}
	sort.Slice(cases, func(left, right int) bool {
		leftParts, rightParts := strings.Split(cases[left].Name, "/"), strings.Split(cases[right].Name, "/")
		for index := 0; index < len(leftParts) && index < len(rightParts); index++ {
			if leftParts[index] != rightParts[index] {
				return leftParts[index] < rightParts[index]
			}
		}
		return len(leftParts) < len(rightParts)
	})
	return cases, nil
}

// RepositoryCorpusIdentityError is shared with the parent json tests.
func RepositoryCorpusIdentityError(pin string, cases []ComparisonCase, count int, identity string) error {
	got := PinForCases(cases)
	if got.Count != count || got.Sha256 != identity {
		return fmt.Errorf(
			"repository JSON pin %s: corpus identity changed: %d cases SHA256 %s; want %d SHA256 %s (bump pin and identity together)",
			pin,
			got.Count,
			got.Sha256,
			count,
			identity,
		)
	}
	return nil
}

// ValidatePinnedCorpus is shared with the parent json tests.
func ValidatePinnedCorpus(test testing.TB, cases []ComparisonCase, expected CorpusPin) (CorpusPin, int, error) {
	tracked, _ := PinnedCorpusProduct(test)
	state := repositoryJson{paths: map[string]bool{}}
	for _, item := range tracked {
		state.paths[item.Name] = true
	}
	return ValidateCorpusState(state.paths, state.dirty, cases, expected)
}

type repositoryJson struct {
	paths map[string]bool
	dirty []string
}

// ValidateCorpusState is shared with the parent json tests.
func ValidateCorpusState(
	paths map[string]bool,
	dirty []string,
	cases []ComparisonCase,
	expected CorpusPin,
) (CorpusPin, int, error) {
	state := repositoryJson{paths: paths, dirty: dirty}
	if len(state.dirty) > 0 {
		return CorpusPin{}, 0, fmt.Errorf("repository dirty JSON: %s", strings.Join(state.dirty, ", "))
	}
	allowed := map[string]bool{}
	for _, item := range expected.Cases {
		allowed[item.Path] = true
	}
	seen, tracked := map[string]bool{}, map[string]bool{}
	var pinned []ComparisonCase
	for _, item := range cases {
		if seen[item.Name] {
			return CorpusPin{}, len(tracked), fmt.Errorf("duplicate corpus path: %s", item.Name)
		}
		seen[item.Name] = true
		if state.paths[item.Name] {
			tracked[item.Name] = true
			continue
		}
		group := CaseGroup(item.Name)
		if group == "cohere" || group == "TypeScript" || allowed[item.Name] {
			pinned = append(pinned, item)
			continue
		}
		return CorpusPin{}, len(tracked), fmt.Errorf("unexpected untracked JSON: %s", item.Name)
	}
	var missing []string
	for path := range state.paths {
		if !tracked[path] {
			missing = append(missing, path)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return CorpusPin{}, len(
			tracked,
		), fmt.Errorf("repository missing tracked JSON from walk: %s", strings.Join(missing, ", "))
	}
	pin := PinForCases(pinned)
	return pin, len(tracked), CorpusPinError(expected, pin)
}

// CorpusCases is shared with the parent json tests.
func CorpusCases(test *testing.T) []ComparisonCase {
	test.Helper()
	root, absolutePathError := filepath.Abs(repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	cases, pinnedCorpusFilesError := pinnedCorpusFiles(test, root)
	if pinnedCorpusFilesError != nil {
		test.Fatal(pinnedCorpusFilesError)
	}
	// Generated boundary cases exercise both filename-selected printers, including the extension's
	// JavaScript literal forms that a JSON.parse/JSON.stringify substitute would lose.
	generated := []string{
		"[]", "{}", "null", "true", "false", `{"a":1,"b":[2,3]}`,
		strings.Repeat("[", 500) + "0" + strings.Repeat("]", 500),
		"[" + strings.Repeat("1,", 4999) + "1]",
		`["\u0000","\uD800","\uD83D\uDE00","é😀","\\","\""]`,
		`[0,-0,1,-1,1.50,1E+03,1e-003,1e309,1e-400,9007199254740993]`,
		`[+1,.5,1.,0x1f,0o17,0b101,1_000,Infinity,NaN,undefined]`,
		"// leading\n{a:1,/* inside */b:[1,2,],}",
		`[1__0]`, `[1_]`, `[0x_1]`, `{"a":`, ``,
	}
	for index, text := range generated {
		for _, name := range []string{"probe.json", "package.json"} {
			cases = append(cases, ComparisonCase{fmt.Sprintf("generated/%d/%s", index, name), text})
		}
	}
	test.Logf("full corpus: %d cases before gate sampling", len(cases))
	verifyCorpusPin(test, cases)
	return cases
}
