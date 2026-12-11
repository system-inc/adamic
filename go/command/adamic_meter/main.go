// Command adamic-meter measures the distance between ordinary TypeScript and stage 0.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/lower"
)

type finding struct {
	Kind     string   `json:"kind"`
	Reason   string   `json:"reason"`
	Count    int      `json:"count"`
	Files    []string `json:"files"`
	Example  string   `json:"example"`
	fileSeen map[string]bool
}

type report struct {
	Root                  string       `json:"root"`
	FilesExamined         int          `json:"files_examined"`
	JavaScriptSkipped     int          `json:"javascript_files_skipped"`
	FilesReachingLowering int          `json:"files_reaching_lowering"`
	Reasons               []*finding   `json:"reasons"`
	Adaptations           []adaptation `json:"adaptations,omitempty"`
}

type adaptation struct {
	Rewrite             string `json:"rewrite"`
	Removed             int    `json:"diagnostics_removed"`
	DeclarationsChanged int    `json:"declarations_changed,omitempty"`
	FunctionsChanged    int    `json:"functions_changed,omitempty"`
}

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(arguments []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("adamic-meter", flag.ContinueOnError)
	flags.SetOutput(stderr)
	asJson := flags.Bool("json", false, "write JSON")
	adapt := flags.Bool("adapt", false, "apply semantics-preserving rewrites in memory")
	if parseError := flags.Parse(arguments); parseError != nil {
		return 2
	}
	if flags.NArg() != 1 {
		// Ignored: exit 2 already reports the usage error, and stderr is the only place left to say more.
		fmt.Fprintln(stderr, "usage: adamic-meter [--adapt] [--json] <directory>")
		return 2
	}
	report, measureError := measure(flags.Arg(0), *adapt)
	if measureError != nil {
		// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintf(stderr, "adamic-meter: %v\n", measureError)
		return 1
	}
	if *asJson {
		encoder := json.NewEncoder(stdout)
		encoder.SetIndent("", "  ")
		if encodeError := encoder.Encode(report); encodeError != nil {
			// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
			fmt.Fprintf(stderr, "adamic-meter: writing JSON: %v\n", encodeError)
			return 1
		}
		return 0
	}
	// The table is composed whole and written once, so a write that doesn't land is one error to report.
	var table strings.Builder
	table.WriteString("COUNT  FILES  KIND        REASON  EXAMPLE\n")
	for _, reason := range report.Reasons {
		fmt.Fprintf(
			&table,
			"%5d  %5d  %-10s  %s  %s\n",
			reason.Count,
			len(reason.Files),
			reason.Kind,
			reason.Reason,
			reason.Example,
		)
	}
	for _, adapted := range report.Adaptations {
		fmt.Fprintf(&table, "adapted: %s removed %d diagnostics\n", adapted.Rewrite, adapted.Removed)
	}
	fmt.Fprintf(&table, "\n%d TypeScript files examined", report.FilesExamined)
	if report.JavaScriptSkipped != 0 {
		fmt.Fprintf(&table, "; %d JavaScript files skipped (stage 0 accepts only .ts and .a)", report.JavaScriptSkipped)
	}
	fmt.Fprintf(&table, "; %d entries reached lowering\n", report.FilesReachingLowering)
	if _, writeError := io.WriteString(stdout, table.String()); writeError != nil {
		// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintf(stderr, "adamic-meter: writing the table: %v\n", writeError)
		return 1
	}
	return 0
}

var checkerDiagnostic = regexp.MustCompile(`^([^\n]*?): error TS([0-9]+):`)
var typeOnlyDiagnostic = regexp.MustCompile(`^([^\n]+):([0-9]+):([0-9]+): error TS1484: '([^']+)'`)

