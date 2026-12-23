package native_runtime

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"

	"github.com/system-inc/adamic/go/compiler/toolchain"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

// jobserverWith makes a jobserver FIFO holding count tokens and opens it, returning it and its path.
func jobserverWith(test *testing.T, count int) (*Jobserver, string) {
	test.Helper()
	path := filepath.Join(test.TempDir(), "jobserver")
	if mkfifoError := syscall.Mkfifo(path, 0o600); mkfifoError != nil {
		test.Fatal(mkfifoError)
	}
	// Opened for reading and writing, as native opens it, so filling it doesn't wait for a reader.
	filler, openError := os.OpenFile(path, os.O_RDWR, 0)
	if openError != nil {
		test.Fatal(openError)
	}
	test.Cleanup(func() {
		if closeError := filler.Close(); closeError != nil {
			test.Error(closeError)
		}
	})
	if _, writeError := filler.Write([]byte(strings.Repeat("+", count))); writeError != nil {
		test.Fatal(writeError)
	}
	jobserver, openJobserverError := OpenJobserver(path)
	if openJobserverError != nil {
		test.Fatal(openJobserverError)
	}
	test.Cleanup(func() {
		if closeError := jobserver.fifo.Close(); closeError != nil {
			test.Error(closeError)
		}
	})
	return jobserver, path
}

// With two tokens, never more than two compiles run at once however many ask, and both tokens are used (#cyew6p3).
// Each compile holds its token until two run at once, so both tokens are used whatever the box's load, and a jobserver
// that never lets a second in is red at the test's teardown. Mutant: the token never taken (eight at once).
func TestCompilesHoldAJobserverTokenEach(test *testing.T) {
	test.Parallel()
	jobserver, _ := jobserverWith(test, 2)
	var running atomic.Int32
	var most atomic.Int32
	paired := make(chan struct{})
	var pair sync.Once
	teardownContext := test_deadline.Context(test)
	var group sync.WaitGroup
	for range 8 {
		group.Add(1)
		go func() {
			defer group.Done()
			holdError := jobserver.Hold(func() error {
				now := running.Add(1)
				for {
					seen := most.Load()
					if now <= seen || most.CompareAndSwap(seen, now) {
						break
					}
				}
				if now >= 2 {
					pair.Do(func() { close(paired) })
				}
				select {
				case <-paired:
				case <-teardownContext.Done():
				}
				running.Add(-1)
				return nil
			})
			if holdError != nil {
				test.Error(holdError)
			}
		}()
	}
	group.Wait()
	if most.Load() != 2 {
		test.Fatalf("%d compiles ran at once on two tokens", most.Load())
	}
}

// A compile that fails, or panics, gives its token back, so the next compile on a one-token jobserver still runs.
// Mutant: the token returned only on success (the next compile waits forever).
func TestAFailedOrPanickingCompileGivesItsTokenBack(test *testing.T) {
	test.Parallel()
	jobserver, _ := jobserverWith(test, 1)
	failed := errors.New("clang failed")
	if holdError := jobserver.Hold(func() error { return failed }); !errors.Is(holdError, failed) {
		test.Fatalf("the compile's error came back as %v", holdError)
	}
	func() {
		defer func() { recover() }()
		holdError := jobserver.Hold(func() error { panic("clang's caller panicked") })
		test.Fatalf("a panicking compile returned %v instead of panicking", holdError)
	}()
	done := make(chan error, 1)
	go func() { done <- jobserver.Hold(func() error { return nil }) }()
	select {
	case holdError := <-done:
		if holdError != nil {
			test.Fatal(holdError)
		}
	case <-test_deadline.Context(test).Done():
		test.Fatal("the next compile is still waiting at the test's deadline for the token a failed or panicking one " +
			"held")
	}
}

