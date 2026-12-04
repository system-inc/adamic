// Package oracles owns json's compiler-free Go reference products.
// Both test binaries resolve relative paths from stage1/cohere/json.
package oracles

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/system-inc/adamic/internal/build_cache"
	"github.com/system-inc/adamic/internal/child_guard"
	"github.com/system-inc/adamic/internal/corpus_files"
	"github.com/system-inc/adamic/internal/gate_sample"
	"github.com/system-inc/adamic/internal/toolchain"
)

type PrettierPin struct {
	Version           string `json:"version"`
	PackageLockSha256 string `json:"packageLockSha256"`
}

func readPrettierPin(root string) (PrettierPin, error) {
	var pin PrettierPin
	encoded, readError := os.ReadFile(filepath.Join(root, "stage1/cohere/json/testdata/prettier.pin"))
	if readError != nil {
		return pin, readError
	}
	if decodeError := json.Unmarshal(encoded, &pin); decodeError != nil {
		return pin, fmt.Errorf("testdata/prettier.pin: %w", decodeError)
	}
	if pin.Version == "" || len(pin.PackageLockSha256) != 64 {
		return pin, fmt.Errorf(
			"testdata/prettier.pin names version %q and package-lock.json sha256 %q",
			pin.Version,
			pin.PackageLockSha256,
		)
	}
	return pin, nil
}

var upstreamParityFiles = []string{
	"stage1/cohere/json/upstream_parity_test.go",
	"stage1/cohere/json/oracles/parity.go",
	"stage1/cohere/json/oracles/corpus.go",
	"stage1/cohere/json/oracles/oracles.go",
	"stage1/cohere/json/audit_test.go",
	"stage1/cohere/json/known-upstream-differences.txt",
	"stage1/cohere/json/testdata/library.mjs",
	"stage1/cohere/json/testdata/prettier.pin",
	"stage1/cohere/json/testdata/corpus.pin",
}

// UpstreamParityInputFiles is shared with the parent json tests.
func UpstreamParityInputFiles() []string { return append([]string(nil), upstreamParityFiles...) }

// UpstreamParityInputs is shared with the parent json tests.
func UpstreamParityInputs(root, cohereCommit, corpusCommit string, oracle, audit []byte) (build_cache.Inputs, error) {
	pin, readPrettierPinError := readPrettierPin(root)
	if readPrettierPinError != nil {
		return build_cache.Inputs{}, readPrettierPinError
	}
	return build_cache.Inputs{
		Name:  "json upstream parity verdict oracle-owner-v1",
		Files: upstreamParityFiles,
		Flags: []string{
			"cohere " + cohereCommit,
			fmt.Sprintf("Go oracle binary sha256 %x", sha256.Sum256(oracle)),
			fmt.Sprintf("cohere audit binary sha256 %x", sha256.Sum256(audit)),
			"repository JSON at " + corpusCommit,
			"Prettier " + pin.Version + " package-lock.json sha256 " + pin.PackageLockSha256,
		},
		Toolchain: []string{build_cache.Tool("node", "--version")},
	}, nil
}

type jsonUpstreamReport struct {
	text   string
	blocks map[string]string
}

func readJsonUpstreamReport(path string) (jsonUpstreamReport, error) {
	encoded, readError := os.ReadFile(path)
	if readError != nil {
		return jsonUpstreamReport{}, readError
	}
	lines := strings.Split(strings.TrimSuffix(string(encoded), "\n"), "\n")
	if len(lines) != 6 {
		return jsonUpstreamReport{}, fmt.Errorf("known upstream report has %d lines, want 6", len(lines))
	}
	report := jsonUpstreamReport{text: string(encoded), blocks: map[string]string{}}
	for index := 0; index < len(lines); index += 3 {
		if _, exists := report.blocks[lines[index]]; exists {
			return jsonUpstreamReport{}, fmt.Errorf("known upstream report repeats %s", lines[index])
		}
		report.blocks[lines[index]] = strings.Join(lines[index:index+3], "\n") + "\n"
	}
	return report, nil
}

// ReadUpstreamReport is shared with the parent json tests.
func ReadUpstreamReport(path string) (string, map[string]string, error) {
	report, readJsonUpstreamReportError := readJsonUpstreamReport(path)
	return report.text, report.blocks, readJsonUpstreamReportError
}

func upstreamBlock(id string, left, right ComparisonAnswer) string {
	if SameAnswer(left, right) {
		return ""
	}
	return fmt.Sprintf(
		"%s\nGo: %q error=%q\nPrettier: %q error=%q\n",
		id,
		left.Output,
		left.Error,
		right.Output,
		right.Error,
	)
}

