package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/adamic/go/internal/benchmark"
)

// gameConfiguration is go/performance/game/programs.json, read and checked the way -game reads it.
func gameConfiguration(test *testing.T) gameFile {
	test.Helper()
	file, loadGameError := loadGame(filepath.Join("game", "programs.json"))
	if loadGameError != nil {
		test.Fatal(loadGameError)
	}
	return file
}

// The configuration parses, holds together, and names only files that are there: every entry is a
// vendored file, every vendored file exists, every Adamic source and input generator is a go/performance/
// program, and nothing in go/performance/game is unaccounted for, neither vendored nor one of its own files.
func TestTheGameConfigurationNamesOnlyVendoredFilesThatExist(test *testing.T) {
	test.Parallel()
	file := gameConfiguration(test)
	vendored := map[string]bool{}
	for _, listed := range file.Vendored {
		vendored[listed.Path] = true
		if _, statError := os.Stat(filepath.Join("game", filepath.FromSlash(listed.Path))); statError != nil {
			test.Errorf("programs.json vendors %s, which isn't there: %v", listed.Path, statError)
		}
	}
	for _, benchmark := range file.Programs {
		if _, benchSourceError := benchSource(".", benchmark.Adamic); benchSourceError != nil {
			test.Errorf("%s: %v", benchmark.Name, benchSourceError)
		}
		if benchmark.Input != nil {
			if _, benchSourceError := benchSource(".", benchmark.Input.Generator); benchSourceError != nil {
				test.Errorf("%s's input: %v", benchmark.Name, benchSourceError)
			}
		}
		if !vendored[benchmark.Name+"/LICENSE"] {
			test.Errorf("%s's LICENSE isn't vendored beside its entries", benchmark.Name)
		}
		for _, entry := range benchmark.Entries {
			if !vendored[entry.File] {
				test.Errorf("%s names %s, which isn't vendored", benchmark.Name, entry.File)
			}
		}
	}
	if !vendored["LICENSE"] {
		test.Error("the game's root LICENSE isn't vendored")
	}
	ours := []string{"README.md", "programs.json", "go.mod", "go.sum", ".gitattributes", "lay-toolchains.sh"}
	// This lists the whole folder, so a file added or removed there moves the key.
	// Reads paths: go/performance/game/*
	walkError := filepath.WalkDir("game", func(path string, entry fs.DirEntry, pathError error) error {
		if pathError != nil {
			return pathError
		}
		relative := filepath.ToSlash(strings.TrimPrefix(path, "game"+string(filepath.Separator)))
		if entry.IsDir() {
			if relative == "rust-deps" {
				return filepath.SkipDir
			}
			return nil
		}
		if !vendored[relative] && !slices.Contains(ours, relative) {
			test.Errorf(
				"go/performance/game/%s is neither vendored in programs.json nor one of go/performance/game's own files",
				relative,
			)
		}
		return nil
	})
	if walkError != nil {
		test.Fatal(walkError)
	}
}

// Every vendored file is the archive's bytes: its sha256 is the one programs.json records, read from
// the game's archive when the file was vendored, so an edit, a line-ending conversion or a stray
// formatter reds here.
func TestVendoredFilesAreTheArchivesBytes(test *testing.T) {
	test.Parallel()
	file := gameConfiguration(test)
	if len(file.Vendored) == 0 {
		test.Fatal("programs.json vendors nothing")
	}
	for _, listed := range file.Vendored {
		contents, readError := os.ReadFile(filepath.Join("game", filepath.FromSlash(listed.Path)))
		if readError != nil {
			test.Error(readError)
			continue
		}
		sum := sha256.Sum256(contents)
		if got := hex.EncodeToString(sum[:]); got != listed.Sha256 {
			test.Errorf("go/performance/game/%s has sha256 %s; the archive's is %s", listed.Path, got, listed.Sha256)
		}
	}
}

