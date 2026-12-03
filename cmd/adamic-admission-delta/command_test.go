package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/system-inc/adamic/internal/buildcache"
	"github.com/system-inc/adamic/internal/toolchain"
)

// Not parallel: the child helper exits the test process after running the command.
func TestCommandHelper(test *testing.T) {
	if os.Getenv("ADMISSION_COMMAND_HELPER") == "" {
		test.Parallel()
		return
	}
	var args []string
	if err := json.Unmarshal([]byte(os.Getenv("ADMISSION_COMMAND_ARGS")), &args); err != nil {
		os.Exit(2)
	}
	os.Exit(exitCode(run(args)))
}

// Exclude forks until the writable descriptor is closed; rename alone preserves its inode.
func writeExecutable(test *testing.T, path, script string) {
	test.Helper()
	var temporary string
	defer func() {
		if temporary != "" {
			os.Remove(temporary)
		}
	}()
	func() {
		syscall.ForkLock.Lock()
		defer syscall.ForkLock.Unlock()
		file, err := os.CreateTemp(filepath.Dir(path), ".executable-*")
		if err != nil {
			test.Fatal(err)
		}
		temporary = file.Name()
		if _, err := file.WriteString(script); err != nil {
			file.Close()
			test.Fatal(err)
		}
		if err := file.Chmod(0700); err != nil {
			file.Close()
			test.Fatal(err)
		}
		if err := file.Close(); err != nil {
			test.Fatal(err)
		}
	}()
	if err := os.Rename(temporary, path); err != nil {
		test.Fatal(err)
	}
}