// A nil jobserver runs a compile unbounded, as a process given none did before; one that can't be opened is an error
// naming it. Mutant: an unopenable jobserver ignored.
func TestAJobserverThatCantBeOpenedFailsNamingIt(test *testing.T) {
	test.Parallel()
	ran := false
	var none *Jobserver
	if holdError := none.Hold(func() error { ran = true; return nil }); holdError != nil || !ran {
		test.Fatalf("no jobserver: ran %v, %v", ran, holdError)
	}
	missing := filepath.Join(test.TempDir(), "absent")
	if jobserver, openJobserverError := OpenJobserver(
		missing,
	); openJobserverError == nil || jobserver != nil || !strings.Contains(openJobserverError.Error(), missing) {
		test.Fatalf("a missing jobserver: %v, %v", jobserver, openJobserverError)
	}
}

// jobserverVariable is the variable go/compiler/compiler_job_server reads, joined from its words so that no string
// literal in this file names it, since TestNativeReadsNoJobserverVariable reads this file with the rest of the package.
var jobserverVariable = strings.Join([]string{"ADAMIC", "CC", "JOBSERVER"}, "_")

// Native reads no environment for its jobserver (Compiler's condition 3 on #yzwm4rj): no file of
// go/compiler/native_runtime or go/compiler/native, their tests included, names the variable, which
// go/compiler/compiler_job_server alone reads, and nothing in jobserver.go reads the environment at all. Mutant:
// withCompilerToken's os.Getenv of the variable back in jobserver.go.
func TestNativeReadsNoJobserverVariable(test *testing.T) {
	test.Parallel()
	files, globError := filepath.Glob("*.go")
	if globError != nil || len(files) == 0 {
		test.Fatal(files, globError)
	}
	// Reads: go/compiler/native/*.go
	emitter, globError := filepath.Glob(filepath.Join("..", "native", "*.go"))
	if globError != nil || len(emitter) == 0 {
		test.Fatal(emitter, globError)
	}
	files = append(files, emitter...)
	for _, name := range files {
		parsed, parseFileError := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if parseFileError != nil {
			test.Fatal(parseFileError)
		}
		ast.Inspect(parsed, func(node ast.Node) bool {
			switch node := node.(type) {
			case *ast.BasicLit:
				if node.Kind == token.STRING && strings.Contains(node.Value, jobserverVariable) {
					test.Errorf(
						"%s names %s: native reads no environment for its jobserver, go/compiler/compiler_job_server does",
						name,
						jobserverVariable,
					)
				}
			case *ast.SelectorExpr:
				if identifier, ok := node.X.(*ast.Ident); ok &&
					name == "jobserver.go" &&
					identifier.Name == "os" &&
					slices.Contains([]string{"Getenv", "LookupEnv", "Environ"}, node.Sel.Name) {
					test.Errorf("jobserver.go reads the environment (os.%s)", node.Sel.Name)
				}
			}
			return true
		})
	}
}

// childVariable marks a run of this test binary as a jobserver child (inChild): the process's jobserver is set once, so
// each test that sets it runs in a process of its own.
const childVariable = "ADAMIC_NATIVE_JOBSERVER_CHILD"

// inChild runs this test binary again for the one test named, with environment added, and returns its output. A run
// that fails, or one still running when test_deadline's teardown kills its process group before go test's alarm, fails
// test, naming it. The child runs with no jobserver variable, so a FIFO the unit names can never set the child's
// jobserver before its test does, whatever package of its binary reads the variable.
func inChild(test *testing.T, name string, environment ...string) string {
	test.Helper()
	command := exec.CommandContext(test.Context(), os.Args[0], "-test.run", "^"+name+"$", "-test.count=1", "-test.v")
	inherited := slices.DeleteFunc(
		os.Environ(),
		func(entry string) bool { return strings.HasPrefix(entry, jobserverVariable+"=") },
	)
	command.Env = append(append(inherited, childVariable+"=1"), environment...)
	teardownContext := test_deadline.Context(test)
	stdout, stderr, captureError := child_guard.Capture(teardownContext, command)
	output := string(stdout) + string(stderr)
	// A run the teardown killed is a hang, and never reads as the child's failure alone.
	if teardownContext.Err() != nil {
		test.Fatalf("%s ran until the test's deadline, waiting on a token it shouldn't need:\n%s", name, output)
	}
	if captureError != nil || !strings.Contains(string(stdout), "--- PASS: "+name) {
		test.Fatalf("%s: %v\n%s", name, captureError, output)
	}
	return output
}