// Each entry is built as the game built it: a Rust entry's build line carries the flags the runner
// passes, and every crate it passes with --extern is one the runner passes too; a Go entry's builds
// its own file. Every pinned crate is pinned once, the same in Cargo.toml as in programs.json, and is
// one some entry links against.
func TestEveryEntryIsBuiltAsTheGameBuiltIt(test *testing.T) {
	test.Parallel()
	file := gameConfiguration(test)
	flags := strings.Join(file.Rust.Flags, " ")
	extern := regexp.MustCompile(`--extern ([a-z0-9_]+)=`)
	used := map[string]bool{}
	for _, benchmark := range file.Programs {
		for _, entry := range benchmark.Entries {
			base := entry.File[strings.LastIndex(entry.File, "/")+1:]
			switch entry.Language {
			case goLanguage:
				if !strings.Contains(entry.BuildLine, "go1.23.1") || !strings.HasSuffix(entry.BuildLine, " "+base) {
					test.Errorf("%s's build line %q isn't Go 1.23.1's go build of it", entry.File, entry.BuildLine)
				}
			case rustLanguage:
				if !strings.Contains(entry.BuildLine, "rust-"+file.Rust.Version+"/bin/rustc "+flags+" ") {
					test.Errorf(
						"%s's build line %q doesn't pass %s with rustc %s",
						entry.File,
						entry.BuildLine,
						flags,
						file.Rust.Version,
					)
				}
				for _, match := range extern.FindAllStringSubmatch(entry.BuildLine, -1) {
					if !slices.ContainsFunc(
						entry.Crates,
						func(crate string) bool { return strings.ReplaceAll(crate, "-", "_") == match[1] },
					) {
						test.Errorf("%s's build line passes --extern %s, which its crates don't", entry.File, match[1])
					}
				}
			}
			for _, crate := range entry.Crates {
				used[crate] = true
			}
		}
	}
	manifest, readError := os.ReadFile(filepath.Join("game", "rust-deps", "Cargo.toml"))
	if readError != nil {
		test.Fatal(readError)
	}
	pinned := map[string]string{}
	for _, match := range regexp.MustCompile(`(?m)^([a-z0-9_-]+) = "=([0-9.]+)"$`).FindAllStringSubmatch(
		string(manifest),
		-1,
	) {
		if _, twice := pinned[match[1]]; twice {
			test.Errorf("Cargo.toml pins %s twice", match[1])
		}
		pinned[match[1]] = match[2]
	}
	for crate, version := range file.Crates {
		if pinned[crate] != version {
			test.Errorf("programs.json pins %s at %s, and Cargo.toml at %q", crate, version, pinned[crate])
		}
		if !used[crate] {
			test.Errorf("programs.json pins %s, which no entry links against", crate)
		}
	}
	for crate := range pinned {
		if _, listed := file.Crates[crate]; !listed {
			test.Errorf("Cargo.toml pins %s, which programs.json doesn't", crate)
		}
	}
}

// Every path bench builds from the root it moves to is there. go/performance sits two folders below the
// root (#bbx919d), and no other test here runs a mode far enough to see a root that's wrong.
// Not parallel: benchDirectory moves the whole process to the repository's root.
func TestTheRootBenchMovesToHoldsWhatItReads(test *testing.T) {
	// Puts the process back where the test started once benchDirectory has moved it.
	test.Chdir(".")
	root, directory, benchDirectoryError := benchDirectory()
	if benchDirectoryError != nil {
		test.Fatal(benchDirectoryError)
	}
	// Reads: go.work
	// Reads: go/command/adamic/main.go
	// Reads: go/tests/oracle/node/node.mjs
	// Reads: go/tests/oracle/node/adamic.mjs
	for _, path := range []string{
		filepath.Join(root, "go", "command", "adamic", "main.go"),
		benchmark.NodeCommand("floor.a", true, root)[2],
		adamicModule(root),
		filepath.Join(directory, "game", "programs.json"),
		filepath.Join(directory, "suites.json"),
	} {
		if _, statError := os.Stat(path); statError != nil {
			test.Errorf("bench reads %s, which isn't there: %v", path, statError)
		}
	}
}

