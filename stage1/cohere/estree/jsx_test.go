package estree

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/system-inc/adamic/stage1/cohere/estree/oracles"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func jsxCases() []string                 { return oracles.JsxCases() }
func jsxManifest(test *testing.T) string { return jsxManifestCases(test, jsxCases()) }
func jsxManifestCases(test *testing.T, cases []string) string {
	test.Helper()
	dir := test.TempDir()
	var list strings.Builder
	for index, text := range cases {
		path := filepath.Join(dir, fmt.Sprintf("%04d.tsx", index))
		if writeError := os.WriteFile(path, []byte(text), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
		list.WriteString(path + "\n")
	}
	path := filepath.Join(dir, "manifest")
	if writeError := os.WriteFile(path, []byte(list.String()), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	return path
}

func TestJsxOriginalLibraries(test *testing.T) {
	test.Parallel()
	library := os.Getenv("ADAMIC_ESTREE_LIBRARY")
	if library == "" {
		test.Skip(
			"set ADAMIC_ESTREE_LIBRARY to an npm install of @typescript-eslint/typescript-estree@8.65.0, typescript@6.0.3 and prettier@3.9.6; the gate skips this oracle until #xq2ecw6 (setup --gate-inputs) installs it",
		)
	}
	oracle := goOracle(test)
	list := jsxManifest(test)
	script, absolutePathError := filepath.Abs("testdata/library.mjs")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	for _, mode := range []string{"raw", "postprocessed"} {
		flag := "--raw-json"
		if mode == "postprocessed" {
			flag = "--json"
		}
		wants := strings.Split(strings.TrimSpace(string(execute(test, "", oracle, flag, list))), "\n")
		gots := strings.Split(strings.TrimSpace(string(execute(test, "", "node", script, library, mode, list))), "\n")
		if len(wants) != 9 || len(gots) != 9 {
			test.Fatal("JSX library record count")
		}
		for index := range wants {
			want := json.RawMessage(wants[index])
			got := json.RawMessage(gots[index])
			if index == 0 {
				expected := "Type argument list cannot be empty."
				if mode != "raw" {
					expected += " (1:11)"
				}
				var answer map[string]json.RawMessage
				if decodeError := json.Unmarshal(got, &answer); decodeError != nil {
					test.Fatal(decodeError)
				}
				var message string
				messageError := json.Unmarshal(answer["error"], &message)
				if len(answer) != 1 ||
					messageError != nil ||
					message != expected ||
					!strings.Contains(wants[index], `"params":[]`) {
					test.Fatal("empty JSX type argument gap changed")
				}
				test.Log(mode + ": original rejects empty JSX type arguments; Go accepts")
				continue
			}
			if mode != "raw" && (index == 4 || index == 6) {
				// Each step of the walk is checked, so an answer of another shape fails here rather than panicking.
				answer := fmt.Sprintf("JSX %d: Go answer", index)
				var path []string
				var before string
				var after string
				if index == 4 {
					path = []string{
						"ast", "body", "0", "declarations", "0", "init",
						"openingElement", "attributes", "0", "value", "value",
					}
					before = "&😀"
					after = "&amp;😀"
				} else {
					path = []string{
						"ast", "body", "0", "declarations", "0", "init",
						"children", "0", "value",
					}
					before = " // text /* not comment */ &&unknown;&#1114112; "
					after = " // text /* not comment */ &amp;&unknown;&#1114112; "
				}
				var text string
				if decodeError := json.Unmarshal(jsonAt(test, answer, want, path...), &text); decodeError != nil ||
					text != before {
					test.Fatal("entity gap changed")
				}
				want = jsonWith(test, answer, want, encodedJson(test, after), path...)
				test.Logf("postprocessed case %d: only ampersand spelling differs", index)
			}
			if mode != "raw" && index == 8 {
				normalized := jsxManifestCases(test, []string{strings.ReplaceAll(jsxCases()[index], "\r\n", "\n")})
				want = bytes.TrimSpace(execute(test, "", oracle, flag, normalized))
				test.Log("postprocessed CRLF: library exactly matches Go on LF-normalized input")
			}
			wantSpelled := canonicalJson(test, want)
			gotSpelled := canonicalJson(test, got)
			if !bytes.Equal(wantSpelled, gotSpelled) {
				test.Fatalf(
					"%s JSX %d differs beyond documented deltas: Go %s; library %s",
					mode,
					index,
					wantSpelled,
					gotSpelled,
				)
			}
		}
	}
}

const testJsxMutantShards = 32

// Shard counts stay fixed as cases grow; keys are this file, mode and source-case identity.
// ADAMIC_TEST_SHARD=i/n selects shards; unset runs every JSX mutant case.
// jsxMutantPath is the port with JSX's optional flag inverted.
func jsxMutantPath(test *testing.T) string {
	test.Helper()
	return miscMutant(test, "jsxConvert.ts", "boolValue(source.optional)", "boolValue(!source.optional)")
}

// Not parallel: miscBuild writes the shared adamic-build and adamic/runtime cache directories
func TestJsxMutant(test *testing.T) {
	finishSetup := miscStart(test)
	cases := jsxCases()
	ids := miscIds("stage1/cohere/estree/jsx_test.go:jsx-mutant", cases)
	oracle := miscOracle(test)
	path := jsxMutantPath(test)
	binary, _ := miscBuild(test, path)
	answers := miscTextAnswers(test, oracle, cases, ".tsx")
	finishSetup()
	miscRunShards(test, testJsxMutantShards, ids, func(test *testing.T, index int) {
		list := jsxManifestCases(test, cases[index:index+1])
		want := answers[index].Data
		for name, got := range map[string][]byte{
			"Node":   onNode(test, path, "--manifest", list),
			"native": execute(test, "", binary, "--manifest", list),
		} {
			if miscCompareError := miscCompare(want, got, true); miscCompareError != nil {
				test.Fatalf("%s %s: %v", ids[index], name, miscCompareError)
			}
		}
	})
}

func TestJsxMutantPlantedSurvivor(test *testing.T) {
	test.Parallel()
	miscPlantedProof(test, testJsxMutantShards, miscIds(
		"stage1/cohere/estree/jsx_test.go:jsx-mutant",
		jsxCases(),
	), func(planted bool) error {
		got := []byte("disagree")
		if planted {
			got = []byte("agree")
		}
		return miscCompare([]byte("agree"), got, true)
	})
}