func upstreamVerdict(
	side string,
	cases []ComparisonCase,
	goAnswers, prettierAnswers []ComparisonAnswer,
	known jsonUpstreamReport,
) (string, error) {
	if len(goAnswers) != len(cases) || len(prettierAnswers) != len(cases) {
		return "", fmt.Errorf(
			"%s: %d Go and %d Prettier answers for %d cases",
			side,
			len(goAnswers),
			len(prettierAnswers),
			len(cases),
		)
	}
	var failures []string
	ids := map[string]bool{}
	var report strings.Builder
	for index, item := range cases {
		if ids[item.Name] {
			failures = append(failures, "repeated case "+item.Name)
		}
		ids[item.Name] = true
		block := upstreamBlock(item.Name, goAnswers[index], prettierAnswers[index])
		if block != "" && !upstreamAllowed(item.Name) {
			failures = append(failures, "unexpected upstream difference: "+item.Name)
		} else if block != known.blocks[item.Name] {
			failures = append(
				failures,
				"case "+item.Name+": upstream difference identity or answer changed; update the checked-in report",
			)
		}
		report.WriteString(block)
	}
	for id := range known.blocks {
		if !ids[id] {
			failures = append(failures, "known difference missing from corpus: "+id)
		}
	}
	if len(failures) == 0 && report.String() != known.text {
		failures = append(failures, "the report's blocks are the known report's but not in its order")
	}
	if len(failures) > 20 {
		failures = append(failures[:20], fmt.Sprintf("and %d more", len(failures)-20))
	}
	if len(failures) > 0 {
		return "", fmt.Errorf("%s against Prettier: %s", side, strings.Join(failures, "; "))
	}
	return report.String(), nil
}

// UpstreamVerdict is shared with the parent json tests.
func UpstreamVerdict(
	side string,
	cases []ComparisonCase,
	goAnswers, prettierAnswers []ComparisonAnswer,
	text string,
	blocks map[string]string,
) (string, error) {
	return upstreamVerdict(side, cases, goAnswers, prettierAnswers, jsonUpstreamReport{text, blocks})
}

func upstreamAllowed(name string) bool {
	return strings.HasPrefix(name, "generated/16/")
}

