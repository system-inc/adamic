package adapted_tree

import (
	"archive/tar"
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/adamic/internal/toolchain"
)

// The product retains apply.py's incremental refs, before any later adaptation
// can change sys.ts. This consumer reads those refs and never starts a Go process.
func TestBuiltinImportsScopeFollowsOwnerPins(test *testing.T) {
	test.Parallel()
	product := Product(test)
	timeoutContext, cancel := context.WithTimeout(context.Background(), 50*time.Second)
	defer cancel()
	root, absolutePathError := filepath.Abs(repositoryFromLane)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	scratch := test.TempDir()
	for _, side := range []string{"before", "after"} {
		command := toolchain.CommandContextIn(timeoutContext, filepath.Join(product, "tree"), "git",
			"archive", "refs/stage3/93-builtin-imports-"+side, "src")
		command.Env = append(command.Env, toolchain.GitEnvironment()...)
		data, outputError := command.Output()
		if outputError != nil {
			test.Fatal(outputError)
		}
		reader := tar.NewReader(bytes.NewReader(data))
		for {
			header, nextError := reader.Next()
			if nextError == io.EOF {
				break
			}
			if nextError != nil {
				test.Fatal(nextError)
			}
			if header.Typeflag != tar.TypeReg {
				continue
			}
			if !filepath.IsLocal(header.Name) {
				test.Fatalf("non-local snapshot path: %s", header.Name)
			}
			name := filepath.Join(scratch, side, header.Name)
			if createDirectoryError := os.MkdirAll(filepath.Dir(name), 0o755); createDirectoryError != nil {
				test.Fatal(createDirectoryError)
			}
			data, readError := io.ReadAll(reader)
			if readError != nil {
				test.Fatal(readError)
			}
			if writeError := os.WriteFile(name, data, 0o644); writeError != nil {
				test.Fatal(writeError)
			}
		}
	}
	proofs := filepath.Join(root, "stage3/adapt/93-builtin-imports/proofs")
	run := func(script, mode string, want string) {
		test.Helper()
		arguments := []string{
			filepath.Join(proofs, script),
			filepath.Join(scratch, "before"),
			filepath.Join(scratch, "after"),
		}
		if mode != "" {
			arguments = append(arguments, mode)
		}
		command := toolchain.CommandContextIn(timeoutContext, "", "node", arguments...)
		command.Env = append(command.Env, "NODE_PATH="+filepath.Join(root, "stage3/api/node_modules"))
		output, combinedOutputError := command.CombinedOutput()
		if want == "" {
			if combinedOutputError != nil {
				test.Fatalf("%s: %v\n%s", script, combinedOutputError, output)
			}
		} else {
			exit, ok := combinedOutputError.(*exec.ExitError)
			if !ok || exit.ExitCode() != 1 || !strings.Contains(string(output), want) {
				test.Fatalf("%s %s: want exit 1 naming %q, got %v\n%s", script, mode, want, combinedOutputError, output)
			}
		}
		test.Logf("%s %s: %s", script, mode, output)
	}
	run("check.cjs", "", "")
	run("scope-mutant.cjs", "", "scope-outside-mutant")
	run("scope-mutant.cjs", "inside", "pinned After owner differs: getNodeSystem")
	run("check.cjs", "", "")
}
