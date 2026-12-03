package fixtures

import (
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestHostConfigurationFixtureReaders(test *testing.T) {
	test.Parallel()
	repository, err := filepath.Abs("../..")
	if err != nil {
		test.Fatal(err)
	}
	// Fetch the existing product before starting the child proofs. A runner
	// supplies it, while a fresh local proof may need to compile the oracle first.
	fixtureOracleHook(test, repository)
	executable, err := os.Executable()
	if err != nil {
		test.Fatal(err)
	}
	node, err := exec.LookPath("node")
	if err != nil {
		test.Fatal(err)
	}
	stub := filepath.Join(test.TempDir(), "node-stub")
	if err := os.WriteFile(
		stub,
		[]byte("#!/bin/sh\nif [ \"$1\" = -p ]; then echo 'v24.19.0 false'; exit 0; fi\nexec '"+node+"' \"$@\"\n"),
		0700,
	); err != nil {
		test.Fatal(err)
	}
	original, err := os.ReadFile("host/status.json")
	if err != nil {
		test.Fatal(err)
	}
	template, err := os.ReadFile(filepath.Join(repository, "internal/hostconfiguration/testdata/status.json"))
	if err != nil {
		test.Fatal(err)
	}
	var model []map[string]json.RawMessage
	if err := json.Unmarshal(template, &model); err != nil {
		test.Fatal(err)
	}
	for _, reader := range []string{"execute", "manifest", "directories"} {
		modes := []string{"unset", "selected", "unknown"}
		if reader == "execute" {
			modes = append(modes, "wrong-recorded")
		}
		for _, mode := range modes {
			test.Run(reader+"/"+mode, func(test *testing.T) {
				root := test.TempDir()
				// Metadata readers see the whole union, including configured entries.
				err := filepath.WalkDir(".", func(path string, entry fs.DirEntry, err error) error {
					if err != nil {
						return err
					}
					target := filepath.Join(root, path)
					if entry.IsDir() {
						return os.MkdirAll(target, 0700)
					}
					if entry.Name() != "status.json" && filepath.Ext(path) != ".a" && filepath.Ext(path) != ".ts" {
						return nil
					}
					data, err := os.ReadFile(path)
					if err != nil {
						return err
					}
					return os.WriteFile(target, data, 0600)
				})
				if err != nil {
					test.Fatal(err)
				}
				var rows []map[string]json.RawMessage
				if err := json.Unmarshal(original, &rows); err != nil {
					test.Fatal(err)
				}
				rows[0] = make(map[string]json.RawMessage, len(model[0]))
				for key, value := range model[0] {
					rows[0][key] = value
				}
				proof, err := os.ReadFile(
					filepath.Join(repository, "internal/hostconfiguration/testdata/configuration.a"),
				)
				if err != nil {
					test.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(root, "host/configuration.a"), proof, 0600); err != nil {
					test.Fatal(err)
				}
				if mode == "unknown" {
					rows[0]["configuration"] = json.RawMessage(`{"name":"unknown-build"}`)
				}
				if mode == "wrong-recorded" {
					rows[0]["node"] = json.RawMessage(`{"stdout":"wrong recorded bytes\n","stderr":"","exit":0}`)
				}
				encoded, err := json.Marshal(rows)
				if err != nil {
					test.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(root, "host/status.json"), encoded, 0600); err != nil {
					test.Fatal(err)
				}
				selector := "^TestFixturesHost$/^host$/^configuration.a$"
				if reader == "manifest" {
					selector = "^TestFixtureShardManifest$"
				}
				if reader == "directories" {
					selector = "^TestFixtureDirectoriesHaveTopLevelTests$"
				}
				arguments := append(
					[]string{"-test.run=" + selector, "-test.count=1", "-test.v", "-fixtures=" + root},
					childTestTimeout(test)...,
				)
				cmd := exec.Command(executable, arguments...)
				selected := ""
				if mode == "selected" {
					selected = stub
				}
				cmd.Env = append(os.Environ(), "ADAMIC_HOST_NODE_WITHOUT_INSPECTOR="+selected)
				out, err := cmd.CombinedOutput()
				test.Logf("%s", out)
				if mode == "wrong-recorded" {
					if err == nil ||
						!strings.Contains(string(out), "--- FAIL: TestFixturesHost/host/configuration.a/native") {
						test.Fatalf("recorded bytes mismatch wasn't caught: %v\n%s", err, out)
					}
					return
				}
				if mode == "unknown" {
					if err == nil || !strings.Contains(string(out), "unknown host configuration") {
						test.Fatalf("want unknown-name failure: %v\n%s", err, out)
					}
					return
				}
				if err != nil {
					test.Fatalf("configured reader: %v\n%s", err, out)
				}
				if reader == "execute" {
					for _, backend := range []string{"native", "stage0"} {
						if !strings.Contains(string(out), "--- PASS: TestFixturesHost/host/configuration.a/"+backend) {
							test.Fatalf("%s comparison didn't run: %s", backend, out)
						}
					}
				}
				if reader == "execute" && strings.Contains(string(out), "/configuration.a/javascript") {
					test.Fatalf("Compiles row unexpectedly ran the JavaScript backend: %s", out)
				}
				if mode == "unset" {
					want := "row 1 needs node-without-inspector; set ADAMIC_HOST_NODE_WITHOUT_INSPECTOR"
					if reader == "execute" {
						want = "fixture row 1: the node step needs node-without-inspector; set ADAMIC_HOST_NODE_WITHOUT_INSPECTOR"
					}
					if !strings.Contains(string(out), want) {
						test.Fatalf("missing named skip:\n%s", out)
					}
				}
				if mode == "selected" && strings.Contains(string(out), "needs node-without-inspector") {
					test.Fatalf("selected recipe skipped:\n%s", out)
				}
				if reader == "manifest" && !strings.Contains(string(out), "host/configuration.a shard=") {
					test.Fatalf("metadata dropped configured row:\n%s", out)
				}
			})
		}
	}
}