// An entry the game's toolchains can't build ends the run red, naming it: a box with its crates laid
// under other names built no Rust entry that used one, and the run exited 0 (J-rg3p9ng). Adamic's own
// build stopping is a gap the report already names, and never does. false and true stand in for the
// toolchains, so nothing is compiled.
func TestAnEntryThatDoesntBuildEndsTheRunRed(test *testing.T) {
	test.Parallel()
	file := gameConfiguration(test)
	directory, absoluteError := filepath.Abs(".")
	if absoluteError != nil {
		test.Fatal(absoluteError)
	}
	selected, selectGameProgramsError := selectGamePrograms(file, "nbody")
	if selectGameProgramsError != nil {
		test.Fatal(selectGameProgramsError)
	}
	for _, testCase := range []struct {
		toolchain string
		want      string
	}{
		{"false", "3 of the game's entries have no timing, each with why under the gaps above: " +
			"nbody go-3, nbody rust-9, nbody rust-3"},
		{"true", ""},
	} {
		builder := gameBuilder{
			request:   gameRequest{goBinary: testCase.toolchain, rustc: testCase.toolchain},
			file:      file,
			directory: directory,
			root:      filepath.Dir(filepath.Dir(directory)),
			work:      test.TempDir(),
			adamic:    "false",
		}
		row, rowError := builder.row(selected[0])
		if rowError != nil {
			test.Fatal(rowError)
		}
		if row.runners[gameAdamic].failure == "" {
			test.Fatal("Adamic's build with false as adamic read no failure, so this case holds nothing about it")
		}
		for _, runner := range row.ready() {
			runner.runs = []measurement{timed(time.Second)}
		}
		got := ""
		if untimed := untimedError(judgeRows([]*gameRow{row}, floorsOf(time.Millisecond), 0)); untimed != nil {
			got = untimed.Error()
		}
		if got != testCase.want {
			test.Errorf("with %s as go and rustc the run ends %q; want %q", testCase.toolchain, got, testCase.want)
		}
	}
}

// An entry that built and then didn't run, didn't answer as Node did, or ran no slower than its floor
// has no timing either, and ends the run red the same way. Adamic's and Node's own failures are gaps the
// report names, and don't.
func TestAnEntryThatBuiltAndHasNoTimingEndsTheRunRed(test *testing.T) {
	test.Parallel()
	row := &gameRow{benchmark: gameProgram{Name: "regexredux"}, runners: []*gameRunner{
		{name: adamicLanguage, language: adamicLanguage, failure: "its output isn't Node's"},
		{name: nodeLanguage, language: nodeLanguage, failure: "checking its output, it exit status 1"},
		{name: "go-5", language: goLanguage, failure: "checking its output, it exit status 127"},
		{name: "rust-7", language: rustLanguage, failure: "in sample 2 its output wasn't Node's"},
		{name: "go-timed", language: goLanguage, runs: []measurement{timed(time.Second)}},
		{name: "rust-floor", language: rustLanguage, runs: []measurement{timed(time.Millisecond)}},
	}}
	want := "3 of the game's entries have no timing, each with why under the gaps above: " +
		"regexredux go-5, regexredux rust-7, regexredux rust-floor"
	if untimed := untimedError(judgeRows([]*gameRow{row}, floorsOf(time.Millisecond), 0)); untimed == nil ||
		untimed.Error() != want {
		test.Errorf("the run ends %v; want %q", untimed, want)
	}
}

// floorsOf is every language's floor at one duration.
func floorsOf(duration time.Duration) map[string]measurement {
	floors := map[string]measurement{}
	for _, language := range []string{adamicLanguage, nodeLanguage, goLanguage, rustLanguage} {
		floors[language] = timed(duration)
	}
	return floors
}

// timed is a finished run of one duration, every figure from it.
func timed(duration time.Duration) measurement {
	return measurement{elapsed: duration, user: duration, system: duration / 10, peak: 4 << 20, stdout: "42\n"}
}

