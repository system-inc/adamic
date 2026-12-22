package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/toolchain"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

// Not parallel: the child helper exits the test process after running the command.
func TestCommandHelper(test *testing.T) {
	if os.Getenv("ADMISSION_COMMAND_HELPER") == "" {
		test.Parallel()
		return
	}
	var arguments []string
	if decodeError := json.Unmarshal([]byte(os.Getenv("ADMISSION_COMMAND_ARGS")), &arguments); decodeError != nil {
		test.Fatalf("ADMISSION_COMMAND_ARGS isn't the JSON list of the command's arguments: %v", decodeError)
	}
	os.Exit(exitCode(run(arguments)))
}

// Exclude forks until the writable descriptor is closed; rename alone preserves its inode.
func writeExecutable(test *testing.T, path, script string) {
	test.Helper()
	var temporary string
	defer func() {
		if temporary != "" {
			// Ignored: after the rename the temporary name is gone, so this fails by design; after a failure before
			// it, the test has already failed, and a stray dot file in its own temporary directory is all that's left.
			os.Remove(temporary)
		}
	}()
	func() {
		syscall.ForkLock.Lock()
		defer syscall.ForkLock.Unlock()
		file, temporaryFileError := os.CreateTemp(filepath.Dir(path), ".executable-*")
		if temporaryFileError != nil {
			test.Fatal(temporaryFileError)
		}
		temporary = file.Name()
		if _, writeStringError := file.WriteString(script); writeStringError != nil {
			// Ignored: the write's failure fails the test below, and the file is never run.
			file.Close()
			test.Fatal(writeStringError)
		}
		if chmodError := file.Chmod(0o700); chmodError != nil {
			// Ignored: the chmod's failure fails the test below, and the file is never run.
			file.Close()
			test.Fatal(chmodError)
		}
		if closeError := file.Close(); closeError != nil {
			test.Fatal(closeError)
		}
	}()
	if renameError := os.Rename(temporary, path); renameError != nil {
		test.Fatal(renameError)
	}
}

func commandFixture(test *testing.T) (string, string, string, string) {
	test.Helper()
	dir := test.TempDir()
	write := func(path, text string) {
		test.Helper()
		if createDirectoryError := os.MkdirAll(
			filepath.Dir(filepath.Join(dir, path)),
			0o755,
		); createDirectoryError != nil {
			test.Fatal(createDirectoryError)
		}
		if writeError := os.WriteFile(filepath.Join(dir, path), []byte(text), 0o755); writeError != nil {
			test.Fatal(writeError)
		}
	}
	write(
		"go/tests/admission/negative-witnesses.json",
		`{ "_comment": "Adding an entry is a ruling routed to @system_adamic", "witnesses": {} }`,
	)
	write(
		"go/tests/admission/runtime-notyet-stops.json",
		`{ "_comment": "Adding an entry is a ruling routed to @system_adamic", "stops": {} }`,
	)
	write(
		"go/tests/oracle/testdata/backend_divergences.json",
		`{ "_comment": "Adding a row is a ruling routed to @system_adamic", "divergences": [] }`,
	)
	write("corpus/input.a", "console.log('42');\n")
	write(
		"go/tests/oracle/node/node.mjs",
		"import {readFileSync} from 'node:fs';console.log(readFileSync(process.argv[2],'utf8').includes('42')?'42':'changed');\n",
	)
	write("generator.py", "# pinned generator\n")
	for _, gitArguments := range [][]string{
		{"init", "-q"},
		{"config", "user.email", "test@example.invalid"},
		{"config", "user.name", "Test"},
		{"add", "."},
		{"commit", "-qm", "fixture"},
	} {
		if _, gitError := git(dir, gitArguments...); gitError != nil {
			test.Fatal(gitError)
		}
	}
	sha, gitError := git(dir, "rev-parse", "HEAD")
	if gitError != nil {
		test.Fatal(gitError)
	}
	blob, gitError := git(dir, "rev-parse", "HEAD:corpus/input.a")
	if gitError != nil {
		test.Fatal(gitError)
	}
	manifest := manifest{Sha: sha, Generator: "generator.py", Corpora: []corpus{
		{Name: "witnesses", Programs: []program{{Path: "corpus/input.a", Blob: blob}}},
		{Name: "fuzz", Programs: []program{}},
	}}
	data, encodeError := json.Marshal(manifest)
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	write("manifest.json", string(data))
	writeExecutable(
		test,
		filepath.Join(dir, "base"),
		"#!/bin/sh\necho \"adamic: stage 0 can't lower witness yet\" >&2\nexit 1\n",
	)
	writeExecutable(
		test,
		filepath.Join(dir, "head"),
		"#!/bin/sh\ncase \"$1\" in\nadmission-lower) exit 0;;\nc) echo C;;\njs) echo \"console.log('42');\";;\nbuild) printf '#!/bin/sh\\nprintf \"41\\\\n\"\\n' > \"$4.tmp\" && chmod +x \"$4.tmp\" && mv \"$4.tmp\" \"$4\";;\nesac\n",
	)
	return dir, sha, filepath.Join(dir, "base"), filepath.Join(dir, "head")
}

