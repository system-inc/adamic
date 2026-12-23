package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/system-inc/adamic/go/internal/benchmark"
)

// A gameBuilder builds every runner's binary in the work directory, each a named step.
type gameBuilder struct {
	request   gameRequest
	file      gameFile
	directory string // go/performance/
	root      string
	work      string
	adamic    string
}

// floors builds the program that only prints in each language, the four runners' floors.
func (builder gameBuilder) floors() ([]*gameRunner, error) {
	floorDirectory := filepath.Join(builder.work, "floor")
	if createDirectoryError := os.MkdirAll(floorDirectory, 0o755); createDirectoryError != nil {
		return nil, createDirectoryError
	}
	sources := [][2]string{
		{"floor.ts", "console.log(\"0\");\n"},
		{"floor.go", "package main\n\nimport \"fmt\"\n\nfunc main() {\n\tfmt.Println(\"0\")\n}\n"},
		{"floor.rs", "fn main() {\n    println!(\"0\");\n}\n"},
	}
	for _, source := range sources {
		if writeError := os.WriteFile(
			filepath.Join(floorDirectory, source[0]),
			[]byte(source[1]),
			0o644,
		); writeError != nil {
			return nil, writeError
		}
	}
	adamicFloor := filepath.Join(floorDirectory, "adamic-floor")
	if output, stepError := step(
		"building the floor with adamic",
		exec.Command(builder.adamic, "build", filepath.Join(floorDirectory, "floor.ts"), "-o", adamicFloor),
	); stepError != nil {
		return nil, fmt.Errorf("adamic build of the floor: %w %s", stepError, firstLine(string(output)))
	}
	goFloor := filepath.Join(floorDirectory, "go-floor")
	if buildGoError := builder.buildGo("the floor", floorDirectory, "floor.go", goFloor, false); buildGoError != nil {
		return nil, buildGoError
	}
	rustFloor := filepath.Join(floorDirectory, "rust-floor")
	if buildRustError := builder.buildRust(
		"the floor",
		floorDirectory,
		"floor.rs",
		rustFloor,
		nil,
		false,
	); buildRustError != nil {
		return nil, buildRustError
	}
	return []*gameRunner{
		{name: "floor", language: adamicLanguage, command: []string{adamicFloor}, binary: adamicFloor},
		{
			name:     "floor",
			language: nodeLanguage,
			command:  benchmark.NodeCommand(filepath.Join(floorDirectory, "floor.ts"), false, builder.root),
		},
		{name: "floor", language: goLanguage, command: []string{goFloor}, binary: goFloor},
		{name: "floor", language: rustLanguage, command: []string{rustFloor}, binary: rustFloor},
	}, nil
}

// row builds one program's runners. A build that stops makes its runner a gap, with the compiler's
// line, and marks a Go or Rust entry unbuilt; only the work directory failing stops the measurement.
func (builder gameBuilder) row(selected gameProgram) (*gameRow, error) {
	binaries := filepath.Join(builder.work, "bin")
	if createDirectoryError := os.MkdirAll(binaries, 0o755); createDirectoryError != nil {
		return nil, createDirectoryError
	}
	row := &gameRow{benchmark: selected}
	native := &gameRunner{name: adamicLanguage, language: adamicLanguage}
	node := &gameRunner{name: nodeLanguage, language: nodeLanguage}
	source, benchSourceError := benchSource(builder.directory, selected.Adamic)
	if benchSourceError != nil {
		native.failure, node.failure = benchSourceError.Error(), benchSourceError.Error()
	} else {
		native.binary = filepath.Join(binaries, selected.Name+".adamic")
		native.command = []string{native.binary}
		if output, stepError := step(
			"building "+selected.Name+" with adamic",
			exec.Command(builder.adamic, "build", source, "-o", native.binary),
		); stepError != nil {
			native.failure = fmt.Sprintf("adamic build stopped: %v %s", stepError, firstLine(string(output)))
		}
		contents, readError := os.ReadFile(source)
		if readError != nil {
			return nil, readError
		}
		node.command = benchmark.NodeCommand(source, benchmark.ImportsAdamic(string(contents)), builder.root)
	}
	row.runners = append(row.runners, native, node)
	for _, entry := range selected.Entries {
		name := entryName(entry)
		runner := &gameRunner{
			name:     name,
			language: entry.Language,
			binary:   filepath.Join(binaries, selected.Name+"."+name),
		}
		runner.command = []string{runner.binary, strconv.Itoa(selected.Size)}
		what := selected.Name + "'s " + name
		if entry.Pcre {
			runner.environment = builder.request.pcreRun()
		}
		var stopped error
		switch entry.Language {
		case goLanguage:
			stopped = builder.buildGo(
				what,
				filepath.Join(builder.directory, "game"),
				filepath.FromSlash(entry.File),
				runner.binary,
				entry.Pcre,
			)
		case rustLanguage:
			buildDirectory, rustSourceError := builder.rustSource(selected.Name, name, entry.File)
			if rustSourceError != nil {
				return nil, rustSourceError
			}
			stopped = builder.buildRust(
				what,
				buildDirectory,
				selected.Name+".rs",
				runner.binary,
				entry.Crates,
				entry.Pcre,
			)
		}
		if stopped != nil {
			runner.failure = stopped.Error()
			runner.unbuilt = true
		}
		row.runners = append(row.runners, runner)
	}
	return row, nil
}