// asChild says whether this run is a child of its own (inChild), which sets the process's jobserver. A test meant only
// for one returns at once otherwise, as the house's child tests do, never a skip the census would refuse
// (chg_zkj3gd91's red).
func asChild() bool {
	return os.Getenv(childVariable) != ""
}

// The process's jobserver is set once (Compiler's addition 1 on #yzwm4rj): the same again changes nothing, and another
// is ErrorJobserverSet, so nothing swaps the bound mid-run. Mutant: a second UseJobserver replacing the first.
func TestTheProcessJobserverIsSetOnce(test *testing.T) {
	test.Parallel()
	inChild(test, "TestTheProcessJobserverIsSetOnceChild")
}

func TestTheProcessJobserverIsSetOnceChild(test *testing.T) {
	test.Parallel()
	if !asChild() {
		return
	}
	first, _ := jobserverWith(test, 1)
	second, _ := jobserverWith(test, 1)
	if useJobserverError := UseJobserver(first, nil); useJobserverError != nil {
		test.Fatal(useJobserverError)
	}
	if useJobserverError := UseJobserver(first, nil); useJobserverError != nil {
		test.Fatalf("the same jobserver again: %v", useJobserverError)
	}
	if useJobserverError := UseJobserver(second, nil); !errors.Is(useJobserverError, ErrorJobserverSet) {
		test.Fatalf("another jobserver: %v", useJobserverError)
	}
	if got, defaultJobserverError := DefaultJobserver(); got != first || defaultJobserverError != nil {
		test.Fatalf("the process's jobserver is %v, %v, want the first", got, defaultJobserverError)
	}
}

// A jobserver that couldn't be opened fails every compile under the process's (condition 2): the runtime cache's build,
// which go/compiler/native's Build links, returns why, never builds unbounded. Mutant: the open's error dropped by
// UseJobserver.
func TestAProcessJobserverThatCouldntBeOpenedFailsTheBuild(test *testing.T) {
	test.Parallel()
	inChild(test, "TestAProcessJobserverThatCouldntBeOpenedFailsTheBuildChild")
}

func TestAProcessJobserverThatCouldntBeOpenedFailsTheBuildChild(test *testing.T) {
	test.Parallel()
	if !asChild() {
		return
	}
	_, failed := OpenJobserver(filepath.Join(test.TempDir(), "absent"))
	if useJobserverError := UseJobserver(nil, failed); useJobserverError != nil {
		test.Fatal(useJobserverError)
	}
	// The header scan the cache's key reads is the first clang it runs, before any archive is looked for, so no archive
	// another run left in a cache can stand in for the compile.
	_, runtimeLibraryError := RuntimeLibrary("", Options{})
	if runtimeLibraryError == nil ||
		!errors.Is(runtimeLibraryError, failed) && !strings.Contains(runtimeLibraryError.Error(), "absent") {
		test.Fatalf("a build under a jobserver that couldn't be opened: %v", runtimeLibraryError)
	}
}

// The archive's build never falls back to the process's jobserver (Node's rail and Compiler's addition 3 on #yzwm4rj):
// handed nil, RuntimeRequest.Build compiles unbounded, whatever the process's is, even one holding no token at all,
// which any compile that took it would wait on for ever. Mutant: CompileRuntime taking the process's when handed nil.
func TestTheArchiveBuildNeverFallsBackToTheProcessJobserver(test *testing.T) {
	test.Parallel()
	inChild(test, "TestTheArchiveBuildNeverFallsBackToTheProcessJobserverChild")
}

func TestTheArchiveBuildNeverFallsBackToTheProcessJobserverChild(test *testing.T) {
	test.Parallel()
	if !asChild() {
		return
	}
	// The request first: its header scan runs under the process's jobserver, which is none yet.
	request, runtimeRequestForError := RuntimeRequestFor(Options{})
	if runtimeRequestForError != nil {
		test.Fatal(runtimeRequestForError)
	}
	empty, _ := jobserverWith(test, 0)
	if useJobserverError := UseJobserver(empty, nil); useJobserverError != nil {
		test.Fatal(useJobserverError)
	}
	if buildError := request.Build(test.TempDir(), 4, nil); buildError != nil {
		test.Fatal(buildError)
	}
}