// hangLimit ends a command that never ends on its own. Nothing measures a command against it: a machine running every
// package at once can take many seconds to start a shell or Node, so a command that should finish is given this long.
const hangLimit = 5 * time.Minute

func invokeCommand(test *testing.T, dir string, arguments ...string) observation {
	test.Helper()
	return invokeCommandWith(test, dir, nil, arguments...)
}

// invokeCommandWith runs the command with environment appended to the test's, returning its own exit code. Its programs
// and compiles run under hangLimit, in place of the command's own 10 s and 45 s, unless arguments name a limit, since
// the last value of a flag wins.
func invokeCommandWith(test *testing.T, dir string, environment []string, arguments ...string) observation {
	test.Helper()
	return invokeWithOwnLimits(test, dir, environment, append(
		[]string{"--timeout", hangLimit.String(), "--compile-timeout", hangLimit.String()},
		arguments...,
	)...)
}

// invokeWithOwnLimits is invokeCommandWith with no limit given but what arguments name, so the command's own hold.
func invokeWithOwnLimits(test *testing.T, dir string, environment []string, arguments ...string) observation {
	test.Helper()
	exe, executableError := os.Executable()
	if executableError != nil {
		test.Fatal(executableError)
	}
	// Fake compilers implement the lowering adapter contract explicitly.
	commandArguments := slices.Clone(arguments)
	for index := 0; index+1 < len(arguments); index++ {
		if arguments[index] == "--base-binary" {
			commandArguments = append(commandArguments, "--base-lower-binary", arguments[index+1])
		}
		if arguments[index] == "--head-binary" {
			commandArguments = append(commandArguments, "--head-lower-binary", arguments[index+1])
		}
	}
	data, encodeError := json.Marshal(commandArguments)
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	command := exec.CommandContext(test.Context(), exe, "-test.run=^TestCommandHelper$")
	command.Dir = dir
	command.Env = append(
		append(os.Environ(), "ADMISSION_COMMAND_HELPER=1", "ADMISSION_COMMAND_ARGS="+string(data)),
		environment...,
	)
	var out bytes.Buffer
	var errors bytes.Buffer
	runError := child_guard.CaptureTo(test_deadline.Context(test), command, &out, &errors)
	code := 0
	if exit, ok := runError.(*exec.ExitError); ok {
		code = exit.ExitCode()
	} else if runError != nil {
		test.Fatal(runError)
	}
	return observation{Exit: code, Stdout: out.String(), Stderr: errors.String()}
}
func TestNewAdmissionMismatch(test *testing.T) {
	test.Parallel()
	dir, sha, base, head := commandFixture(test)
	observation := invokeCommand(
		test,
		dir,
		"--base",
		sha,
		"--head",
		sha,
		"--base-binary",
		base,
		"--head-binary",
		head,
		"--manifest",
		filepath.Join(dir, "manifest.json"),
		"--json",
		"--budget",
		"1",
	)
	var report report
	if decodeError := json.Unmarshal([]byte(observation.Stdout), &report); decodeError != nil {
		test.Fatalf("%v: %s %s", decodeError, observation.Stdout, observation.Stderr)
	}
	if observation.Exit != 1 ||
		report.Verdict != "fail" ||
		report.Void ||
		report.Admitted != 1 ||
		report.SamplingSize != 1 ||
		report.Omitted != 0 {
		test.Fatalf(
			"missed mismatch, or charged it as other than a red: exit %d %+v %s",
			observation.Exit,
			report,
			observation.Stderr,
		)
	}
	program := report.Programs[0]
	if program.Agree == nil ||
		*program.Agree ||
		program.Node.Stdout != "42\n" ||
		program.JavaScript.Stdout != "42\n" ||
		program.Native.Stdout != "41\n" {
		test.Fatalf("observations: %+v", program)
	}
	if report.GeneratorBlob == "" || report.ManifestBlob == "" || len(report.Corpora[2].Programs) != 0 {
		test.Fatal("missing provenance or empty corpus")
	}
}
func TestHeadInputIsolation(test *testing.T) {
	test.Parallel()
	dir, sha, base, head := commandFixture(test)
	if writeError := os.WriteFile(filepath.Join(dir, "corpus/input.a"), []byte("changed"), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	// The command's own limits are read below, and with equal revisions it only compiles, under the longer of them.
	observation := invokeWithOwnLimits(
		test,
		dir,
		nil,
		"--base",
		sha,
		"--head",
		sha,
		"--base-binary",
		head,
		"--head-binary",
		head,
		"--manifest",
		filepath.Join(dir, "manifest.json"),
		"--json",
	)
	var report report
	if decodeError := json.Unmarshal([]byte(observation.Stdout), &report); decodeError != nil {
		test.Fatal(decodeError, observation.Stderr)
	}
	if report.CompileTimeoutSeconds != 45 ||
		report.RuntimeTimeoutSeconds != 10 ||
		report.Programs[0].Head.WallSeconds <= 0 {
		test.Fatal("missing timeout limits or measured command time", report)
	}
	if observation.Exit != 0 || report.Admitted != 0 || report.Programs[0].Class != "accepted-by-both" {
		test.Fatalf("equal revisions failed: %+v %s", report, observation.Stderr)
	}
	// Make the compiler inspect source bytes, so this check separates snapshot use from working-tree use.
	script := `#!/bin/sh
IFS= read -r line < "$2"
case "$line" in *changed*) echo "panic: dirty source" >&2; exit 1;; esac
case "$1" in
admission-lower) exit 0;;
js) printf "console.log('42');\n";;
build) printf '#!/bin/sh\nprintf "42\\n"\n' > "$4.tmp" && chmod +x "$4.tmp" && mv "$4.tmp" "$4";;
esac
`
	writeExecutable(test, head, script)
	observation = invokeCommand(
		test,
		dir,
		"--base",
		sha,
		"--head",
		sha,
		"--base-binary",
		head,
		"--head-binary",
		head,
		"--manifest",
		filepath.Join(dir, "manifest.json"),
		"--json",
	)
	if observation.Exit != 0 {
		test.Fatal("working-tree edits changed inputs", observation.Stderr, observation.Stdout)
	}
	// A newly admitted program must also use head's bytes during runtime comparison.
	observation = invokeCommand(
		test,
		dir,
		"--base",
		sha,
		"--head",
		sha,
		"--base-binary",
		base,
		"--head-binary",
		head,
		"--manifest",
		filepath.Join(dir, "manifest.json"),
		"--json",
	)
	if decodeError := json.Unmarshal([]byte(observation.Stdout), &report); decodeError != nil {
		test.Fatal(decodeError, observation.Stderr)
	}
	if observation.Exit != 0 ||
		report.Verdict != "pass" ||
		report.Admitted != 1 ||
		report.SamplingSize != 1 ||
		report.NodeAgreements != 1 ||
		len(report.Programs) != 1 {
		test.Fatalf("working-tree edits changed runtime inputs: %+v %s", report, observation.Stderr)
	}
	program := report.Programs[0]
	if program.Agree == nil ||
		!*program.Agree ||
		program.Node == nil ||
		program.JavaScript == nil ||
		program.Native == nil ||
		program.Node.Stdout != "42\n" ||
		program.JavaScript.Stdout != "42\n" ||
		program.Native.Stdout != "42\n" {
		test.Fatalf("runtime comparison did not observe head's source: %+v", program)
	}
}
func TestManifestMismatch(test *testing.T) {
	test.Parallel()
	dir, sha, base, head := commandFixture(test)
	data, readError := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if readError != nil {
		test.Fatal(readError)
	}
	var manifest manifest
	if decodeError := json.Unmarshal(data, &manifest); decodeError != nil {
		test.Fatal(decodeError)
	}
	manifest.Corpora[0].Programs[0].Blob = "bad"
	data, encodeError := json.Marshal(manifest)
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	if writeError := os.WriteFile(filepath.Join(dir, "manifest.json"), data, 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	observation := invokeCommand(
		test,
		dir,
		"--base",
		sha,
		"--head",
		sha,
		"--base-binary",
		base,
		"--head-binary",
		head,
		"--manifest",
		filepath.Join(dir, "manifest.json"),
		"--json",
	)
	if observation.Exit == 0 || !strings.Contains(observation.Stderr, "blob mismatch") {
		test.Fatal("blob mismatch admitted", observation)
	}
}

func TestNewlyRefusedIsInformational(test *testing.T) {
	test.Parallel()
	dir, sha, refusing, accepting := commandFixture(test)
	observation := invokeCommand(
		test,
		dir,
		"--base",
		sha,
		"--head",
		sha,
		"--base-binary",
		accepting,
		"--head-binary",
		refusing,
		"--manifest",
		filepath.Join(dir, "manifest.json"),
		"--json",
	)
	var report report
	if decodeError := json.Unmarshal([]byte(observation.Stdout), &report); decodeError != nil {
		test.Fatal(decodeError, observation.Stderr)
	}
	if observation.Exit != 0 ||
		report.Admitted != 0 ||
		report.Verdict != "pass" ||
		report.Programs[0].Class != "newly-refused" {
		test.Fatalf("new refusal failed gate: %+v %s", report, observation.Stderr)
	}
}
func TestEmptyCorpus(test *testing.T) {
	test.Parallel()
	dir, sha, base, head := commandFixture(test)
	manifest := manifest{Sha: sha, Generator: "generator.py", Corpora: []corpus{{Name: "fuzz", Programs: []program{}}}}
	data, encodeError := json.Marshal(manifest)
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	if writeError := os.WriteFile(filepath.Join(dir, "manifest.json"), data, 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	observation := invokeCommand(
		test,
		dir,
		"--base",
		sha,
		"--head",
		sha,
		"--base-binary",
		base,
		"--head-binary",
		head,
		"--manifest",
		filepath.Join(dir, "manifest.json"),
		"--json",
	)
	var report report
	if decodeError := json.Unmarshal([]byte(observation.Stdout), &report); decodeError != nil {
		test.Fatal(decodeError, observation.Stderr)
	}
	if observation.Exit != 0 ||
		report.Admitted != 0 ||
		report.Verdict != "pass" ||
		len(report.Corpora) != 2 ||
		len(report.Programs) != 0 {
		test.Fatalf("empty corpus failed: %+v %s", report, observation.Stderr)
	}
}
func TestCompilerTimeoutIsError(test *testing.T) {
	test.Parallel()
	observation := execute(test.TempDir(), 100*time.Millisecond, "sh", "-c", "while :; do :; done")
	if observation.Error != "timeout" || compileClass(observation) != "error" {
		test.Fatalf("timeout became refusal: %+v", observation)
	}
}

func compilerFixture(test *testing.T) (string, string) {
	test.Helper()
	dir, _, _, _ := commandFixture(test)
	if createDirectoryError := os.MkdirAll(
		filepath.Join(dir, "go/command/adamic"),
		0o755,
	); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	for path, text := range map[string]string{
		"go.mod":                    "module github.com/system-inc/adamic\n\ngo 1.27\n",
		"go/command/adamic/main.go": "package main\nimport \"fmt\"\nfunc main(){fmt.Println(\"C\")}\nfunc compile(string)(*int,int){n:=0;return &n,0}\n",
	} {
		if writeError := os.WriteFile(filepath.Join(dir, path), []byte(text), 0o600); writeError != nil {
			test.Fatal(writeError)
		}
	}
	if _, gitError := git(dir, "add", "go.mod", "go/command/adamic/main.go"); gitError != nil {
		test.Fatal(gitError)
	}
	// A root commit with pinned metadata gives Workshop and every runner the same revision.
	tree, gitError := git(dir, "write-tree")
	if gitError != nil {
		test.Fatal(gitError)
	}
	command := exec.CommandContext(
		test.Context(),
		"git",
		"-c",
		"commit.gpgsign=false",
		"commit-tree",
		tree,
		"-m",
		"built compiler fixture",
	)
	command.Dir = dir
	command.Env = toolchain.GitEnvironment(
		"TZ=UTC",
		"GIT_AUTHOR_NAME=Test",
		"GIT_AUTHOR_EMAIL=test@example.invalid",
		"GIT_COMMITTER_NAME=Test",
		"GIT_COMMITTER_EMAIL=test@example.invalid",
		"GIT_AUTHOR_DATE=2000-01-01T00:00:00Z",
		"GIT_COMMITTER_DATE=2000-01-01T00:00:00Z",
	)
	out, stderr, captureError := child_guard.Capture(test_deadline.Context(test), command)
	if captureError != nil {
		test.Fatalf("%v\n%s", captureError, stderr)
	}
	sha := strings.TrimSpace(string(out))
	if _, gitError := git(dir, "update-ref", "HEAD", sha); gitError != nil {
		test.Fatal(gitError)
	}
	return dir, sha
}

const admissionCompilerOwner = "go/command/adamic_admission_delta TestProduct_AdmissionCompiler"

// Not parallel: build the owner before this package's parallel readers in a developer run.
func TestProduct_AdmissionCompiler(test *testing.T) {
	_, sha := compilerFixture(test)
	build_cache.Product(test, compilerInputs(sha), func(product string) error {
		// Generate the build's inputs inside its trace, rather than reading another test's temporary files.
		root, builtSha := compilerFixture(test)
		if builtSha != sha {
			return fmt.Errorf("fixture revision changed: %s != %s", builtSha, sha)
		}
		return buildCompiler(root, test.TempDir(), sha, "compiler", product)
	})
}

func findAdmissionCompiler(test *testing.T, sha string) string {
	test.Helper()
	directory := build_cache.BuiltElsewhere(test, "the admission compiler", compilerInputs(
		sha,
	), admissionCompilerOwner, func(string) error {
		return fmt.Errorf("admission compiler is %s's to build", admissionCompilerOwner)
	})
	return filepath.Join(directory, "adamic")
}

func TestProduct_AdmissionCompilerReady(test *testing.T) {
	test.Parallel()
	_, sha := compilerFixture(test)
	findAdmissionCompiler(test, sha)
}

func TestBuildRevisions(test *testing.T) {
	test.Parallel()
	dir, sha := compilerFixture(test)
	compiler := findAdmissionCompiler(test, sha)
	// Resolve in the real tree before the helper enters its temporary revision repository.
	observation := invokeCommand(
		test,
		dir,
		"--base",
		sha,
		"--head",
		sha,
		"--base-binary",
		compiler,
		"--head-binary",
		compiler,
		"--corpus",
		"corpus",
		"--json",
	)
	var report report
	if decodeError := json.Unmarshal([]byte(observation.Stdout), &report); decodeError != nil {
		test.Fatal(decodeError, observation.Stderr)
	}
	if observation.Exit != 0 ||
		report.Admitted != 0 ||
		report.Verdict != "pass" ||
		report.Programs[0].Class != "accepted-by-both" {
		test.Fatalf("revision build failed: %+v %s", report, observation.Stderr)
	}
}

// bareMirror is a bare repository at <directory>/<name>.git holding one commit of a single file, the shape of the
// box's mirrors a door job's lay kit lays from, and that commit's sha.
func bareMirror(test *testing.T, directory, name string) string {
	test.Helper()
	source, sha := compilerFixture(test)
	mirror := filepath.Join(directory, name+".git")
	command := exec.Command("git", "clone", "--quiet", "--bare", source, mirror)
	command.Env = toolchain.GitEnvironment()
	if out, combinedOutputError := command.CombinedOutput(); combinedOutputError != nil {
		test.Fatalf("git clone --bare: %v\n%s", combinedOutputError, out)
	}
	return sha
}

// A door job's cohere and TypeScript are plain files the lay kit laid, with no repository of their own, so a revision's
// pinned submodule is checked out from the box's mirror that holds it, a clone sharing the mirror's objects, and the
// mirror is only read (#t7b148j, J-b54e1fs). Mutant: the mirrors' lookup given an empty directory, and the pin is
// named with every place looked in, never git's "invalid reference".
func TestPinnedSubmoduleComesFromTheBoxsMirror(test *testing.T) {
	test.Parallel()
	mirrors := test.TempDir()
	sha := bareMirror(test, mirrors, "cohere")
	laid := test.TempDir() // a laid submodule: plain files, no .git
	target := filepath.Join(test.TempDir(), "cohere")
	laidOut, checkoutPinnedFromError := checkoutPinnedFrom("cohere", sha, target, pinPlaces{
		own:     laid,
		mirrors: []string{mirrors},
	})
	if checkoutPinnedFromError != nil {
		test.Fatalf("checking cohere out from the mirror: %v", checkoutPinnedFromError)
	}
	head, gitError := git(target, "rev-parse", "HEAD")
	if gitError != nil || head != sha {
		test.Fatalf("the checkout is at %q (%v), want the pin %s", head, gitError, sha)
	}
	if _, statError := os.Stat(filepath.Join(mirrors, "cohere.git", "worktrees")); !os.IsNotExist(statError) {
		test.Fatalf("the mirror was written to (it has worktrees/): %v", statError)
	}
	laidOut.undo()
	if _, statError := os.Stat(target); !os.IsNotExist(statError) {
		test.Fatalf("the checkout outlived its cleanup: %v", statError)
	}
	empty := test.TempDir()
	_, checkoutPinnedFromError = checkoutPinnedFrom(
		"cohere",
		sha,
		filepath.Join(test.TempDir(), "cohere"),
		pinPlaces{own: laid, mirrors: []string{empty}},
	)
	if checkoutPinnedFromError == nil ||
		!strings.Contains(checkoutPinnedFromError.Error(), "cohere at "+sha+" is in no repository this box holds") ||
		!strings.Contains(checkoutPinnedFromError.Error(), filepath.Join(empty, "cohere.git")+" (absent)") ||
		!strings.Contains(checkoutPinnedFromError.Error(), laid+" (not a repository of its own)") {
		test.Fatalf("a pin no mirror holds: %v, want it named with every place looked in", checkoutPinnedFromError)
	}
}

// A mirror can hold the pin's commit and still not check it out: Home's shallow
// ~/scratch/system_loom/modules/TypeScript.git clones empty (J-dmtb95y, J-v0705h4), where ~/loom-mirrors holds the pin
// whole. That mirror is one more place looked, with why, and the next is tried. Here the first mirror has lost its
// tree object, so its commit is there and its checkout fails. Mutant: build.go returning the failed checkout's error
// instead of trying the next mirror, and the first checkout below fails.
func TestPinnedSubmoduleSkipsAMirrorThatCannotCheckItOut(test *testing.T) {
	test.Parallel()
	broken, whole := test.TempDir(), test.TempDir()
	sha := bareMirror(test, broken, "cohere")
	if _, gitError := git(
		whole,
		"clone",
		"--quiet",
		"--bare",
		filepath.Join(broken, "cohere.git"),
		filepath.Join(whole, "cohere.git"),
	); gitError != nil {
		test.Fatalf("copying the mirror: %v", gitError)
	}
	tree, gitError := git(filepath.Join(broken, "cohere.git"), "rev-parse", sha+"^{tree}")
	if gitError != nil {
		test.Fatalf("reading the pin's tree: %v", gitError)
	}
	if removeError := os.Remove(
		filepath.Join(broken, "cohere.git", "objects", tree[:2], tree[2:]),
	); removeError != nil {
		test.Fatalf("the tree isn't a loose object in the mirror, so this can't break it: %v", removeError)
	}
	laid := test.TempDir()
	target := filepath.Join(test.TempDir(), "cohere")
	laidOut, checkoutPinnedFromError := checkoutPinnedFrom("cohere", sha, target, pinPlaces{
		own:     laid,
		mirrors: []string{broken, whole},
	})
	if checkoutPinnedFromError != nil {
		test.Fatalf("checking cohere out past the mirror that can't: %v", checkoutPinnedFromError)
	}
	defer laidOut.undo()
	if head, gitError := git(target, "rev-parse", "HEAD"); gitError != nil || head != sha {
		test.Fatalf("the checkout is at %q (%v), want the pin %s", head, gitError, sha)
	}
	_, checkoutPinnedFromError = checkoutPinnedFrom(
		"cohere",
		sha,
		filepath.Join(test.TempDir(), "cohere"),
		pinPlaces{own: laid, mirrors: []string{broken}},
	)
	if checkoutPinnedFromError == nil ||
		!strings.Contains(
			checkoutPinnedFromError.Error(),
			filepath.Join(broken, "cohere.git")+" (holds it, but didn't check it out: ",
		) {
		test.Fatalf(
			"the broken mirror alone: %v, want it named as holding the pin and not checking it out",
			checkoutPinnedFromError,
		)
	}
}
