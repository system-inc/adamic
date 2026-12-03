// adamic-stage1-progress inventories recorded stage 1 coverage without checking out branches.
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"os/exec"
	"path"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/system-inc/adamic/internal/toolchain"
)

type coverage struct {
	File         string
	Declarations []string
}
type slice struct {
	Directory    string
	Required     []string
	Coverage     []coverage
	Packages     []string
	Partial      []string
	NativePhrase string
	Note         string
}
type packageRow struct {
	Package     string   `json:"package"`
	GoLines     int      `json:"non_test_go_lines"`
	PortedLines int      `json:"credited_ported_lines"`
	Status      string   `json:"status"`
	Evidence    []string `json:"evidence,omitempty"`
}
type sliceRow struct {
	Directory  string `json:"directory"`
	Credited   bool   `json:"credited"`
	Note       string `json:"note"`
	GapSummary string `json:"gap_summary"`
}
type report struct {
	Ref        string       `json:"ref"`
	Commit     string       `json:"commit"`
	Cohere     string       `json:"cohere_commit"`
	Packages   []packageRow `json:"packages"`
	Slices     []sliceRow   `json:"slices"`
	External   []string     `json:"external_dependencies,omitempty"`
	Total      int          `json:"non_test_go_lines"`
	Ported     int          `json:"credited_ported_lines"`
	Percent    float64      `json:"ported_percent_lower_bound"`
	Complete   int          `json:"complete_packages"`
	Partial    int          `json:"partial_packages"`
	NotStarted int          `json:"not_started_packages"`
	marks      map[string]map[int]bool
	partial    map[string]bool
}
type inventory struct {
	sources  map[string][]byte
	lines    map[string]int
	packages map[string]int
}

func git(root string, arguments ...string) ([]byte, error) {
	command := toolchain.GitCommand(append([]string{"-C", root}, arguments...)...)
	output, outputError := command.Output()
	if outputError != nil {
		return nil, fmt.Errorf("git %s: %w", strings.Join(arguments, " "), outputError)
	}
	return output, nil
}
func physicalLines(source []byte) int {
	count := bytes.Count(source, []byte{'\n'})
	if len(source) > 0 && source[len(source)-1] != '\n' {
		count++
	}
	return count
}
func production(name string) bool {
	if !strings.HasPrefix(name, "internal/") || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if part == "testdata" || strings.HasPrefix(part, ".") {
			return false
		}
	}
	return true
}
func loadInventory(root, pin string) (*inventory, error) {
	tree, lsTreeError := git(root, "ls-tree", "-r", pin, "--", "internal")
	if lsTreeError != nil {
		return nil, lsTreeError
	}
	var names []string
	var hashes []string
	for _, line := range strings.Split(strings.TrimSpace(string(tree)), "\n") {
		fields := strings.SplitN(line, "\t", 2)
		if len(fields) != 2 || !production(fields[1]) {
			continue
		}
		metadata := strings.Fields(fields[0])
		if len(metadata) != 3 || metadata[1] != "blob" {
			continue
		}
		names = append(names, fields[1])
		hashes = append(hashes, metadata[2])
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("no cohere internal Go sources at %s", pin)
	}
	command := toolchain.GitCommand("-C", root, "cat-file", "--batch")
	command.Stdin = strings.NewReader(strings.Join(hashes, "\n") + "\n")
	output, catFileError := command.Output()
	if catFileError != nil {
		return nil, catFileError
	}
	reader := bufio.NewReader(bytes.NewReader(output))
	result := &inventory{sources: map[string][]byte{}, lines: map[string]int{}, packages: map[string]int{}}
	for _, name := range names {
		header, readHeaderError := reader.ReadString('\n')
		if readHeaderError != nil {
			return nil, readHeaderError
		}
		fields := strings.Fields(header)
		if len(fields) != 3 || fields[1] != "blob" {
			return nil, fmt.Errorf("invalid blob header %q", header)
		}
		size, sizeError := strconv.Atoi(fields[2])
		if sizeError != nil {
			return nil, sizeError
		}
		data := make([]byte, size+1)
		if _, readError := io.ReadFull(reader, data); readError != nil {
			return nil, readError
		}
		source := data[:size]
		result.sources[name] = source
		result.lines[name] = physicalLines(source)
		result.packages[path.Dir(name)] += result.lines[name]
	}
	return result, nil
}
func credit(source []byte, declarations []string) (map[int]bool, error) {
	marks := map[int]bool{}
	if len(declarations) == 0 {
		for index := 1; index <= physicalLines(source); index++ {
			marks[index] = true
		}
		return marks, nil
	}
	files := token.NewFileSet()
	file, parseFileError := parser.ParseFile(files, "coverage.go", source, parser.ParseComments)
	if parseFileError != nil {
		return nil, parseFileError
	}
	wanted := map[string]bool{}
	for _, name := range declarations {
		wanted[name] = false
	}
	for _, declaration := range file.Decls {
		function, ok := declaration.(*ast.FuncDecl)
		if !ok {
			continue
		}
		name := function.Name.Name
		if _, ok := wanted[name]; !ok {
			continue
		}
		if wanted[name] {
			return nil, fmt.Errorf("ambiguous declaration %s", name)
		}
		wanted[name] = true
		start := function.Pos()
		if function.Doc != nil {
			start = function.Doc.Pos()
		}
		for index := files.Position(start).Line; index <= files.Position(function.End()).Line; index++ {
			marks[index] = true
		}
	}
	for name, found := range wanted {
		if !found {
			return nil, fmt.Errorf("mapped declaration %s missing", name)
		}
	}
	return marks, nil
}
func blob(root, reference, name string) ([]byte, error) { return git(root, "show", reference+":"+name) }