// reportOf is the report printGameReport writes for two programs: fasta, which Adamic beats on the
// Go entry and trails on the Rust one, and mandelbrot, whose Adamic build stopped.
func reportOf(test *testing.T) string {
	test.Helper()
	fasta := gameProgram{
		Name:     "fasta",
		Adamic:   "holdout/fasta",
		Size:     25000000,
		GameSize: 25000000,
		Entries: []gameEntry{
			{
				File:        "fasta/fasta.go-2.go",
				Language:    goLanguage,
				Bases:       []string{fastestBasis},
				Threads:     severalThreads,
				GameElapsed: 1.273,
				GameCpu:     4.073,
			},
			{
				File:        "fasta/fasta.rust-7.rust",
				Language:    rustLanguage,
				Bases:       []string{fastestBasis},
				Threads:     severalThreads,
				GameElapsed: 0.778,
				GameCpu:     1.545,
			},
		},
	}
	mandelbrot := gameProgram{
		Name:     "mandelbrot",
		Adamic:   "holdout/mandelbrot",
		Size:     16000,
		GameSize: 16000,
		Entries: []gameEntry{
			{
				File:        "mandelbrot/mandelbrot.go-4.go",
				Language:    goLanguage,
				Bases:       []string{fastestBasis},
				Threads:     severalThreads,
				GameElapsed: 3.774,
				GameCpu:     15.009,
			},
		},
	}
	results := []gameResult{
		{benchmark: fasta, cells: []gameCell{
			{name: adamicLanguage, best: timed(2 * time.Second), slowest: timed(2100 * time.Millisecond)},
			{name: nodeLanguage, best: timed(5 * time.Second), slowest: timed(5100 * time.Millisecond)},
			{name: "go-2", best: timed(3 * time.Second), slowest: timed(3100 * time.Millisecond)},
			{name: "rust-7", best: timed(time.Second), slowest: timed(1100 * time.Millisecond)},
		}},
		{benchmark: mandelbrot, cells: []gameCell{
			{
				name: adamicLanguage,
				best: measurement{
					failure: "adamic build stopped: exit status 1 NotYet: process.stdout.write of a Uint8Array",
				},
				slowest: measurement{
					failure: "adamic build stopped: exit status 1 NotYet: process.stdout.write of a Uint8Array",
				},
			},
			{name: nodeLanguage, best: timed(9 * time.Second), slowest: timed(9100 * time.Millisecond)},
			{name: "go-4", best: timed(time.Second), slowest: timed(1100 * time.Millisecond)},
		}},
	}
	file := gameFile{
		Source:  gameSource{GameMachine: "the game's i5-3330"},
		Absent:  []gameAbsence{{Name: "sort", Why: "not a Benchmarks Game program"}},
		Refused: []gameAbsence{{Name: "pidigits", Why: "no bigint yet"}},
	}
	var out bytes.Buffer
	printGameReport(&out, file, results)
	return out.String()
}

// The table puts a loss beside a win: under the basis it stands on, the entry Adamic trails is listed
// as a loss and the one it beats as a win, both before the next section. A row whose Adamic build
// stopped is a gap, named with the compiler's line, and so are the programs with no entry and the
// one Adamic refuses.
func TestTheGameTablePutsALossBesideAWinAndNamesAGap(test *testing.T) {
	test.Parallel()
	report := reportOf(test)
	losses := strings.Index(report, "losses on the fastest basis")
	loss := strings.Index(report, "- fasta: Adamic 2.000 s against rust-7's 1.000 s (several threads), 2.00x")
	wins := strings.Index(report, "wins on the fastest basis")
	win := strings.Index(report, "- fasta: Adamic 2.000 s against go-2's 3.000 s (several threads), 0.67x")
	headline := strings.Index(report, "headline, one thread against one thread only")
	if losses < 0 || !(losses < loss && loss < wins && wins < win && win < headline) {
		test.Fatalf(
			"the loss and the win aren't listed beside each other under their basis (losses at %d, loss %d, wins %d, win %d, headline %d):\n%s",
			losses,
			loss,
			wins,
			win,
			headline,
			report,
		)
	}
	gaps := strings.Index(report, "gaps, where a program or a runner has no timing")
	for _, want := range []string{
		"- mandelbrot adamic: adamic build stopped: exit status 1 NotYet: process.stdout.write of a Uint8Array",
		"- sort: no Go or Rust entry: not a Benchmarks Game program",
		"- pidigits: refused by Adamic, never timed: no bigint yet",
		"- mandelbrot: the game has no Rust entry on the fastest basis",
	} {
		if at := strings.Index(report, want); gaps < 0 || at < gaps {
			test.Errorf("the gaps don't list %q:\n%s", want, report)
		}
	}
	if !strings.Contains(report, "| mandelbrot (n = 16,000) | gap, below |") {
		test.Errorf("mandelbrot's Adamic cell doesn't point to its gap:\n%s", report)
	}
	if strings.Contains(report, "mandelbrot: Adamic") {
		test.Errorf("mandelbrot, whose Adamic build stopped, is listed as a loss or a win:\n%s", report)
	}
}