// The jobserver never reaches the bytes or a key (Compiler's condition 4 on #yzwm4rj, the proof lever 3's census leans
// on): the release runtime archive is built three times, each in a process of its own, under no jobserver, one of 1
// token and one of 8, with clang reached through a wrapper that records every argument it's given and the directory it
// runs in. Every file of the archive's directory, runtime.a included, is byte-identical, every clang command line is
// the same once each run's random build directory is named alike, and the request's Parts and Portable are the same.
// Mutants: a flag added to the compile when a jobserver is open (the objects and the arguments differ); the token count
// reaching an argument.
func TestTheJobserverNeverReachesTheBytes(test *testing.T) {
	test.Parallel()
	clang, pathError := toolchain.Path("clang")
	if pathError != nil {
		test.Skip("no clang: ", pathError)
	}
	tools := filepath.Join(test.TempDir(), "tools")
	if createDirectoryError := os.MkdirAll(filepath.Join(tools, "bin"), 0o755); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	if archiver := filepath.Join(filepath.Dir(clang), "llvm-ar"); fileRuns(archiver) {
		if symlinkError := os.Symlink(archiver, filepath.Join(tools, "bin", "llvm-ar")); symlinkError != nil {
			test.Fatal(symlinkError)
		}
	}
	_, one := jobserverWith(test, 1)
	_, eight := jobserverWith(test, 8)
	type built struct{ files, commands, parts string }
	runs := map[string]built{}
	for _, jobserver := range []struct{ name, path string }{{"none", ""}, {"1 token", one}, {"8 tokens", eight}} {
		directory := test.TempDir()
		// The log's directory is written into the wrapper, since clang runs under toolchain.Environment, which passes
		// no variable of ours, and each clang writes its own file in it, named by its pid, so compiles at once never
		// interleave. The wrapper stays at one path, so the compiler every run names is the same.
		log := filepath.Join(test.TempDir(), "clang")
		wrapper := "#!/bin/sh\n{ printf 'directory %s\\n' \"$PWD\"; for argument in \"$@\"; do printf 'argument " +
			"%s\\n' \"$argument\"; done; printf 'end\\n'; } > " +
			strconv.Quote(log) + "/$$\nexec " + strconv.Quote(clang) + " \"$@\"\n"
		if createDirectoryError := os.MkdirAll(log, 0o755); createDirectoryError != nil {
			test.Fatal(createDirectoryError)
		}
		if writeError := child_guard.WriteProgram(
			filepath.Join(tools, "bin", "clang"),
			[]byte(wrapper),
		); writeError != nil {
			test.Fatal(writeError)
		}
		inChild(test, "TestTheJobserverNeverReachesTheBytesChild", "ADAMIC_TOOLS="+tools,
			"ADAMIC_NATIVE_JOBSERVER_FIFO="+jobserver.path, "ADAMIC_NATIVE_ARCHIVE="+directory)
		files, readDirectoryError := os.ReadDir(directory)
		if readDirectoryError != nil || len(files) == 0 {
			test.Fatal(jobserver.name, files, readDirectoryError)
		}
		var listing strings.Builder
		for _, file := range files {
			content, readError := os.ReadFile(filepath.Join(directory, file.Name()))
			if readError != nil {
				test.Fatal(readError)
			}
			fmt.Fprintf(&listing, "%s %x\n", file.Name(), sha256.Sum256(content))
		}
		commands, readCommandsError := readCommands(log)
		if readCommandsError != nil {
			test.Fatal(readCommandsError)
		}
		parts, readError := os.ReadFile(directory + ".parts")
		if readError != nil {
			test.Fatal(readError)
		}
		runs[jobserver.name] = built{listing.String(), sameDirectories(string(commands), directory), string(parts)}
	}
	if !strings.Contains(runs["none"].files, "runtime.a ") || strings.Count(runs["none"].commands, "end\n") < 2 {
		test.Fatalf("the archive or its commands weren't recorded:\n%s\n%s", runs["none"].files, runs["none"].commands)
	}
	for _, name := range []string{"1 token", "8 tokens"} {
		if runs[name].files != runs["none"].files {
			test.Errorf(
				"under a jobserver of %s the archive's files differ:\n%s\nfrom none's:\n%s",
				name,
				runs[name].files,
				runs["none"].files,
			)
		}
		if runs[name].commands != runs["none"].commands {
			test.Errorf(
				"under a jobserver of %s clang was run otherwise:\n%s\nfrom none's:\n%s",
				name,
				runs[name].commands,
				runs["none"].commands,
			)
		}
		if runs[name].parts != runs["none"].parts {
			test.Errorf("under a jobserver of %s the request's key parts differ", name)
		}
	}
}