// inventoryCache holds each cohere pin's inventory once it is read, so the references at one pin read it once.
type inventoryCache map[string]*inventory

// load is the inventory of cohere's sources at pin, read from root the first time it is asked for.
func (cache inventoryCache) load(root, pin string) (*inventory, error) {
	if cached := cache[pin]; cached != nil {
		return cached, nil
	}
	loaded, loadInventoryError := loadInventory(root, pin)
	if loadInventoryError != nil {
		return nil, loadInventoryError
	}
	cache[pin] = loaded
	return loaded, nil
}

func measure(root, reference string, cache inventoryCache) (*report, error) {
	commit, revParseError := git(root, "rev-parse", reference+"^{commit}")
	if revParseError != nil {
		return nil, revParseError
	}
	link, lsTreeError := git(root, "ls-tree", reference, "--", "cohere")
	if lsTreeError != nil {
		return nil, lsTreeError
	}
	fields := strings.Fields(string(link))
	if len(fields) != 4 || fields[1] != "commit" {
		return nil, fmt.Errorf("%s has no cohere gitlink", reference)
	}
	pin := fields[2]
	inv, loadError := cache.load(path.Join(root, "cohere"), pin)
	if loadError != nil {
		return nil, loadError
	}
	tree, lsStageError := git(root, "ls-tree", "-r", "--name-only", reference, "--", "stage1")
	if lsStageError != nil {
		return nil, lsStageError
	}
	present := map[string]bool{}
	directories := map[string]bool{}
	for _, name := range strings.Split(strings.TrimSpace(string(tree)), "\n") {
		present[name] = true
		if strings.HasPrefix(name, "stage1/cohere/") {
			parts := strings.Split(name, "/")
			if len(parts) >= 4 {
				directories[parts[2]] = true
			}
		}
	}
	result := &report{
		Ref:     reference,
		Commit:  strings.TrimSpace(string(commit)),
		Cohere:  pin,
		marks:   map[string]map[int]bool{},
		partial: map[string]bool{},
	}
	evidence := map[string][]string{}
	known := map[string]bool{}
	for _, spec := range slices {
		known[spec.Directory] = true
		if !directories[spec.Directory] {
			continue
		}
		directory := "stage1/cohere/" + spec.Directory
		gaps, blobError := blob(root, reference, directory+"/GAPS.md")
		if blobError != nil {
			return nil, fmt.Errorf("slice %s needs GAPS.md: %w", directory, blobError)
		}
		active := true
		for _, required := range spec.Required {
			if !present[directory+"/"+required] {
				active = false
			}
		}
		if spec.NativePhrase != "" && !strings.Contains(string(gaps), spec.NativePhrase) {
			active = false
		}
		result.Slices = append(result.Slices, sliceRow{directory, active, spec.Note, firstParagraph(string(gaps))})
		for _, packagePath := range spec.Packages {
			if _, ok := inv.packages[packagePath]; !ok {
				return nil, fmt.Errorf("mapped package %s absent", packagePath)
			}
			evidence[packagePath] = appendUnique(evidence[packagePath], directory+"/GAPS.md")
			if !active {
				result.partial[packagePath] = true
			}
		}
		for _, item := range spec.Coverage {
			packagePath := path.Dir(item.File)
			if _, ok := inv.packages[packagePath]; !ok {
				return nil, fmt.Errorf("mapped package %s absent", packagePath)
			}
			evidence[packagePath] = appendUnique(evidence[packagePath], directory+"/GAPS.md")
			if !active {
				result.partial[packagePath] = true
			}
		}
		if !active {
			continue
		}
		for _, packagePath := range spec.Partial {
			result.partial[packagePath] = true
		}
		for _, item := range spec.Coverage {
			source, ok := inv.sources[item.File]
			if !ok {
				return nil, fmt.Errorf("mapped source %s absent", item.File)
			}
			marks, creditError := credit(source, item.Declarations)
			if creditError != nil {
				return nil, fmt.Errorf("%s: %w", item.File, creditError)
			}
			if result.marks[item.File] == nil {
				result.marks[item.File] = map[int]bool{}
			}
			for line := range marks {
				result.marks[item.File][line] = true
			}
			packagePath := path.Dir(item.File)
			evidence[packagePath] = appendUnique(evidence[packagePath], directory+"/GAPS.md")
		}
	}
	for directory := range directories {
		if !known[directory] {
			return nil, fmt.Errorf(
				"unmapped stage1/cohere/%s: add reviewed source coverage before reporting",
				directory,
			)
		}
	}
	for _, name := range []string{"scanner", "parser"} {
		directory := "stage1/typescript/" + name
		if present[directory+"/GAPS.md"] {
			gaps, blobError := blob(root, reference, directory+"/GAPS.md")
			if blobError != nil {
				return nil, blobError
			}
			result.External = append(
				result.External,
				directory+": "+firstParagraph(string(gaps))+" (outside cohere/internal denominator)",
			)
		}
	}
	for packagePath, total := range inv.packages {
		row := packageRow{Package: packagePath, GoLines: total, Evidence: evidence[packagePath], Status: "not started"}
		for file, marks := range result.marks {
			if path.Dir(file) == packagePath {
				row.PortedLines += len(marks)
			}
		}
		if len(row.Evidence) > 0 {
			row.Status = "partly ported"
		}
		if row.PortedLines == total && !result.partial[packagePath] {
			row.Status = "ported and held byte-identical"
		}
		result.Packages = append(result.Packages, row)
	}
	result.finish()
	return result, nil
}

