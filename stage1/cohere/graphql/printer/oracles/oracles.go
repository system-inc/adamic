// Package oracles owns GraphQL printer Go reference products without linking the compiler.
// Owner TestMain keeps relative paths rooted in the parent printer package.
package oracles

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"github.com/system-inc/adamic/internal/build_cache"
	"github.com/system-inc/adamic/internal/child_guard"
	"github.com/system-inc/adamic/internal/corpus_files"
	"github.com/system-inc/adamic/internal/toolchain"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

const repository = "../../../.."

var oracleProducer bool

// EnableProduction permits recipes only in the owner's test binary.
func EnableProduction() { oracleProducer = true }

var printerOracleOnce sync.Once
var printerOraclePath string

func Printer(test *testing.T) string {
	test.Helper()
	printerOracleOnce.Do(func() {
		root, absolutePathError := filepath.Abs(repository)
		if absolutePathError != nil {
			test.Fatal(absolutePathError)
		}
		side, absolutePathError := filepath.Abs("testdata/cohere_side_test.go")
		if absolutePathError != nil {
			test.Fatal(absolutePathError)
		}
		generator, absolutePathError := filepath.Abs("../testdata/cohere_side_test.go")
		if absolutePathError != nil {
			test.Fatal(absolutePathError)
		}
		cohere := filepath.Join(root, "cohere")
		overlay, encodeError := json.Marshal(map[string]any{"Replace": map[string]string{
			cohere + "/internal/format/graphql/adamic_printer_test.go":   side,
			cohere + "/internal/format/graphql/adamic_generator_test.go": generator,
		}})
		if encodeError != nil {
			test.Fatal(encodeError)
		}
		// The overlay names this checkout's paths: it keys and builds the product and is never part of it (#tqrqx60).
		path := filepath.Join(test.TempDir(), "overlay.json")
		if writeError := os.WriteFile(path, overlay, 0o644); writeError != nil {
			test.Fatal(writeError)
		}
		// Each corpus keys the owner-suffixed binary by its name and bytes.
		const output = "oracle-oracle-owner-v1"
		arguments := []string{"-overlay=" + path}
		if oracleProducer {
			printerOraclePath = build_cache.GoTest(test, "cohere", output, "./internal/format/graphql", arguments)
		} else {
			inputs, goTestInputsError := build_cache.GoTestInputs(
				"cohere",
				output,
				"./internal/format/graphql",
				arguments,
				nil,
			)
			if goTestInputsError != nil {
				test.Fatal(goTestInputsError)
			}
			product := build_cache.BuiltElsewhere(
				test,
				output,
				inputs,
				"stage1/cohere/graphql/printer/oracles TestProduct_GraphQlPrinterGoOracle",
				func(string) error { return fmt.Errorf("settle the Go printer owner first") },
			)
			printerOraclePath = filepath.Join(product, output)
		}
	})
	// A build that failed inside the Once leaves the path empty for every later caller in this process.
	// Say so, rather than running an empty command.
	if printerOraclePath == "" {
		test.Fatal(
			"Go GraphQL printer oracle unavailable: its build failed earlier in this process (see that test's log)",
		)
	}
	return printerOraclePath
}

// printerCorpora holds each mode's corpus once per process: the as-Go, mutant, preflight and whitespace tests all read
// the same Go oracle's answers, so a process runs the git checks, hashes the oracle and looks the product up once per
// mode rather than once per caller (about 30 calls in a package run).
var printerCorpora sync.Map

type printerCorpus struct {
	once              sync.Once
	path, want, kinds string
}

var printerGeneratedSums sync.Map

var printerUpstream struct {
	once    sync.Once
	checked bool
}

// printerCases is one mode's corpus: the cases file and the Go oracle's answers to it.
func Cases(test *testing.T, mode string) (string, string) {
	test.Helper()
	corpus := printerCorpusOf(test, mode)
	return corpus.path, corpus.want
}