// rustSource copies a Rust entry to <program>.rs in a directory of its own, as the game copies it:
// rustc names the crate after its file, and fasta.rust-7 isn't a crate's name.
func (builder gameBuilder) rustSource(benchmarkName, name, file string) (string, error) {
	buildDirectory := filepath.Join(builder.work, "rust", benchmarkName+"-"+name)
	if createDirectoryError := os.MkdirAll(buildDirectory, 0o755); createDirectoryError != nil {
		return "", createDirectoryError
	}
	contents, readError := os.ReadFile(filepath.Join(builder.directory, "game", filepath.FromSlash(file)))
	if readError != nil {
		return "", readError
	}
	return buildDirectory, os.WriteFile(filepath.Join(buildDirectory, benchmarkName+".rs"), contents, 0o644)
}

// buildGo builds a Go source as the game did, a bare go build with GOAMD64=v2, holding the toolchain
// to -go's own (`GOTOOLCHAIN=local`) and keeping the repository's workspace and any `GOFLAGS` out of it.
// A source that links `PCRE` gets -pcre's headers and libraries (pcreBuild).
func (builder gameBuilder) buildGo(what, directory, source, binary string, pcre bool) error {
	command := exec.Command(builder.request.goBinary, "build", "-o", binary, source)
	command.Dir = directory
	command.Env = append(
		append(benchmark.Environment(), builder.file.Go.Environment...),
		"GOTOOLCHAIN=local",
		"GOWORK=off",
		"GOFLAGS=",
	)
	command.Env = append(command.Env, builder.request.goModulesBuild()...)
	if pcre {
		command.Env = append(command.Env, builder.request.pcreBuild()...)
	}
	if output, stepError := step("building "+what+" with "+builder.request.goBinary, command); stepError != nil {
		printStopped(what, output)
		return fmt.Errorf("go build stopped: %w %s", stepError, stopLine(string(output)))
	}
	return nil
}

// buildRust builds a Rust source as the game did, with its flags, -L at the crates' directory, and
// --extern for each crate at its pinned version. A source that links `PCRE` gets -L native= at -pcre's
// libraries too, where the linker finds the libpcre2 pcre2-sys names when it was built against them.
func (builder gameBuilder) buildRust(what, directory, source, binary string, crates []string, pcre bool) error {
	arguments := slices.Clone(builder.file.Rust.Flags)
	if builder.request.crates != "" {
		arguments = append(arguments, "-L", builder.request.crates)
	}
	if pcre && builder.request.pcre != "" {
		arguments = append(arguments, "-L", "native="+builder.request.pcreLibraries())
	}
	for _, crate := range crates {
		library, crateLibraryError := crateLibrary(builder.request.crates, crate, builder.file.Crates[crate])
		if crateLibraryError != nil {
			return crateLibraryError
		}
		arguments = append(arguments, "--extern", strings.ReplaceAll(crate, "-", "_")+"="+library)
	}
	arguments = append(arguments, source, "-o", binary)
	command := exec.Command(builder.request.rustc, arguments...)
	command.Dir = directory
	if output, stepError := step("building "+what+" with "+builder.request.rustc, command); stepError != nil {
		printStopped(what, output)
		return fmt.Errorf("rustc stopped: %w %s", stepError, stopLine(string(output)))
	}
	return nil
}