// finish sorts the report's packages and totals their lines and statuses.
func (result *report) finish() {
	sort.Slice(
		result.Packages,
		func(left, right int) bool { return result.Packages[left].Package < result.Packages[right].Package },
	)
	for _, row := range result.Packages {
		result.Total += row.GoLines
		result.Ported += row.PortedLines
		switch row.Status {
		case "not started":
			result.NotStarted++
		case "partly ported":
			result.Partial++
		default:
			result.Complete++
		}
	}
	if result.Total > 0 {
		result.Percent = 100 * float64(result.Ported) / float64(result.Total)
	}
}

// This is an evidence union, not a merge or a new executable composition.
func union(reports []*report) (*report, error) {
	first := reports[0]
	result := &report{
		Ref:     "main + pending evidence union (not a merge)",
		Commit:  first.Commit,
		Cohere:  first.Cohere,
		marks:   map[string]map[int]bool{},
		partial: map[string]bool{},
	}
	rows := map[string]*packageRow{}
	for _, report := range reports {
		if report.Cohere != first.Cohere {
			return nil, fmt.Errorf("cannot union different cohere pins")
		}
		for file, marks := range report.marks {
			if result.marks[file] == nil {
				result.marks[file] = map[int]bool{}
			}
			for line := range marks {
				result.marks[file][line] = true
			}
		}
		for packagePath, partial := range report.partial {
			if partial {
				result.partial[packagePath] = true
			}
		}
		for _, row := range report.Packages {
			saved := rows[row.Package]
			if saved == nil {
				saved = &packageRow{Package: row.Package, GoLines: row.GoLines}
				rows[row.Package] = saved
			}
			for _, evidence := range row.Evidence {
				saved.Evidence = appendUnique(saved.Evidence, report.Ref+":"+evidence)
			}
		}
	}
	for packagePath, row := range rows {
		for file, marks := range result.marks {
			if path.Dir(file) == packagePath {
				row.PortedLines += len(marks)
			}
		}
		row.Status = "not started"
		if len(row.Evidence) > 0 {
			row.Status = "partly ported"
		}
		if row.PortedLines == row.GoLines && !result.partial[packagePath] {
			row.Status = "ported and held byte-identical"
		}
		result.Packages = append(result.Packages, *row)
	}
	result.finish()
	return result, nil
}