func measure(root string, adapt bool) (*report, error) {
	absolute, absolutePathError := filepath.Abs(root)
	if absolutePathError != nil {
		return nil, absolutePathError
	}
	info, statError := os.Stat(absolute)
	if statError != nil {
		return nil, statError
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s is not a directory", root)
	}
	result := &report{Root: filepath.ToSlash(absolute)}
	byReason := make(map[string]*finding)
	var paths []string
	walkError := filepath.WalkDir(absolute, func(path string, entry os.DirEntry, pathError error) error {
		if pathError != nil {
			return pathError
		}
		if entry.IsDir() {
			return nil
		}
		extension := strings.ToLower(filepath.Ext(path))
		if extension == ".js" || extension == ".jsx" {
			result.JavaScriptSkipped++
			return nil
		}
		if extension != ".ts" && extension != ".a" {
			return nil
		}
		result.FilesExamined++
		paths = append(paths, path)
		return nil
	})
	if walkError != nil {
		return nil, walkError
	}
	add := func(path string, observations []observation) {
		for _, observation := range observations {
			key := observation.Kind + "\x00" + observation.Reason
			existing := byReason[key]
			if existing == nil {
				existing = &finding{
					Kind:     observation.Kind,
					Reason:   observation.Reason,
					Example:  relative(absolute, observation.Example),
					fileSeen: make(map[string]bool),
				}
				byReason[key] = existing
			}
			existing.Count++
			file := relative(absolute, path)
			if !existing.fileSeen[file] {
				existing.fileSeen[file] = true
				existing.Files = append(existing.Files, file)
			}
		}
	}
	// Checking all roots together is both truer to a codebase and much faster than rebuilding the
	// TypeScript program once per file. If it checks, lowering still runs once per possible entry,
	// because stage 0 deliberately accepts exactly one entry root.
	if len(paths) != 0 {
		loader := load.Load
		var overlay map[string]string
		baseline, baselineError := load.Load(paths)
		_ = baseline
		if adapt {
			var adaptationsError error
			overlay, result.Adaptations, adaptationsError = adaptations(paths, baselineError)
			if adaptationsError != nil {
				return nil, adaptationsError
			}
			loader = func(paths []string) (*load.Program, error) { return load.LoadOverlay(paths, overlay) }
		}
		if _, loadError := loader(paths); loadError != nil {
			var checkError *load.CheckError
			if errors.As(loadError, &checkError) {
				diagnosed := make(map[string]bool)
				for _, diagnostic := range checkError.Diagnostics {
					match := checkerDiagnostic.FindStringSubmatch(diagnostic)
					if match == nil {
						add(paths[0], []observation{{"type", "TypeScript diagnostic", diagnostic}})
						continue
					}
					file := diagnosticFile(match[1])
					diagnosed[filepath.Clean(file)] = true
					add(file, []observation{{typescriptCategory(match[2]), "TypeScript TS" + match[2], match[1]}})
				}
				if adapt {
					for _, path := range paths {
						if diagnosed[filepath.Clean(path)] {
							continue
						}
						observations, reached := inspect(path, overlay)
						if reached {
							result.FilesReachingLowering++
						}
						for _, found := range observations {
							if found.Kind == "Refused" || found.Kind == "NotYet" {
								add(path, []observation{found})
							}
						}
					}
				}
			} else {
				add(paths[0], []observation{{"load", normalize(loadError.Error()), paths[0]}})
			}
		} else {
			for _, path := range paths {
				observations, reached := inspect(path, overlay)
				if reached {
					result.FilesReachingLowering++
				}
				add(path, observations)
			}
		}
	}
	for _, item := range byReason {
		sort.Strings(item.Files)
		item.fileSeen = nil
		result.Reasons = append(result.Reasons, item)
	}
	sort.Slice(result.Reasons, func(left, right int) bool {
		if result.Reasons[left].Count != result.Reasons[right].Count {
			return result.Reasons[left].Count > result.Reasons[right].Count
		}
		if result.Reasons[left].Kind != result.Reasons[right].Kind {
			return result.Reasons[left].Kind < result.Reasons[right].Kind
		}
		return result.Reasons[left].Reason < result.Reasons[right].Reason
	})
	return result, nil
}

