package scanner

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "github.com/system-inc/adamic/internal/ccjobserver"
	"github.com/system-inc/adamic/internal/corpusfiles"
	"github.com/system-inc/adamic/internal/load"
	"github.com/system-inc/adamic/internal/lower"
	"github.com/system-inc/adamic/internal/native"
	"github.com/system-inc/adamic/internal/native_runtime"
)

// Opt-in artifacts outlive test.TempDir so callgrind and the timing runner use the same snapshot.
// Not parallel: ADAMIC_SCANNER_PROFILE_DIR artifact paths.
func TestProfileArtifacts(test *testing.T) {
	directory := os.Getenv("ADAMIC_SCANNER_PROFILE_DIR")
	if directory == "" {
		test.Skip("set ADAMIC_SCANNER_PROFILE_DIR to a scratch directory")
	}
	if err := os.MkdirAll(directory, 0755); err != nil {
		test.Fatal(err)
	}
	for _, name := range portFiles {
		data, err := os.ReadFile(name)
		if err != nil {
			test.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(directory, name), data, 0644); err != nil {
			test.Fatal(err)
		}
	}
	files := sourceFiles(test, compilerSource(test))
	var manifest strings.Builder
	for _, path := range files {
		manifest.WriteString("scan\t" + path + "\n")
	}
	if err := os.WriteFile(filepath.Join(directory, "compiler.txt"), []byte(manifest.String()), 0644); err != nil {
		test.Fatal(err)
	}
	oracle, err := os.ReadFile(goOracle(test))
	if err != nil {
		test.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "oracle"), oracle, 0755); err != nil {
		test.Fatal(err)
	}
	program, err := load.Load([]string{filepath.Join(directory, "main.ts")})
	if err != nil {
		test.Fatal(err)
	}
	lowered, err := lower.Lower(context.Background(), program)
	if err != nil {
		test.Fatal(err)
	}
	source := native.C(lowered)
	if err := os.WriteFile(filepath.Join(directory, "main.c"), []byte(source), 0644); err != nil {
		test.Fatal(err)
	}
	if err := native.Build(source, filepath.Join(directory, "scanner"), native_runtime.Options{}); err != nil {
		test.Fatal(err)
	}
	if err := native.Build(
		source,
		filepath.Join(directory, "counted"),
		native_runtime.Options{Count: true},
	); err != nil {
		test.Fatal(err)
	}
	paths := corpusfiles.Repository(test, repository, []string{"internal/native_runtime/c"}, []string{"*.c", "*.h"})
	units := []string{filepath.Join(directory, "main.c")}
	for _, sourcePath := range paths {
		name := filepath.Base(sourcePath)
		data, err := os.ReadFile(sourcePath)
		if err != nil {
			test.Fatal(err)
		}
		path := filepath.Join(directory, name)
		if err := os.WriteFile(path, data, 0644); err != nil {
			test.Fatal(err)
		}
		if strings.HasSuffix(name, ".c") {
			units = append(units, path)
		}
	}
	// The runtime's units are compiled with the program's features as flags, as main.c's #defines say.
	flags := append(
		native_runtime.SourceFlags(source, native_runtime.Options{}),
		"-g",
		"-o",
		filepath.Join(directory, "profiled"),
	)
	flags = append(flags, units...)
	flags = append(flags, "-lm")
	execute(test, "", "clang", flags...)
	test.Logf("release, counted and -O2 -g profiling builds saved in %s", directory)
}

// The measured release builds, not just sanitized builds, must retain the entire answer protocol.
func TestProfileSnapshotsAgree(test *testing.T) {
	test.Parallel()
	asked := os.Getenv("ADAMIC_SCANNER_PROFILE_SNAPSHOTS")
	if asked == "" {
		test.Skip("set ADAMIC_SCANNER_PROFILE_SNAPSHOTS to the artifact directories")
	}
	corpus := askedCorpus(test)
	want := execute(test, "", goOracle(test), "--manifest", corpus.all)
	for _, directory := range filepath.SplitList(asked) {
		for _, side := range []struct {
			name string
			run  execution
		}{
			{"release", execute(test, "", filepath.Join(directory, "scanner"), "--manifest", corpus.all)},
			{"profiled", execute(test, "", filepath.Join(directory, "profiled"), "--manifest", corpus.all)},
			{"Node", node(test, directory, corpus.all, false)},
		} {
			if diff := difference(side.run.output, want.output); diff != "" {
				test.Fatalf("%s %s: %s", directory, side.name, diff)
			}
		}
		test.Logf(
			"%s: release, -O2 -g profiled and Node: %d identical answer bytes",
			filepath.Base(directory),
			len(want.output),
		)
	}
}
