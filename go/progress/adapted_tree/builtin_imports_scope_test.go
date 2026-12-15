package adapted_tree

import (
	"bufio"
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/toolchain"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

// The product retains apply.py's incremental refs, before any later adaptation
// can change sys.ts. This consumer reads those refs and never starts a Go process.
// git and node run until they exit, each killed at test_deadline's teardown before go test's alarm: neither starts a
// process that outlives it, so killing the one it started is enough, and this declared launcher needs no child_guard.
func TestBuiltinImportsScopeFollowsOwnerPins(test *testing.T) {
	test.Parallel()
	product := Product(test)
	teardownContext := test_deadline.Context(test)
	root := repositoryRoot(test)
	scratch := test.TempDir()
	tree := filepath.Join(product, "tree")
	for _, side := range []string{"before", "after"} {
		// git reads each snapshot's src as objects (toolchain.GitReadIn), never through git archive, which would pass
		// every file through the filter drivers the product's own configuration names.
		reference := "refs/stage3/93-builtin-imports-" + side
		listed, listError := toolchain.GitReadIn(
			teardownContext,
			tree,
			"ls-tree",
			"-r",
			"-z",
			reference,
			"src",
		).Output()
		if listError != nil {
			test.Fatal(listError)
		}
		// blob is a file of the snapshot, by its path and its object.
		type blob struct{ path, object string }
		var blobs []blob
		var request bytes.Buffer
		for _, entry := range bytes.Split(bytes.TrimSuffix(listed, []byte{0}), []byte{0}) {
			if len(entry) == 0 {
				continue
			}
			description, path, found := strings.Cut(string(entry), "\t")
			fields := strings.Fields(description)
			if !found || len(fields) != 3 {
				test.Fatalf("%s lists %q, not a mode, a type, an object and a path", reference, entry)
			}
			// Regular files alone: links and submodules are left out.
			if fields[1] != "blob" || fields[0] == "120000" {
				continue
			}
			if !filepath.IsLocal(path) {
				test.Fatalf("non-local snapshot path: %s", path)
			}
			blobs = append(blobs, blob{path: path, object: fields[2]})
			request.WriteString(fields[2] + "\n")
		}
		batch := toolchain.GitReadIn(teardownContext, tree, "cat-file", "--batch")
		batch.Stdin = &request
		contents, batchError := batch.Output()
		if batchError != nil {
			test.Fatal(batchError)
		}
		reader := bufio.NewReader(bytes.NewReader(contents))
		for _, each := range blobs {
			header, readError := reader.ReadString('\n')
			if readError != nil {
				test.Fatalf("%s: %s's object header: %v", reference, each.path, readError)
			}
			fields := strings.Fields(header)
			if len(fields) != 3 || fields[0] != each.object || fields[1] != "blob" {
				test.Fatalf("%s: %s's object reads %q, want blob %s", reference, each.path, header, each.object)
			}
			size, parseError := strconv.Atoi(fields[2])
			if parseError != nil {
				test.Fatal(parseError)
			}
			// The object's bytes, then the newline cat-file ends each with.
			data := make([]byte, size+1)
			if _, readError := io.ReadFull(reader, data); readError != nil {
				test.Fatalf("%s: %s's %d bytes: %v", reference, each.path, size, readError)
			}
			name := filepath.Join(scratch, side, each.path)
			if createDirectoryError := os.MkdirAll(filepath.Dir(name), 0o755); createDirectoryError != nil {
				test.Fatal(createDirectoryError)
			}
			if writeError := os.WriteFile(name, data[:size], 0o644); writeError != nil {
				test.Fatal(writeError)
			}
		}
	}
	proofs := filepath.Join(root, "adamic/language/adapt/93-builtin-imports/proofs")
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
		command := toolchain.CommandContextIn(teardownContext, "", "node", arguments...)
		command.Env = append(command.Env, "NODE_PATH="+filepath.Join(root, "adamic/language/api/node_modules"))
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