func firstParagraph(text string) string {
	lines := strings.Split(text, "\n")
	var paragraph []string
	started := false
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if !started && (line == "" || strings.HasPrefix(line, "#")) {
			continue
		}
		if line == "" {
			break
		}
		started = true
		paragraph = append(paragraph, line)
	}
	return strings.Join(paragraph, " ")
}
func appendUnique(items []string, item string) []string {
	for _, existing := range items {
		if existing == item {
			return items
		}
	}
	return append(items, item)
}
func pending(root string) ([]string, []string, error) {
	output, gitError := git(root, "for-each-ref", "--format=%(refname:short)", "refs/remotes/origin")
	if gitError != nil {
		return nil, nil, gitError
	}
	var refs []string
	var integrated []string
	for _, reference := range strings.Fields(string(output)) {
		if !strings.HasPrefix(reference, "origin/codex/stage1-") && reference != "origin/codex/typescript-scanner" {
			continue
		}
		command := toolchain.GitCommand("-C", root, "merge-base", "--is-ancestor", reference, "origin/main")
		runError := command.Run()
		if runError == nil {
			integrated = append(integrated, reference)
		} else if exit, ok := runError.(*exec.ExitError); ok && exit.ExitCode() == 1 {
			refs = append(refs, reference)
		} else {
			return nil, nil, runError
		}
	}
	return refs, integrated, nil
}
func main() {
	root := flag.String("repo", ".", "Adamic repository with initialized cohere submodule")
	reference := flag.String("ref", "HEAD", "Git snapshot to inventory")
	branches := flag.Bool(
		"pending",
		false,
		"inventory origin/main and every unintegrated fetched stage 1/scanner branch",
	)
	asJson := flag.Bool("json", false, "write complete machine-readable reports")
	flag.Parse()
	refs := []string{*reference}
	var integrated []string
	if *branches {
		pendingRefs, already, pendingError := pending(*root)
		if pendingError != nil {
			fail(pendingError)
		}
		integrated = already
		refs = append([]string{"origin/main"}, pendingRefs...)
	}
	var reports []*report
	cache := inventoryCache{}
	for _, reference := range refs {
		report, measureError := measure(*root, reference, cache)
		if measureError != nil {
			fail(measureError)
		}
		reports = append(reports, report)
	}
	if *branches {
		combined, unionError := union(reports)
		if unionError != nil {
			fail(unionError)
		}
		reports = append(reports, combined)
	}
	if *asJson {
		encoder := json.NewEncoder(os.Stdout)
		encoder.SetIndent("", "  ")
		if encodeError := encoder.Encode(struct {
			Reports    []*report `json:"reports"`
			Integrated []string  `json:"already_integrated,omitempty"`
		}{reports, integrated}); encodeError != nil {
			fail(encodeError)
		}
		return
	}
	text, textError := reportText(reports, integrated)
	if textError != nil {
		fail(textError)
	}
	if _, writeError := os.Stdout.WriteString(text); writeError != nil {
		fail(fmt.Errorf("writing the reports: %w", writeError))
	}
}

// reportText is the reports as a person reads them: each package's lines in a table, then the totals, the slices
// credited and the dependencies outside the denominator, and last the branches already integrated.
func reportText(reports []*report, integrated []string) (string, error) {
	var text bytes.Buffer
	for _, report := range reports {
		fmt.Fprintf(&text, "\n%s %s | cohere %s\n", report.Ref, report.Commit, report.Cohere)
		var rows strings.Builder
		rows.WriteString("GO LINES\tPORTED\tSTATUS\tPACKAGE\tEVIDENCE\n")
		for _, row := range report.Packages {
			fmt.Fprintf(&rows, "%d\t%d\t%s\t%s", row.GoLines, row.PortedLines, row.Status, row.Package)
			if len(row.Evidence) != 0 {
				fmt.Fprintf(&rows, "\t%s", strings.Join(row.Evidence, ", "))
			}
			rows.WriteString("\n")
		}
		writer := tabwriter.NewWriter(&text, 0, 4, 2, ' ', 0)
		if _, writeError := writer.Write([]byte(rows.String())); writeError != nil {
			return "", fmt.Errorf("aligning the packages of %s: %w", report.Ref, writeError)
		}
		if flushError := writer.Flush(); flushError != nil {
			return "", fmt.Errorf("aligning the packages of %s: %w", report.Ref, flushError)
		}
		fmt.Fprintf(
			&text,
			"TOTAL %d/%d Go lines = %.4f%% conservative credited coverage; %d complete, %d partial, %d not started packages\n",
			report.Ported,
			report.Total,
			report.Percent,
			report.Complete,
			report.Partial,
			report.NotStarted,
		)
		for _, slice := range report.Slices {
			fmt.Fprintf(
				&text,
				"SCOPE %s credited=%t: %s | GAPS: %s\n",
				slice.Directory,
				slice.Credited,
				slice.Note,
				slice.GapSummary,
			)
		}
		for _, dependency := range report.External {
			fmt.Fprintln(&text, "EXTERNAL", dependency)
		}
	}
	if len(integrated) > 0 {
		fmt.Fprintln(&text, "\nAlready integrated:", strings.Join(integrated, ", "))
	}
	return text.String(), nil
}

func fail(sourceError error) {
	// Ignored: a failed write leaves nowhere to say why, and the exit status below already says the run failed.
	fmt.Fprintln(os.Stderr, "adamic-stage1-progress:", sourceError)
	os.Exit(1)
}
