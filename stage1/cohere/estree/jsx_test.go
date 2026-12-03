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

func jsxCases() []string                 { return oracles.JSXCases() }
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

func TestJSXOriginalLibraries(test *testing.T) {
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
			var want map[string]any
			var got map[string]any
			if decodeError := json.Unmarshal([]byte(wants[index]), &want); decodeError != nil {
				test.Fatal(decodeError)
			}
			if decodeError := json.Unmarshal([]byte(gots[index]), &got); decodeError != nil {
				test.Fatal(decodeError)
			}
			if index == 0 {
				expected := "Type argument list cannot be empty."
				if mode != "raw" {
					expected += " (1:11)"
				}
				if len(got) != 1 || got["error"] != expected || !strings.Contains(wants[index], `"params":[]`) {
					test.Fatal("empty JSX type argument gap changed")
				}
				test.Log(mode + ": original rejects empty JSX type arguments; Go accepts")
				continue
			}
			if mode != "raw" && (index == 4 || index == 6) {
				// Each step of the walk is checked, so an answer of another shape fails here rather than panicking.
				tree, isTree := want["ast"].(map[string]any)
				body, isBody := tree["body"].([]any)
				if !isTree || !isBody || len(body) == 0 {
					test.Fatalf("JSX %d: Go answer has no statement list: %v", index, want["ast"])
				}
				statement, isStatement := body[0].(map[string]any)
				declarations, isDeclarations := statement["declarations"].([]any)
				if !isStatement || !isDeclarations || len(declarations) == 0 {
					test.Fatalf("JSX %d: Go answer's first statement declares nothing: %v", index, body[0])
				}
				declaration, isDeclaration := declarations[0].(map[string]any)
				init, isInit := declaration["init"].(map[string]any)
				if !isDeclaration || !isInit {
					test.Fatalf("JSX %d: Go answer's first declaration has no initializer: %v", index, declarations[0])
				}
				var value map[string]any
				var before string
				var after string
				if index == 4 {
					opening, isOpening := init["openingElement"].(map[string]any)
					attributes, isAttributes := opening["attributes"].([]any)
					if !isOpening || !isAttributes || len(attributes) == 0 {
						test.Fatalf("JSX %d: Go answer's element has no attributes: %v", index, init["openingElement"])
					}
					attribute, isAttribute := attributes[0].(map[string]any)
					attributeValue, isAttributeValue := attribute["value"].(map[string]any)
					if !isAttribute || !isAttributeValue {
						test.Fatalf("JSX %d: Go answer's first attribute has no value: %v", index, attributes[0])
					}
					value = attributeValue
					before = "&😀"
					after = "&amp;😀"
				} else {
					children, isChildren := init["children"].([]any)
					if !isChildren || len(children) == 0 {
						test.Fatalf("JSX %d: Go answer's element has no children: %v", index, init["children"])
					}
					child, isChild := children[0].(map[string]any)
					if !isChild {
						test.Fatalf("JSX %d: Go answer's first child is %T, not an object", index, children[0])
					}
					value = child
					before = " // text /* not comment */ &&unknown;&#1114112; "
					after = " // text /* not comment */ &amp;&unknown;&#1114112; "
				}
				if value["value"] != before {
					test.Fatal("entity gap changed")
				}
				value["value"] = after
				test.Logf("postprocessed case %d: only ampersand spelling differs", index)
			}
			if mode != "raw" && index == 8 {
				normalized := jsxManifestCases(test, []string{strings.ReplaceAll(jsxCases()[index], "\r\n", "\n")})
				data := execute(test, "", oracle, flag, normalized)
				if decodeError := json.Unmarshal(bytes.TrimSpace(data), &want); decodeError != nil {
					test.Fatal(decodeError)
				}
				test.Log("postprocessed CRLF: library exactly matches Go on LF-normalized input")
			}
			if !bytes.Equal(mustJSON(test, want), mustJSON(test, got)) {
				test.Fatalf(
					"%s JSX %d differs beyond documented deltas: Go %s; library %s",
					mode,
					index,
					mustJSON(test, want),
					mustJSON(test, got),
				)
			}
		}
	}
}

const testJSXMutantShards = 32

// Shard counts stay fixed as cases grow; keys are this file, mode and source-case identity.
// ADAMIC_TEST_SHARD=i/n selects shards; unset runs every JSX mutant case.
// jsxMutantPath is the port with JSX's optional flag inverted.
func jsxMutantPath(test *testing.T) string {
	test.Helper()
	return miscMutant(test, "jsxConvert.ts", "boolValue(source.optional)", "boolValue(!source.optional)")
}

// Not parallel: miscBuild writes the shared adamic-build and adamic/runtime cache directories
func TestJSXMutant(test *testing.T) {
	finishSetup := miscStart(test)
	cases := jsxCases()
	ids := miscIDs("stage1/cohere/estree/jsx_test.go:jsx-mutant", cases)
	oracle := miscOracle(test)
	path := jsxMutantPath(test)
	binary, _ := miscBuild(test, path)
	answers := miscTextAnswers(test, oracle, cases, ".tsx")
	finishSetup()
	miscRunShards(test, testJSXMutantShards, ids, func(test *testing.T, index int) {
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

func TestJSXMutantPlantedSurvivor(test *testing.T) {
	test.Parallel()
	miscPlantedProof(test, testJSXMutantShards, miscIDs(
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