var (
	location = regexp.MustCompile(`(?:[A-Za-z]:)?[^:\n]+:[0-9]+:[0-9]+`)
	quoted   = regexp.MustCompile("(?:'[^']*'|\"[^\"]*\"|`[^`]*`)")
	typeText = regexp.MustCompile(`\b(?:of type|typed|as) [^,;()]+`)
)

func diagnosticFile(where string) string {
	if match := location.FindString(where); match != "" {
		return match[:strings.LastIndex(match, ":")][:strings.LastIndex(match[:strings.LastIndex(match, ":")], ":")]
	}
	return where
}

type observation struct{ Kind, Reason, Example string }

type sourceEdit struct {
	line, column int
}

func adaptations(paths []string, baselineError error) (map[string]string, []adaptation, error) {
	overlay, rewrites, importAdaptationsError := importAdaptations(paths, baselineError)
	if importAdaptationsError != nil {
		return nil, nil, importAdaptationsError
	}
	_, before := load.LoadOverlay(paths, overlay)
	initial := optionalDiagnosticCount(before)
	changed := 0
	for {
		var count int
		var optionalAdaptationsError error
		overlay, count, optionalAdaptationsError = optionalAdaptations(paths, overlay, before)
		if optionalAdaptationsError != nil {
			return nil, nil, optionalAdaptationsError
		}
		if count == 0 {
			break
		}
		changed += count
		_, before = load.LoadOverlay(paths, overlay)
	}
	if changed != 0 {
		rewrites = append(rewrites, adaptation{
			Rewrite:             optionalRewrite,
			Removed:             initial - optionalDiagnosticCount(before),
			DeclarationsChanged: changed,
		})
	}
	initialReturns := diagnosticCount(before, "7030")
	overlay, changed, returnAdaptationsError := returnAdaptations(paths, overlay, before)
	if returnAdaptationsError != nil {
		return nil, nil, returnAdaptationsError
	}
	if changed != 0 {
		_, after := load.LoadOverlay(paths, overlay)
		rewrites = append(rewrites, adaptation{
			Rewrite:          returnRewrite,
			Removed:          initialReturns - diagnosticCount(after, "7030"),
			FunctionsChanged: changed,
		})
	}
	return overlay, rewrites, nil
}

func optionalDiagnosticCount(sourceError error) int {
	return diagnosticCount(sourceError, "2412") +
		diagnosticCount(sourceError, "2375") +
		diagnosticCount(sourceError, "2379")
}

func importAdaptations(paths []string, baselineError error) (map[string]string, []adaptation, error) {
	var checkError *load.CheckError
	if !errors.As(baselineError, &checkError) {
		return nil, nil, nil
	}
	edits := make(map[string][]sourceEdit)
	for _, diagnostic := range checkError.Diagnostics {
		match := typeOnlyDiagnostic.FindStringSubmatch(diagnostic)
		if match == nil {
			continue
		}
		line, lineError := strconv.Atoi(match[2])
		if lineError != nil {
			return nil, nil, fmt.Errorf("reading TS1484's line in %q: %w", diagnostic, lineError)
		}
		column, columnError := strconv.Atoi(match[3])
		if columnError != nil {
			return nil, nil, fmt.Errorf("reading TS1484's column in %q: %w", diagnostic, columnError)
		}
		edits[match[1]] = append(edits[match[1]], sourceEdit{line, column})
	}
	overlay := make(map[string]string, len(edits))
	for path, fileEdits := range edits {
		source, readError := os.ReadFile(path)
		if readError != nil {
			return nil, nil, fmt.Errorf("reading %s to adapt it: %w", path, readError)
		}
		lines := strings.Split(string(source), "\n")
		sort.Slice(fileEdits, func(left, right int) bool {
			if fileEdits[left].line != fileEdits[right].line {
				return fileEdits[left].line > fileEdits[right].line
			}
			return fileEdits[left].column > fileEdits[right].column
		})
		for _, edit := range fileEdits {
			if edit.line < 1 || edit.line > len(lines) || edit.column < 1 || edit.column > len(lines[edit.line-1])+1 {
				return nil, nil, fmt.Errorf("TS1484 gave an invalid position in %s:%d:%d", path, edit.line, edit.column)
			}
			line := lines[edit.line-1]
			at := edit.column - 1
			line = line[:at] + "type " + line[at:]
			lines[edit.line-1] = line
		}
		overlay[path] = strings.Join(lines, "\n")
	}
	if len(edits) == 0 {
		return overlay, nil, nil
	}
	_, adaptedError := load.LoadOverlay(paths, overlay)
	remaining := diagnosticCount(adaptedError, "1484")
	return overlay, []adaptation{
		{Rewrite: "type-only imports (TS1484)", Removed: diagnosticCount(baselineError, "1484") - remaining},
	}, nil
}