// TestTheJobserverNeverReachesTheBytesChild builds the release archive into ADAMIC_NATIVE_ARCHIVE under the process's
// jobserver and the handed one, both the FIFO ADAMIC_NATIVE_JOBSERVER_FIFO names (none when it's empty), and writes the
// request's Parts and Portable beside it.
func TestTheJobserverNeverReachesTheBytesChild(test *testing.T) {
	test.Parallel()
	if !asChild() {
		return
	}
	var jobserver *Jobserver
	if path := os.Getenv("ADAMIC_NATIVE_JOBSERVER_FIFO"); path != "" {
		var openJobserverError error
		if jobserver, openJobserverError = OpenJobserver(path); openJobserverError != nil {
			test.Fatal(openJobserverError)
		}
	}
	if useJobserverError := UseJobserver(jobserver, nil); useJobserverError != nil {
		test.Fatal(useJobserverError)
	}
	request, runtimeRequestForError := RuntimeRequestFor(Options{})
	if runtimeRequestForError != nil {
		test.Fatal(runtimeRequestForError)
	}
	directory := os.Getenv("ADAMIC_NATIVE_ARCHIVE")
	if buildError := request.Build(directory, 4, jobserver); buildError != nil {
		test.Fatal(buildError)
	}
	parts := strings.Join(request.Parts, "\n") + "\n--\n" + strings.Join(request.Portable, "\n") + "\n"
	if writeError := os.WriteFile(directory+".parts", []byte(parts), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
}

// fileRuns says whether path is a file anyone may run.
func fileRuns(path string) bool {
	info, statError := os.Stat(path)
	return statError == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0
}

// temporaryName is a random name a build gives its own directories (os.MkdirTemp's), which differ run to run.
var temporaryName = regexp.MustCompile(`(adamic-[a-z-]+-|\.build-|\.unit-)[0-9]+`)

// sameDirectories is commands, clang's recorded command lines, with archive (the directory the archive is built in)
// and every random temporary name spelled alike, so two runs' command lines compare. The commands are sorted, since
// the archive's units compile in whatever order they start.
func sameDirectories(commands, archive string) string {
	spelled := strings.ReplaceAll(commands, archive, "<archive>")
	if resolved, resolveSymlinksError := filepath.EvalSymlinks(archive); resolveSymlinksError == nil {
		spelled = strings.ReplaceAll(spelled, resolved, "<archive>")
	}
	spelled = temporaryName.ReplaceAllString(spelled, "${1}<random>")
	lines := strings.SplitAfter(spelled, "end\n")
	slices.Sort(lines)
	return strings.Join(lines, "")
}

// readCommands is every clang command line a run recorded, one file each in directory.
func readCommands(directory string) (string, error) {
	entries, readDirectoryError := os.ReadDir(directory)
	if readDirectoryError != nil {
		return "", readDirectoryError
	}
	var commands strings.Builder
	for _, entry := range entries {
		content, readError := os.ReadFile(filepath.Join(directory, entry.Name()))
		if readError != nil {
			return "", readError
		}
		commands.Write(content)
	}
	return commands.String(), nil
}