func commandFixture(test *testing.T) (string, string, string, string) {
	test.Helper()
	dir := test.TempDir()
	write := func(path, text string) {
		test.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, path)), 0755); err != nil {
			test.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, path), []byte(text), 0755); err != nil {
			test.Fatal(err)
		}
	}
	write(
		"cloud/admission-corpus/negative-witnesses.json",
		`{ "_comment": "Adding an entry is a ruling routed to @system_adamic", "witnesses": {} }`,
	)
	write(
		"cloud/admission-corpus/runtime-notyet-stops.json",
		`{ "_comment": "Adding an entry is a ruling routed to @system_adamic", "stops": {} }`,
	)
	write(
		"internal/oracle/testdata/backend_divergences.json",
		`{ "_comment": "Adding a row is a ruling routed to @system_adamic", "divergences": [] }`,
	)
	write("corpus/input.a", "console.log('42');\n")
	write(
		"oracle/node.mjs",
		"import {readFileSync} from 'node:fs';console.log(readFileSync(process.argv[2],'utf8').includes('42')?'42':'changed');\n",
	)
	write("generator.py", "# pinned generator\n")
	for _, args := range [][]string{
		{"init", "-q"},
		{"config", "user.email", "test@example.invalid"},
		{"config", "user.name", "Test"},
		{"add", "."},
		{"commit", "-qm", "fixture"},
	} {
		if _, err := git(dir, args...); err != nil {
			test.Fatal(err)
		}
	}
	sha, err := git(dir, "rev-parse", "HEAD")
	if err != nil {
		test.Fatal(err)
	}
	blob, err := git(dir, "rev-parse", "HEAD:corpus/input.a")
	if err != nil {
		test.Fatal(err)
	}
	m := manifest{SHA: sha, Generator: "generator.py", Corpora: []corpus{
		{Name: "witnesses", Programs: []program{{Path: "corpus/input.a", Blob: blob}}},
		{Name: "fuzz", Programs: []program{}},
	}}
	data, err := json.Marshal(m)
	if err != nil {
		test.Fatal(err)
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
func invokeCommand(test *testing.T, dir string, args ...string) observation {
	test.Helper()
	return invokeCommandWith(test, dir, nil, args...)
}

// invokeCommandWith runs the command with environment appended to the test's, returning its own exit code.
func invokeCommandWith(test *testing.T, dir string, environment []string, args ...string) observation {
	test.Helper()
	exe, err := os.Executable()
	if err != nil {
		test.Fatal(err)
	}
	// Fake compilers implement the lowering adapter contract explicitly.
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "--base-binary" {
			args = append(args, "--base-lower-binary", args[i+1])
		}
		if args[i] == "--head-binary" {
			args = append(args, "--head-lower-binary", args[i+1])
		}
	}
	data, err := json.Marshal(args)
	if err != nil {
		test.Fatal(err)
	}
	// A bound for a hang, never the clock a test reads: the timeout tests time out two commands at 4s and retry
	// both alone, about 16s, and the 4s leaves the real node room on a loaded box (timeout_retry_test.go).
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, exe, "-test.run=^TestCommandHelper$")
	command.Dir = dir
	command.Env = append(
		append(os.Environ(), "ADMISSION_COMMAND_HELPER=1", "ADMISSION_COMMAND_ARGS="+string(data)),
		environment...,
	)
	var out, errors bytes.Buffer
	command.Stdout = &out
	command.Stderr = &errors
	err = command.Run()
	code := 0
	if exit, ok := err.(*exec.ExitError); ok {
		code = exit.ExitCode()
	} else if err != nil {
		test.Fatal(err)
	}
	return observation{Exit: code, Stdout: out.String(), Stderr: errors.String()}
}
func TestNewAdmissionMismatch(test *testing.T) {
	test.Parallel()
	dir, sha, base, head := commandFixture(test)
	o := invokeCommand(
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
		"--timeout",
		"2s",
		"--budget",
		"1",
	)
	var r report
	if err := json.Unmarshal([]byte(o.Stdout), &r); err != nil {
		test.Fatalf("%v: %s %s", err, o.Stdout, o.Stderr)
	}
	if o.Exit != 1 || r.Verdict != "fail" || r.Void || r.Admitted != 1 || r.SamplingSize != 1 || r.Omitted != 0 {
		test.Fatalf("missed mismatch, or charged it as other than a red: exit %d %+v %s", o.Exit, r, o.Stderr)
	}
	p := r.Programs[0]
	if p.Agree == nil ||
		*p.Agree ||
		p.Node.Stdout != "42\n" ||
		p.JavaScript.Stdout != "42\n" ||
		p.Native.Stdout != "41\n" {
		test.Fatalf("observations: %+v", p)
	}
	if r.GeneratorBlob == "" || r.ManifestBlob == "" || len(r.Corpora[2].Programs) != 0 {
		test.Fatal("missing provenance or empty corpus")
	}
}
func TestHeadInputIsolation(test *testing.T) {
	test.Parallel()
	dir, sha, base, head := commandFixture(test)
	if err := os.WriteFile(filepath.Join(dir, "corpus/input.a"), []byte("changed"), 0600); err != nil {
		test.Fatal(err)
	}
	o := invokeCommand(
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
	var r report
	if err := json.Unmarshal([]byte(o.Stdout), &r); err != nil {
		test.Fatal(err, o.Stderr)
	}
	if r.CompileTimeoutSeconds != 45 || r.RuntimeTimeoutSeconds != 10 || r.Programs[0].Head.WallSeconds <= 0 {
		test.Fatal("missing timeout limits or measured command time", r)
	}
	if o.Exit != 0 || r.Admitted != 0 || r.Programs[0].Class != "accepted-by-both" {
		test.Fatalf("equal revisions failed: %+v %s", r, o.Stderr)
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
	o = invokeCommand(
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
	if o.Exit != 0 {
		test.Fatal("working-tree edits changed inputs", o.Stderr, o.Stdout)
	}
	// A newly admitted program must also use head's bytes during runtime comparison.
	o = invokeCommand(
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
	if err := json.Unmarshal([]byte(o.Stdout), &r); err != nil {
		test.Fatal(err, o.Stderr)
	}
	if o.Exit != 0 ||
		r.Verdict != "pass" ||
		r.Admitted != 1 ||
		r.SamplingSize != 1 ||
		r.NodeAgreements != 1 ||
		len(r.Programs) != 1 {
		test.Fatalf("working-tree edits changed runtime inputs: %+v %s", r, o.Stderr)
	}
	p := r.Programs[0]
	if p.Agree == nil ||
		!*p.Agree ||
		p.Node == nil ||
		p.JavaScript == nil ||
		p.Native == nil ||
		p.Node.Stdout != "42\n" ||
		p.JavaScript.Stdout != "42\n" ||
		p.Native.Stdout != "42\n" {
		test.Fatalf("runtime comparison did not observe head's source: %+v", p)
	}
}
func TestManifestMismatch(test *testing.T) {
	test.Parallel()
	dir, sha, base, head := commandFixture(test)
	data, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		test.Fatal(err)
	}
	var m manifest
	if err = json.Unmarshal(data, &m); err != nil {
		test.Fatal(err)
	}
	m.Corpora[0].Programs[0].Blob = "bad"
	data, err = json.Marshal(m)
	if err != nil {
		test.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "manifest.json"), data, 0600); err != nil {
		test.Fatal(err)
	}
	o := invokeCommand(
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
	if o.Exit == 0 || !strings.Contains(o.Stderr, "blob mismatch") {
		test.Fatal("blob mismatch admitted", o)
	}
}

func TestNewlyRefusedIsInformational(test *testing.T) {
	test.Parallel()
	dir, sha, refusing, accepting := commandFixture(test)
	o := invokeCommand(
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
	var r report
	if err := json.Unmarshal([]byte(o.Stdout), &r); err != nil {
		test.Fatal(err, o.Stderr)
	}
	if o.Exit != 0 || r.Admitted != 0 || r.Verdict != "pass" || r.Programs[0].Class != "newly-refused" {
		test.Fatalf("new refusal failed gate: %+v %s", r, o.Stderr)
	}
}
func TestEmptyCorpus(test *testing.T) {
	test.Parallel()
	dir, sha, base, head := commandFixture(test)
	m := manifest{SHA: sha, Generator: "generator.py", Corpora: []corpus{{Name: "fuzz", Programs: []program{}}}}
	data, err := json.Marshal(m)
	if err != nil {
		test.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "manifest.json"), data, 0600); err != nil {
		test.Fatal(err)
	}
	o := invokeCommand(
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
	var r report
	if err = json.Unmarshal([]byte(o.Stdout), &r); err != nil {
		test.Fatal(err, o.Stderr)
	}
	if o.Exit != 0 || r.Admitted != 0 || r.Verdict != "pass" || len(r.Corpora) != 2 || len(r.Programs) != 0 {
		test.Fatalf("empty corpus failed: %+v %s", r, o.Stderr)
	}
}
func TestCompilerTimeoutIsError(test *testing.T) {
	test.Parallel()
	o := execute(test.TempDir(), 100*time.Millisecond, "sh", "-c", "while :; do :; done")
	if o.Error != "timeout" || compileClass(o) != "error" {
		test.Fatalf("timeout became refusal: %+v", o)
	}
}

func compilerFixture(test *testing.T) (string, string) {
	test.Helper()
	dir, _, _, _ := commandFixture(test)
	if err := os.MkdirAll(filepath.Join(dir, "cmd/adamic"), 0755); err != nil {
		test.Fatal(err)
	}
	for path, text := range map[string]string{
		"go.mod":             "module github.com/system-inc/adamic\n\ngo 1.27\n",
		"cmd/adamic/main.go": "package main\nimport \"fmt\"\nfunc main(){fmt.Println(\"C\")}\nfunc compile(string)(*int,int){n:=0;return &n,0}\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, path), []byte(text), 0600); err != nil {
			test.Fatal(err)
		}
	}
	if _, err := git(dir, "add", "go.mod", "cmd/adamic/main.go"); err != nil {
		test.Fatal(err)
	}
	// A root commit with pinned metadata gives Workshop and every runner the same revision.
	tree, err := git(dir, "write-tree")
	if err != nil {
		test.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	command := exec.CommandContext(
		ctx,
		"git",
		"-c",
		"commit.gpgsign=false",
		"commit-tree",
		tree,
		"-m",
		"built compiler fixture",
	)
	command.Dir = dir
	command.Env = toolchain.GitEnv(
		"TZ=UTC",
		"GIT_AUTHOR_NAME=Test",
		"GIT_AUTHOR_EMAIL=test@example.invalid",
		"GIT_COMMITTER_NAME=Test",
		"GIT_COMMITTER_EMAIL=test@example.invalid",
		"GIT_AUTHOR_DATE=2000-01-01T00:00:00Z",
		"GIT_COMMITTER_DATE=2000-01-01T00:00:00Z",
	)
	out, err := command.Output()
	if err != nil {
		test.Fatal(err)
	}
	sha := strings.TrimSpace(string(out))
	if _, err := git(dir, "update-ref", "HEAD", sha); err != nil {
		test.Fatal(err)
	}
	return dir, sha
}

const admissionCompilerOwner = "cmd/adamic-admission-delta TestProduct_AdmissionCompiler"

// Not parallel: build the owner before this package's parallel readers in a developer run.
func TestProduct_AdmissionCompiler(test *testing.T) {
	_, sha := compilerFixture(test)
	buildcache.Product(test, compilerInputs(sha), func(product string) error {
		// Generate the build's inputs inside its trace, rather than reading another test's temporary files.
		root, builtSHA := compilerFixture(test)
		if builtSHA != sha {
			return fmt.Errorf("fixture revision changed: %s != %s", builtSHA, sha)
		}
		return buildCompiler(root, test.TempDir(), sha, "compiler", product)
	})
}

func findAdmissionCompiler(test *testing.T, sha string) string {
	test.Helper()
	directory := buildcache.BuiltElsewhere(test, "the admission compiler", compilerInputs(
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
	o := invokeCommand(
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
	var r report
	if err := json.Unmarshal([]byte(o.Stdout), &r); err != nil {
		test.Fatal(err, o.Stderr)
	}
	if o.Exit != 0 || r.Admitted != 0 || r.Verdict != "pass" || r.Programs[0].Class != "accepted-by-both" {
		test.Fatalf("revision build failed: %+v %s", r, o.Stderr)
	}
}

// bareMirror is a bare repository at <directory>/<name>.git holding one commit of a single file, the shape of the
// box's mirrors a door job's lay kit lays from, and that commit's sha.
func bareMirror(test *testing.T, directory, name string) string {
	test.Helper()
	source, sha := compilerFixture(test)
	mirror := filepath.Join(directory, name+".git")
	command := exec.Command("git", "clone", "--quiet", "--bare", source, mirror)
	command.Env = toolchain.GitEnv()
	if out, err := command.CombinedOutput(); err != nil {
		test.Fatalf("git clone --bare: %v\n%s", err, out)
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
	cleanup, err := checkoutPinnedFrom("cohere", sha, laid, target, []string{mirrors})
	if err != nil {
		test.Fatalf("checking cohere out from the mirror: %v", err)
	}
	head, err := git(target, "rev-parse", "HEAD")
	if err != nil || head != sha {
		test.Fatalf("the checkout is at %q (%v), want the pin %s", head, err, sha)
	}
	if _, err := os.Stat(filepath.Join(mirrors, "cohere.git", "worktrees")); !os.IsNotExist(err) {
		test.Fatalf("the mirror was written to (it has worktrees/): %v", err)
	}
	cleanup()
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		test.Fatalf("the checkout outlived its cleanup: %v", err)
	}
	empty := test.TempDir()
	_, err = checkoutPinnedFrom("cohere", sha, laid, filepath.Join(test.TempDir(), "cohere"), []string{empty})
	if err == nil ||
		!strings.Contains(err.Error(), "cohere at "+sha+" is in no repository this box holds") ||
		!strings.Contains(err.Error(), filepath.Join(empty, "cohere.git")+" (absent)") ||
		!strings.Contains(err.Error(), laid+" (not a repository of its own)") {
		test.Fatalf("a pin no mirror holds: %v, want it named with every place looked in", err)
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
	if _, err := git(
		whole,
		"clone",
		"--quiet",
		"--bare",
		filepath.Join(broken, "cohere.git"),
		filepath.Join(whole, "cohere.git"),
	); err != nil {
		test.Fatalf("copying the mirror: %v", err)
	}
	tree, err := git(filepath.Join(broken, "cohere.git"), "rev-parse", sha+"^{tree}")
	if err != nil {
		test.Fatalf("reading the pin's tree: %v", err)
	}
	if err := os.Remove(filepath.Join(broken, "cohere.git", "objects", tree[:2], tree[2:])); err != nil {
		test.Fatalf("the tree isn't a loose object in the mirror, so this can't break it: %v", err)
	}
	laid := test.TempDir()
	target := filepath.Join(test.TempDir(), "cohere")
	cleanup, err := checkoutPinnedFrom("cohere", sha, laid, target, []string{broken, whole})
	if err != nil {
		test.Fatalf("checking cohere out past the mirror that can't: %v", err)
	}
	defer cleanup()
	if head, err := git(target, "rev-parse", "HEAD"); err != nil || head != sha {
		test.Fatalf("the checkout is at %q (%v), want the pin %s", head, err, sha)
	}
	_, err = checkoutPinnedFrom("cohere", sha, laid, filepath.Join(test.TempDir(), "cohere"), []string{broken})
	if err == nil ||
		!strings.Contains(err.Error(), filepath.Join(broken, "cohere.git")+" (holds it, but didn't check it out: ") {
		test.Fatalf("the broken mirror alone: %v, want it named as holding the pin and not checking it out", err)
	}
}