func diagnosticCount(sourceError error, code string) int {
	var checkError *load.CheckError
	if !errors.As(sourceError, &checkError) {
		return 0
	}
	count := 0
	needle := "error TS" + code + ":"
	for _, diagnostic := range checkError.Diagnostics {
		if strings.Contains(diagnostic, needle) {
			count++
		}
	}
	return count
}

func inspect(path string, overlay map[string]string) ([]observation, bool) {
	program, loadOverlayError := load.LoadOverlay([]string{path}, overlay)
	if loadOverlayError != nil {
		var checkError *load.CheckError
		if !errors.As(loadOverlayError, &checkError) {
			return []observation{{"load", normalize(loadOverlayError.Error()), path}}, false
		}
		observations := make([]observation, 0, len(checkError.Diagnostics))
		for _, diagnostic := range checkError.Diagnostics {
			match := checkerDiagnostic.FindStringSubmatch(diagnostic)
			if match == nil {
				observations = append(observations, observation{"type", "TypeScript diagnostic", diagnostic})
			} else {
				observations = append(
					observations,
					observation{typescriptCategory(match[2]), "TypeScript TS" + match[2], match[1]},
				)
			}
		}
		return observations, false
	}
	_, lowerError := lower.Lower(context.Background(), program)
	if lowerError == nil {
		return nil, true
	}
	var refused *lower.Refused
	if errors.As(lowerError, &refused) {
		return []observation{{"Refused", normalize(refused.What), refused.Where}}, true
	}
	var notYet *lower.NotYet
	if errors.As(lowerError, &notYet) {
		return []observation{{"NotYet", normalize(notYet.What), notYet.Where}}, true
	}
	return []observation{{"lower", normalize(lowerError.Error()), path}}, true
}

// TypeScript assigns its basic parser diagnostics to the low 1xxx range (and JSX parser diagnostics
// to 17xxx). Later 1xxx codes include option-driven type diagnostics such as TS1484.
// Keeping the code in the reason makes the grouping exact even as TypeScript changes its wording.
func typescriptCategory(text string) string {
	if text == "1484" {
		return "mechanical"
	}
	code, parseError := strconv.Atoi(text)
	if parseError != nil {
		// text is the checker's digits, so the only failure is a code too long for an int, which is past both
		// parser ranges below: a type diagnostic, as every code outside them is.
		return "type"
	}
	if code >= 1000 && code < 1200 || code >= 17000 && code < 18000 {
		return "parse"
	}
	return "type"
}

func normalize(message string) string {
	normalized := location.ReplaceAllString(message, "<location>")
	normalized = quoted.ReplaceAllString(normalized, "<name>")
	normalized = typeText.ReplaceAllString(normalized, "of type <type>")
	if index := strings.Index(normalized, "("); index >= 0 {
		normalized = normalized[:index]
	}
	return strings.Join(strings.Fields(normalized), " ")
}

func relative(root, path string) string {
	if rel, relativePathError := filepath.Rel(
		root,
		path,
	); relativePathError == nil && rel != "." && !strings.HasPrefix(rel, "..") {
		return filepath.ToSlash(rel)
	}
	return filepath.ToSlash(path)
}