func buildJsonUpstreamParity(cases []ComparisonCase, oracle, audit, library string) func(string) error {
	return func(directory string) error {
		root, rootPathError := filepath.Abs(repository)
		if rootPathError != nil {
			return rootPathError
		}
		pin, pinError := readPrettierPin(root)
		if pinError != nil {
			return pinError
		}
		lock, lockReadError := os.ReadFile(filepath.Join(library, "package-lock.json"))
		if lockReadError != nil {
			return fmt.Errorf("ADAMIC_JSON_PRETTIER: %w", lockReadError)
		}
		var installed struct {
			Version string `json:"version"`
		}
		manifest, manifestReadError := os.ReadFile(filepath.Join(library, "node_modules/prettier/package.json"))
		if manifestReadError != nil {
			return fmt.Errorf("ADAMIC_JSON_PRETTIER: %w", manifestReadError)
		}
		if decodeError := json.Unmarshal(manifest, &installed); decodeError != nil {
			return fmt.Errorf("ADAMIC_JSON_PRETTIER: %w", decodeError)
		}
		if digest := fmt.Sprintf(
			"%x",
			sha256.Sum256(lock),
		); digest != pin.PackageLockSha256 || installed.Version != pin.Version {
			return fmt.Errorf(
				"ADAMIC_JSON_PRETTIER %s installs Prettier %s from a package-lock.json with sha256 %s; testdata/prettier.pin names %s and %s",
				library,
				installed.Version,
				digest,
				pin.Version,
				pin.PackageLockSha256,
			)
		}
		known, reportError := readJsonUpstreamReport("known-upstream-differences.txt")
		if reportError != nil {
			return reportError
		}
		scratch, temporaryDirectoryError := os.MkdirTemp("", "adamic-json-upstream-")
		if temporaryDirectoryError != nil {
			return temporaryDirectoryError
		}
		// Ignored: scratch is outside the product, so a failed removal leaves litter and changes no answer.
		defer os.RemoveAll(scratch)
		casesPath, protocolPath := filepath.Join(scratch, "cases.json"), filepath.Join(scratch, "cases.txt")
		encoded, encodeError := json.Marshal(cases)
		if encodeError != nil {
			return encodeError
		}
		input, _ := Protocol(cases, make([]ComparisonAnswer, len(cases)))
		if writeError := os.WriteFile(casesPath, encoded, 0o644); writeError != nil {
			return writeError
		}
		if writeError := os.WriteFile(protocolPath, []byte(input), 0o644); writeError != nil {
			return writeError
		}
		cohere, cohereRootError := filepath.Abs("../../../cohere")
		if cohereRootError != nil {
			return cohereRootError
		}
		readAnswers := func(name, path string) ([]ComparisonAnswer, error) {
			encoded, readError := os.ReadFile(path)
			if readError != nil {
				return nil, fmt.Errorf("%s: %w", name, readError)
			}
			var answers []ComparisonAnswer
			if decodeError := json.Unmarshal(encoded, &answers); decodeError != nil {
				return nil, fmt.Errorf("%s: %w", name, decodeError)
			}
			return answers, nil
		}
		var goAnswers []ComparisonAnswer
		var auditAnswers []ComparisonAnswer
		var prettierAnswers []ComparisonAnswer
		errs := make([]error, 3)
		var group sync.WaitGroup
		group.Add(3)
		go func() {
			defer group.Done()
			result, goOracleError := executeResult(nil, oracle, "--cases", protocolPath)
			if goOracleError == nil && (result.exitCode != 0 || len(result.stderr) != 0) {
				goOracleError = fmt.Errorf("exit %d: %s", result.exitCode, result.stderr)
			}
			if goOracleError == nil {
				goAnswers, goOracleError = ParseAnswers(string(result.stdout), len(cases))
			}
			if goOracleError != nil {
				errs[0] = fmt.Errorf("Go oracle: %w", goOracleError)
			}
		}()
		go func() {
			defer group.Done()
			answersPath := filepath.Join(scratch, "audit.json")
			command := toolchain.CommandIn("", audit, "-test.v", "-test.run=^TestAdamicJSONAudit$")
			command.Dir = filepath.Join(cohere, "internal/format/javascript")
			command.Env = append(os.Environ(), "ADAMIC_JSON_CASES="+casesPath, "ADAMIC_JSON_ANSWERS="+answersPath)
			if output, combinedOutputError := child_guard.CombinedOutput(
				command,
				jsonGuard,
			); combinedOutputError != nil {
				errs[1] = fmt.Errorf("cohere audit: %w\n%s", combinedOutputError, output)
				return
			}
			auditAnswers, errs[1] = readAnswers("cohere audit", answersPath)
		}()
		go func() {
			defer group.Done()
			answersPath := filepath.Join(scratch, "prettier.json")
			// The whole corpus in one process, with the stack the deepest nesting needs.
			command := toolchain.Command(
				"node",
				"--stack-size=4096",
				"testdata/library.mjs",
				library,
				casesPath,
				answersPath,
			)
			if output, combinedOutputError := child_guard.CombinedOutput(
				command,
				jsonGuard,
			); combinedOutputError != nil {
				errs[2] = fmt.Errorf("Prettier: %w\n%s", combinedOutputError, output)
				return
			}
			prettierAnswers, errs[2] = readAnswers("Prettier", answersPath)
		}()
		group.Wait()
		if sidesError := errors.Join(errs...); sidesError != nil {
			return sidesError
		}
		for _, side := range []struct {
			name, file string
			answers    []ComparisonAnswer
		}{
			{"json's Go oracle", "go-oracle.txt", goAnswers},
			{"cohere's audit binary", "cohere-audit.txt", auditAnswers},
		} {
			report, upstreamVerdictError := upstreamVerdict(side.name, cases, side.answers, prettierAnswers, known)
			if upstreamVerdictError != nil {
				return upstreamVerdictError
			}
			if writeError := os.WriteFile(
				filepath.Join(directory, side.file),
				[]byte(report),
				0o644,
			); writeError != nil {
				return writeError
			}
		}
		summary := fmt.Sprintf(
			"%d cases; %d known differences, from both Go oracles; Prettier %s\n",
			len(cases),
			len(known.blocks),
			pin.Version,
		)
		return os.WriteFile(filepath.Join(directory, "summary.txt"), []byte(summary), 0o644)
	}
}

var jsonUpstreamParity struct {
	once      sync.Once
	directory string
}

// UpstreamParity is shared with the parent json tests.
func UpstreamParity(test *testing.T) string {
	test.Helper()
	library := os.Getenv("ADAMIC_JSON_PRETTIER")
	if library == "" {
		test.Skip("set ADAMIC_JSON_PRETTIER for the separate upstream report")
	}
	jsonUpstreamParity.once.Do(func() {
		if validateError := gate_sample.Validate(); validateError != nil {
			test.Fatal(validateError)
		}
		root, absolutePathError := filepath.Abs(repository)
		if absolutePathError != nil {
			test.Fatal(absolutePathError)
		}
		oracle, audit := FormatterOracle(test), AuditOracle(test)
		binaries := make([][]byte, 2)
		for index, path := range []string{oracle, audit} {
			var readError error
			if binaries[index], readError = os.ReadFile(path); readError != nil {
				test.Fatal(readError)
			}
		}
		inputs, upstreamParityInputsError := UpstreamParityInputs(
			root,
			corpus_files.CohereCommit,
			RepositoryCorpusCommit,
			binaries[0],
			binaries[1],
		)
		if upstreamParityInputsError != nil {
			test.Fatal(upstreamParityInputsError)
		}
		// The whole corpus, not a gate sample, read before the build: listing the tracked JSON reads .git, which a
		// traced build refuses.
		jsonUpstreamParity.directory = oracleProduct(
			test,
			inputs,
			buildJsonUpstreamParity(CorpusCases(test), oracle, audit, library),
		)
	})
	if jsonUpstreamParity.directory == "" {
		test.Fatal("the upstream parity verdict failed earlier in this process")
	}
	return jsonUpstreamParity.directory
}