// The headline counts one thread against one thread only. Adamic beats an entry that runs several
// threads here, and trails one that runs one: the headline names the one-thread entry and never the
// several-thread one, though both stand on the fastest basis. And the configuration refuses an entry
// that runs several threads on the one thread basis, so no table can headline one there either.
func TestAOneThreadRowIsNeverHeadlinedAgainstSeveralThreads(test *testing.T) {
	test.Parallel()
	nbody := gameProgram{Name: "nbody", Adamic: "nbody", Size: 1000000, GameSize: 50000000, Entries: []gameEntry{
		{
			File:        "nbody/nbody.go-3.go",
			Language:    goLanguage,
			Bases:       []string{fastestBasis, oneThreadBasis},
			Threads:     oneThread,
			GameElapsed: 6.385,
			GameCpu:     6.4,
		},
		{
			File:        "nbody/nbody.rust-9.rust",
			Language:    rustLanguage,
			Bases:       []string{fastestBasis},
			Threads:     severalThreads,
			GameElapsed: 2.192,
			GameCpu:     2.189,
		},
	}}
	results := []gameResult{{benchmark: nbody, cells: []gameCell{
		{name: adamicLanguage, best: timed(2 * time.Second), slowest: timed(2100 * time.Millisecond)},
		{name: nodeLanguage, best: timed(5 * time.Second), slowest: timed(5100 * time.Millisecond)},
		{name: "go-3", best: timed(time.Second), slowest: timed(1100 * time.Millisecond)},
		{name: "rust-9", best: timed(4 * time.Second), slowest: timed(4100 * time.Millisecond)},
	}}}
	headline := strings.Join(gameHeadline(results), "\n")
	if strings.Contains(headline, "rust-9") ||
		!strings.Contains(headline, "against Rust's one-thread entries: faster on 0 of 0") {
		test.Errorf("the headline counted rust-9, which runs several threads:\n%s", headline)
	}
	if !strings.Contains(
		headline,
		"against Go's one-thread entries: faster on 0 of 1 (none), slower on 1 (nbody go-3 2.00x)",
	) {
		test.Errorf("the headline didn't count go-3, which runs one thread, as a loss:\n%s", headline)
	}
	file := gameFile{
		Go:       gameGo{Version: "go1.23.1"},
		Rust:     gameRust{Version: "1.84.1", Flags: []string{"-C", "opt-level=3"}},
		Vendored: []vendoredFile{{Path: "nbody/nbody.rust-9.rust", Sha256: strings.Repeat("0", 64)}},
		Programs: []gameProgram{
			{Name: "nbody", Adamic: "nbody", Size: 1000000, GameSize: 50000000, Entries: []gameEntry{
				{
					File:        "nbody/nbody.rust-9.rust",
					Language:    rustLanguage,
					Bases:       []string{oneThreadBasis},
					Threads:     severalThreads,
					BuildLine:   "rustc",
					GameElapsed: 2.192,
					GameCpu:     2.189,
				},
			}},
		},
	}
	if validateError := file.validate(); validateError == nil ||
		!strings.Contains(validateError.Error(), "one thread basis") {
		test.Errorf("an entry running several threads on the one thread basis read %v; want it refused", validateError)
	}
	file.Programs[0].Entries[0].Threads = oneThread
	if validateError := file.validate(); validateError != nil {
		test.Errorf("the same entry running one thread was refused: %v", validateError)
	}
}