// Kinds is the kind of each case in mode's corpus, in the cases file's order, as the overlay names it: width,
// arguments, format_cases, generated_tame, generated_wild, recursion or deep.
func Kinds(test *testing.T, mode string) []string {
	test.Helper()
	corpus := printerCorpusOf(test, mode)
	return strings.Split(strings.TrimSuffix(corpus.kinds, "\n"), "\n")
}

// printerCorpusOf is mode's corpus, prepared once per process.
func printerCorpusOf(test *testing.T, mode string) *printerCorpus {
	test.Helper()
	value, _ := printerCorpora.LoadOrStore(mode, &printerCorpus{})
	corpus, isCorpus := value.(*printerCorpus)
	if !isCorpus {
		test.Fatalf("GraphQL %s corpus: printerCorpora holds a %T, not a *printerCorpus", mode, value)
	}
	corpus.once.Do(func() { corpus.path, corpus.want, corpus.kinds = printerCorpusProduct(test, mode) })
	// A preparation that failed inside the Once leaves the path empty for every later caller in this process.
	if corpus.path == "" {
		test.Fatalf(
			"GraphQL %s corpus unavailable: its preparation failed earlier in this process (see that test's log)",
			mode,
		)
	}
	return corpus
}

func printerCorpusProduct(test *testing.T, mode string) (string, string, string) {
	test.Helper()
	root, absolutePathError := filepath.Abs(repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	// Mode and mutant shards use this fixed corpus: Cohere commit
	// 7945d102a6c18dd36adf9114a758ce646e8b2359 plus generated controls
	// from cohere_side_test.go, whose random seed is 20261006. Compare
	// live case totals in the union; guard the pinned file count separately.
	// The pin is the same for every mode, so a process checks it once.
	printerUpstream.once.Do(func() {
		files := corpus_files.Upstream(test, filepath.Join(root, "cohere"), corpus_files.CohereCommit,
			[]string{"internal/format/graphql"}, []string{"*_test.go"})
		if len(files) != 3 {
			test.Fatalf("pinned GraphQL corpus: %d files, want 3", len(files))
		}
		test.Log("GraphQL documents: no tracked .graphql corpus; pinned upstream test constants and generated controls")
		printerUpstream.checked = true
	})
	if !printerUpstream.checked {
		test.Fatal("pinned GraphQL corpus: its check failed earlier in this process (see that test's log)")
	}
	oracle := Printer(test)
	inputs := Key(test, Inputs{
		Name: "GraphQL printer oracle outputs oracle-owner-v1",
		Files: []string{
			oracle,
			root + "/stage1/cohere/graphql/printer/printer_test.go",
			root + "/stage1/cohere/graphql/printer/shards_test.go",
			root + "/stage1/cohere/graphql/printer/oracles/oracles.go",
		},
		Flags: []string{"mode=" + mode, "test-run=TestAdamicPrinter"}, Toolchain: runtime.Version(),
	})
	recipe := func(directory string) error {
		request, encodeError := json.Marshal(map[string]any{
			"Sources":  []string(nil),
			"Cases":    directory + "/cases.txt",
			"Answers":  directory + "/answers.txt",
			"Mode":     mode,
			"Coverage": directory + "/coverage.json",
			"Kinds":    directory + "/kinds.txt",
		})
		if encodeError != nil {
			return encodeError
		}
		path := filepath.Join(test.TempDir(), "request.json")
		if writeError := os.WriteFile(path, request, 0o644); writeError != nil {
			return writeError
		}
		command := toolchain.CommandContextIn(
			context.Background(),
			"",
			oracle,
			"-test.run=^TestAdamicPrinter$",
			"-test.count=1",
			"-test.timeout=0",
		)
		command.Dir = root + "/cohere"
		command.Env = append(os.Environ(), "ADAMIC_PRINTER_REQUEST="+path)
		if output, combinedOutputError := child_guard.CombinedOutput(
			command,
			child_guard.Options{Unbounded: true},
		); combinedOutputError != nil {
			return fmt.Errorf("Go oracle: %w\n%s", combinedOutputError, output)
		}
		return nil
	}
	var directory string
	if oracleProducer {
		directory = build_cache.Product(test, inputs, recipe)
	} else {
		directory = build_cache.BuiltElsewhere(
			test,
			inputs.Name,
			inputs,
			"stage1/cohere/graphql/printer/oracles TestProduct_GraphQLPrinter"+strings.ToUpper(mode[:1])+mode[1:],
			func(string) error { return fmt.Errorf("settle the %s corpus owner first", mode) },
		)
	}
	cases, answers := directory+"/cases.txt", directory+"/answers.txt"
	data, readError := os.ReadFile(answers)
	if readError != nil {
		test.Fatal(readError)
	}
	if keep := os.Getenv("ADAMIC_GRAPHQL_PRINTER_KEEP"); keep != "" {
		for _, name := range []string{"cases.txt", "answers.txt", "coverage.json", "kinds.txt"} {
			data, readError := os.ReadFile(filepath.Join(directory, name))
			if readError != nil {
				test.Fatal(readError)
			}
			if writeError := os.WriteFile(filepath.Join(keep, name), data, 0o644); writeError != nil {
				test.Fatal(writeError)
			}
		}
	}
	kinds, readError := os.ReadFile(directory + "/kinds.txt")
	if readError != nil {
		test.Fatal(readError)
	}
	return cases, string(data), string(kinds)
}

type Inputs struct {
	Name         string
	Files, Flags []string
	Toolchain    string
}

func Key(test *testing.T, inputs Inputs) build_cache.Inputs {
	test.Helper()
	root, absolutePathError := filepath.Abs(repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	key := build_cache.Inputs{
		Name:      inputs.Name,
		Flags:     append([]string{}, inputs.Flags...),
		Toolchain: []string{inputs.Toolchain, runtime.Version(), runtime.GOOS, runtime.GOARCH},
	}
	for _, file := range inputs.Files {
		relative, relativePathError := filepath.Rel(root, file)
		if relativePathError != nil {
			test.Fatal(relativePathError)
		}
		if relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			// Generated inputs live in a read-only product outside the repository.
			// Its bytes, rather than the machine-specific cache path, identify it.
			key.Flags = append(
				key.Flags,
				fmt.Sprintf("generated:%s:%s", filepath.Base(file), printerGeneratedSum(test, file)),
			)
		} else {
			key.Files = append(key.Files, filepath.ToSlash(relative))
		}
	}
	key.Flags = append(key.Flags, "ADAMIC_NATIVE_SPLIT="+os.Getenv("ADAMIC_NATIVE_SPLIT"))
	return key
}

func printerGeneratedSum(test *testing.T, file string) string {
	test.Helper()
	info, statError := os.Stat(file)
	if statError != nil {
		test.Fatal(statError)
	}
	identity := fmt.Sprintf("%s\x00%d\x00%d", file, info.Size(), info.ModTime().UnixNano())
	value, _ := printerGeneratedSums.LoadOrStore(identity, &printerGeneratedSumOnce{})
	entry, isEntry := value.(*printerGeneratedSumOnce)
	if !isEntry {
		test.Fatalf("%s: printerGeneratedSums holds a %T, not a *printerGeneratedSumOnce", file, value)
	}
	entry.once.Do(func() {
		var data []byte
		if data, entry.readError = os.ReadFile(file); entry.readError == nil {
			entry.sum = fmt.Sprintf("%x", sha256.Sum256(data))
		}
	})
	if entry.readError != nil {
		test.Fatal(entry.readError)
	}
	return entry.sum
}

type printerGeneratedSumOnce struct {
	once      sync.Once
	sum       string
	readError error
}
