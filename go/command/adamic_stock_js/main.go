// Command adamic_stock_js says whether each stage 3 adapter leaves tsc's emitted JavaScript as stock's: in an
// adapted tree adamic/language/apply.py wrote, it transpiles every TypeScript source an adapter changes under src/, as
// it was before the adapter (refs/stage3/<adapter>-before) and after it (-after), with tsc's own transpiler and the
// tree's compiler options, and compares the two by meaning, their trees as tsc's parser reads them. An adapter whose
// emit means the same changes tsc's types alone.
//
//	python3 adamic/language/apply.py <tree>
//	go run ./go/command/adamic_stock_js --tree <tree> [--type-only] [--json] [<adapter>...]
//
// With no adapter named it judges every adapter under adamic/language/adapt, and with --type-only only those whose
// `LEDGER.md` says they are type-only. It prints a line for each adapter, `IDENTICAL` or `DIFFERENT` with every place
// its JavaScript differs, then a summary, or with --json one object holding the same, for verify's Adaptation step to
// read. It exits 0 when every adapter it judged is identical, 1 when one isn't, and 2 when it judged nothing: an
// argument or a tree it can't read, or a transpiler that failed.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/system-inc/adamic/go/command/steward/adaptation"
	"github.com/system-inc/adamic/go/command/steward/renames"
	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// refusedExitCode is the exit of a run that judged nothing.
const refusedExitCode = 2

// The files the tool's scratch directory holds while Node runs, each removed by its name.
var scratchFiles = []string{"transpile.cjs", "sources.json", "pairs.json"}

func main() {
	os.Exit(run(os.Args[1:], ".", os.Stdout, os.Stderr))
}

// run is the command over arguments in the repository at root, its verdicts on output and its refusal on
// standardError.
func run(arguments []string, root string, output io.Writer, standardError io.Writer) int {
	flags := flag.NewFlagSet("adamic_stock_js", flag.ContinueOnError)
	flags.SetOutput(standardError)
	tree := flags.String("tree", "",
		"an adapted tree adamic/language/apply.py wrote, holding refs/stage3/<adapter>-before and -after")
	typeOnly := flags.Bool("type-only", false, "judge only the adapters whose LEDGER.md says they are type-only")
	asJson := flags.Bool("json", false, "print the verdicts as one JSON object")
	if parseError := flags.Parse(arguments); parseError != nil {
		return refusedExitCode
	}
	refuse := func(problem error) int {
		// Ignored: the exit code already reports the refusal, and the error stream is the only place left to say why.
		fmt.Fprintf(standardError, "adamic_stock_js: refused: %v\n", problem)
		return refusedExitCode
	}
	if *tree == "" {
		return refuse(
			fmt.Errorf("--tree names no adapted tree; write one with python3 adamic/language/apply.py <tree>"),
		)
	}
	absoluteRoot, rootError := filepath.Abs(root)
	if rootError != nil {
		return refuse(rootError)
	}
	adapters, adaptersError := selectAdapters(absoluteRoot, flags.Args(), *typeOnly)
	if adaptersError != nil {
		return refuse(adaptersError)
	}
	scratch, scratchError := os.MkdirTemp("", "adamic-stock-js-")
	if scratchError != nil {
		return refuse(scratchError)
	}
	defer removeScratch(scratch, standardError)
	absoluteTree, absoluteError := filepath.Abs(*tree)
	if absoluteError != nil {
		return refuse(absoluteError)
	}
	version := ""
	began := time.Now()
	git := renames.CommandGit(absoluteTree, toolchain.GitEnvironment())
	script := processNodeScript(absoluteRoot, scratch)
	verdicts, transpiled, judgeError := judgeAdapters(git, adapters,
		nodeTranspiler(script, absoluteTree, func(said string) { version = said }), nodeComparer(script))
	if judgeError != nil {
		return refuse(judgeError)
	}
	different := 0
	var text strings.Builder
	records := make([]verdictRecord, 0, len(verdicts))
	for _, verdict := range verdicts {
		text.WriteString(verdict.line() + "\n")
		records = append(records, verdict.record())
		if !verdict.identical() {
			different++
		}
	}
	fmt.Fprintf(&text, "stock-js: %d adapters, %d identical, %d different; %d files transpiled with typescript %s "+
		"in %.1f s\n", len(verdicts), len(verdicts)-different, different, transpiled, version,
		time.Since(began).Seconds())
	if *asJson {
		encoded, encodeError := json.Marshal(verdictsRecord{TypeScript: version, Transpiled: transpiled,
			Adapters: records})
		if encodeError != nil {
			return refuse(encodeError)
		}
		text.Reset()
		text.Write(encoded)
		text.WriteString("\n")
	}
	if _, writeError := io.WriteString(output, text.String()); writeError != nil {
		return refuse(writeError)
	}
	if different > 0 {
		return 1
	}
	return 0
}

// selectAdapters are the adapters to judge, by their directories' names, in order: those named, each held to a
// directory under adamic/language/adapt; with none named, every directory there, or with typeOnly the ones whose
// `LEDGER.md` says they are type-only (adaptation.TypeOnly).
func selectAdapters(root string, named []string, typeOnly bool) ([]string, error) {
	directory := filepath.Join(root, filepath.FromSlash(adaptation.AdaptersDirectory))
	entries, readError := os.ReadDir(directory)
	if readError != nil {
		return nil, readError
	}
	var every []string
	for _, entry := range entries {
		if entry.IsDir() {
			every = append(every, entry.Name())
		}
	}
	if len(named) > 0 {
		for _, name := range named {
			if !slices.Contains(every, name) {
				return nil, fmt.Errorf("%s names no adapter under %s", name, adaptation.AdaptersDirectory)
			}
		}
		return named, nil
	}
	if !typeOnly {
		return every, nil
	}
	var chosen []string
	for _, name := range every {
		ledger, ledgerError := os.ReadFile(filepath.Join(directory, name, "LEDGER.md"))
		if ledgerError != nil && !errors.Is(ledgerError, fs.ErrNotExist) {
			return nil, ledgerError
		}
		if adaptation.TypeOnly(ledger) {
			chosen = append(chosen, name)
		}
	}
	return chosen, nil
}

// removeScratch removes the files Node's run wrote into scratch, each by its name, and then scratch. One it can't
// remove is said on said, since a file left in the temporary directory changes no verdict.
func removeScratch(scratch string, said io.Writer) {
	for _, name := range scratchFiles {
		file := filepath.Join(scratch, name)
		if removeError := os.Remove(file); removeError != nil && !errors.Is(removeError, fs.ErrNotExist) {
			// Ignored: a word that can't be written loses only what a person reads.
			fmt.Fprintf(said, "adamic_stock_js: the scratch file %s stays: %v\n", file, removeError)
		}
	}
	if removeError := os.Remove(scratch); removeError != nil {
		// Ignored: a word that can't be written loses only what a person reads.
		fmt.Fprintf(said, "adamic_stock_js: the scratch directory %s stays: %v\n", scratch, removeError)
	}
}