// A call inside the noise is no win. J-1ee69rp counted spectralnorm a win over Go at 1.00x, 0.328 s
// against 0.328 s; here Adamic's runs span 0.328 s to 0.335 s and go's 0.328 s to 0.340 s, so the
// ranges overlap and the headline and the one thread basis's list both say within the noise, never
// faster or a win. Against rust-6, whose fastest run is 0.400 s, the ranges don't overlap, and Adamic
// still reads faster. The mutant is gameCall reduced to best against best: it calls the equal bests
// faster or slower, and never within the noise.
func TestAGameCallInsideTheNoiseIsNoWin(test *testing.T) {
	test.Parallel()
	spectralnorm := gameProgram{
		Name:     "spectralnorm",
		Adamic:   "spectralnorm",
		Size:     5500,
		GameSize: 5500,
		Entries: []gameEntry{
			{
				File:        "spectralnorm/spectralnorm.go",
				Language:    goLanguage,
				Bases:       []string{oneThreadBasis},
				Threads:     oneThread,
				GameElapsed: 5.358,
				GameCpu:     5.363,
			},
			{
				File:        "spectralnorm/spectralnorm.rust-6.rust",
				Language:    rustLanguage,
				Bases:       []string{oneThreadBasis},
				Threads:     oneThread,
				GameElapsed: 5.288,
				GameCpu:     5.292,
			},
		},
	}
	results := []gameResult{{benchmark: spectralnorm, cells: []gameCell{
		{name: adamicLanguage, best: timed(328 * time.Millisecond), slowest: timed(335 * time.Millisecond)},
		{name: nodeLanguage, best: timed(time.Second), slowest: timed(1100 * time.Millisecond)},
		{name: "go", best: timed(328 * time.Millisecond), slowest: timed(340 * time.Millisecond)},
		{name: "rust-6", best: timed(400 * time.Millisecond), slowest: timed(420 * time.Millisecond)},
	}}}
	if got := gameCall(results[0].cells[gameAdamic], results[0].cells[gameFirstEntry]); got != withinTheNoise {
		test.Errorf(
			"Adamic 0.328 s to 0.335 s against go 0.328 s to 0.340 s is called %q; want %q",
			got,
			withinTheNoise,
		)
	}
	if got := gameCall(results[0].cells[gameAdamic], results[0].cells[gameFirstEntry+1]); got != adamicFaster {
		test.Errorf(
			"Adamic 0.328 s to 0.335 s against rust-6 0.400 s to 0.420 s is called %q; want %q",
			got,
			adamicFaster,
		)
	}
	headline := strings.Join(gameHeadline(results), "\n")
	for _, want := range []string{
		"- against Go's one-thread entries: faster on 0 of 1 (none), slower on 0 (none), within the noise on 1 (spectralnorm go 1.00x)",
		"- against Rust's one-thread entries: faster on 1 of 1 (spectralnorm rust-6 0.82x), slower on 0 (none), within the noise on 0 (none)",
	} {
		if !strings.Contains(headline, want) {
			test.Errorf("the headline doesn't read %q:\n%s", want, headline)
		}
	}
	var out bytes.Buffer
	printGameReport(&out, gameFile{Source: gameSource{GameMachine: "the game's i5-3330"}}, results)
	report := out.String()
	wins := strings.Index(report, "wins on the one thread basis")
	won := strings.Index(report, "- spectralnorm: Adamic 0.328 s against rust-6's 0.400 s (one thread), 0.82x")
	ties := strings.Index(
		report,
		"within the noise on the one thread basis, where the two runners' fastest-to-slowest ranges overlap:",
	)
	tie := strings.Index(report, "- spectralnorm: Adamic 0.328 s against go's 0.328 s (one thread), 1.00x")
	headlineAt := strings.Index(report, "headline, one thread against one thread only")
	if wins < 0 || !(wins < won && won < ties && ties < tie && tie < headlineAt) {
		test.Fatalf(
			"go isn't listed within the noise after the wins, or rust-6 isn't a win (wins at %d, rust-6 %d, within the noise %d, go %d, headline %d):\n%s",
			wins,
			won,
			ties,
			tie,
			headlineAt,
			report,
		)
	}
	if strings.Count(report, "against go's") != 1 {
		test.Errorf("go is listed more than once, as a win or a loss as well as within the noise:\n%s", report)
	}
}

// Every sample runs each runner once. Over 2n samples of three or more runners, each follows two
// different runners, so none always follows the same one, and each runs in every position twice. The
// mutant is the plain rotation: every runner follows only the one before it.
func TestTheGameOrderVariesWhoRunsBefore(test *testing.T) {
	test.Parallel()
	for count := 3; count <= 7; count++ {
		everyone := make([]int, count)
		positions := make([][]int, count)
		predecessors := make([]map[int]bool, count)
		for runner := range count {
			everyone[runner] = runner
			positions[runner] = make([]int, count)
			predecessors[runner] = map[int]bool{}
		}
		for sample := range 2 * count {
			order := gameOrder(sample, count)
			if !slices.Equal(slices.Sorted(slices.Values(order)), everyone) {
				test.Fatalf("sample %d of %d runners runs %v, not each runner once", sample, count, order)
			}
			for position, runner := range order {
				positions[runner][position]++
				if position > 0 {
					predecessors[runner][order[position-1]] = true
				}
			}
		}
		for runner := range count {
			if len(predecessors[runner]) < 2 {
				test.Fatalf(
					"over %d samples of %d runners, runner %d followed only %v",
					2*count,
					count,
					runner,
					predecessors[runner],
				)
			}
			for position, times := range positions[runner] {
				if times != 2 {
					test.Fatalf(
						"over %d samples of %d runners, runner %d ran in position %d %d times; want 2",
						2*count,
						count,
						runner,
						position,
						times,
					)
				}
			}
		}
	}
}

// A crate's rlib is told from another version's by the .d file cargo writes beside it, and a version
// that isn't there is refused with how many candidates there were.
func TestCrateLibraryPicksThePinnedVersionByItsDependencyFile(test *testing.T) {
	test.Parallel()
	directory := test.TempDir()
	write := func(name, contents string) {
		if writeError := os.WriteFile(filepath.Join(directory, name), []byte(contents), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	write("libfutures-aaaa.rlib", "")
	write(
		"futures-aaaa.d",
		"/target/release/deps/futures-aaaa.d: /registry/src/index.crates.io-1/futures-0.1.31/src/lib.rs\n",
	)
	write("libfutures-bbbb.rlib", "")
	write(
		"futures-bbbb.d",
		"/target/release/deps/futures-bbbb.d: /registry/src/index.crates.io-1/futures-0.3.31/src/lib.rs\n",
	)
	write("libfutures_util-cccc.rlib", "")
	write(
		"futures_util-cccc.d",
		"/target/release/deps/futures_util-cccc.d: /registry/src/index.crates.io-1/futures-util-0.1.31/src/lib.rs\n",
	)
	write("libtokio_threadpool-dddd.rlib", "")
	write(
		"tokio_threadpool-dddd.d",
		"/target/release/deps/tokio_threadpool-dddd.d: /registry/src/index.crates.io-1/tokio-threadpool-0.1.18/src/lib.rs\n",
	)
	if got, crateLibraryError := crateLibrary(
		directory,
		"futures",
		"0.1.31",
	); crateLibraryError != nil || got != filepath.Join(directory, "libfutures-aaaa.rlib") {
		test.Errorf("futures 0.1.31 read %q, %v; want libfutures-aaaa.rlib", got, crateLibraryError)
	}
	if got, crateLibraryError := crateLibrary(
		directory,
		"tokio-threadpool",
		"0.1.18",
	); crateLibraryError != nil || got != filepath.Join(directory, "libtokio_threadpool-dddd.rlib") {
		test.Errorf("tokio-threadpool 0.1.18 read %q, %v; want libtokio_threadpool-dddd.rlib", got, crateLibraryError)
	}
	if got, crateLibraryError := crateLibrary(
		directory,
		"futures",
		"0.2.0",
	); crateLibraryError == nil || !strings.Contains(crateLibraryError.Error(), "0 of the 2") {
		test.Errorf(
			"futures 0.2.0, which isn't there, read %q, %v; want it refused, naming 0 of the 2 candidates",
			got,
			crateLibraryError,
		)
	}
}

// perf stat's report gives a count, summed over a hybrid machine's two kinds of core, or why it has
// none.
func TestPerfInstructionsReadsTheCountOrWhyNot(test *testing.T) {
	test.Parallel()
	for _, testCase := range []struct {
		report string
		count  int64
		why    string
	}{
		{"# started on Thu Nov 19 2026\n\n123456789,,instructions:u,1000000,100.00,,\n", 123456789, ""},
		{"100,,cpu_core/instructions:u/,10,100.00,,\n<not counted>,,cpu_atom/instructions:u/,0,0.00,,\n", 100, ""},
		{"<not supported>,,instructions:u,0,100.00,,\n", 0, "instructions:u read <not supported>"},
		{"# started on Thu Nov 19 2026\n", 0, "perf wrote no instructions line"},
	} {
		count, why := perfInstructions(testCase.report)
		if count != testCase.count || why != testCase.why {
			test.Errorf("%q read %d, %q; want %d, %q", testCase.report, count, why, testCase.count, testCase.why)
		}
	}
}

// The entries that link `PCRE` are exactly those whose source imports go-pcre or that link pcre2-sys,
// so -pcre reaches both regexredux entries and nothing else. With -pcre, a Go build of one looks in the
// prefix's pkgconfig, headers and libraries, keeping cgo's -O2 -g, and its runs load the prefix's
// libraries; without it, nothing is added and the system's are used.
func TestPcreReachesTheEntriesThatLinkIt(test *testing.T) {
	test.Parallel()
	file := gameConfiguration(test)
	linking := 0
	for _, benchmark := range file.Programs {
		for _, entry := range benchmark.Entries {
			source, readError := os.ReadFile(filepath.Join("game", filepath.FromSlash(entry.File)))
			if readError != nil {
				test.Fatal(readError)
			}
			links := strings.Contains(string(source), `"github.com/GRbit/go-pcre"`) ||
				slices.Contains(entry.Crates, "pcre2-sys")
			if entry.Pcre != links {
				test.Errorf("%s says pcre %v, and its source and crates say %v", entry.File, entry.Pcre, links)
			}
			if entry.Pcre {
				linking++
			}
		}
	}
	if linking != 2 {
		test.Errorf("%d entries link PCRE; want regexredux's two", linking)
	}
	request := gameRequest{pcre: "/srv/loom-tools/pcre"}
	if got, want := request.pcreBuild(), []string{
		"PKG_CONFIG_LIBDIR=/srv/loom-tools/pcre/usr/lib/x86_64-linux-gnu/pkgconfig",
		"PKG_CONFIG_SYSROOT_DIR=/srv/loom-tools/pcre",
		"CGO_CFLAGS=-O2 -g -I/srv/loom-tools/pcre/usr/include",
		"CGO_LDFLAGS=-O2 -g -L/srv/loom-tools/pcre/usr/lib/x86_64-linux-gnu",
	}; !slices.Equal(got, want) {
		test.Errorf("-pcre's build settings are %q; want %q", got, want)
	}
	if got := request.pcreRun(); !slices.Equal(
		got,
		[]string{"LD_LIBRARY_PATH=/srv/loom-tools/pcre/usr/lib/x86_64-linux-gnu"},
	) {
		test.Errorf("-pcre's run settings are %q", got)
	}
	if none := (gameRequest{}); none.pcreBuild() != nil || none.pcreRun() != nil || none.pcreLibraries() != "" {
		test.Errorf("with no -pcre, the settings are %q and %q; want none", none.pcreBuild(), none.pcreRun())
	}
}

// An entry's name is the game's: its file's name without the program's and the language's extension.
func TestAnEntrysNameIsTheGames(test *testing.T) {
	test.Parallel()
	for file, want := range map[string]string{
		"fasta/fasta.go-2.go":          "go-2",
		"fasta/fasta.go":               "go",
		"revcomp/revcomp.rust":         "rust",
		"nbody/nbody.rust-9.rust":      "rust-9",
		"spectralnorm/spectralnorm.go": "go",
	} {
		language := goLanguage
		if strings.Contains(file, ".rust") {
			language = rustLanguage
		}
		if got := entryName(gameEntry{File: file, Language: language}); got != want {
			test.Errorf("%s is named %q; want %q", file, got, want)
		}
	}
}

// A stopped build's gap line is the line that says why, never go's progress line above it: J-wme5jp2's
// regexredux go-5 gap read only "go: downloading github.com/GRbit/go-pcre v1.0.0".
func TestAStoppedBuildsGapLineIsItsError(test *testing.T) {
	test.Parallel()
	for _, each := range []struct{ output, want string }{
		{
			"go: downloading github.com/GRbit/go-pcre v1.0.0\nregexredux.go-5.go:9:2: no required module provides package\n",
			"regexredux.go-5.go:9:2: no required module provides package",
		},
		{"# command-line-arguments\n./x.go:3:1: syntax error\n", "./x.go:3:1: syntax error"},
		{"warning: unused variable\nerror[E0425]: cannot find value\n", "error[E0425]: cannot find value"},
	} {
		if got := stopLine(each.output); got != each.want {
			test.Errorf("stopLine(%q) = %q, want %q", each.output, got, each.want)
		}
	}
}

// -go-modules reaches the Go entries' builds alone, read offline: a sealed job's own cache is the image's,
// read-only, and go-pcre isn't in it (J-deptcta's regexredux go-5 gap).
func TestGoModulesReachOnlyTheGoEntriesBuilds(test *testing.T) {
	test.Parallel()
	if got := (gameRequest{}).goModulesBuild(); got != nil {
		test.Errorf("without -go-modules, a Go build's settings are %q; want none", got)
	}
	request := gameRequest{goModules: "/srv/loom-tools/gomod-bench/0c6479bb"}
	if got, want := request.goModulesBuild(), []string{
		"GOMODCACHE=/srv/loom-tools/gomod-bench/0c6479bb",
		"GOPROXY=off",
		"GOSUMDB=off",
	}; !slices.Equal(got, want) {
		test.Errorf("-go-modules' build settings are %q; want %q", got, want)
	}
}
