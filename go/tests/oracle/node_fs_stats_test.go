package oracle

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/native"
)

// statsFieldFixtures are a Stats' every field (#6xfkdwj), held to Node by the ordinary families: native
// under the sanitizers and the leak check, the JavaScript backend, release, gob and counted, and
// wasm32-wasi, which refuses fields.a and mode.a by name at their read of mode (wasiRefusedFixtures)
// and agrees with Node on wasi_held.a, the fields its filestat holds. fields.a's mutants, run by hand:
// node_fs_file.c's file_stat_value writing mtime into the ctimeMs slot, and its change-time row reads
// false; union.c's keyed_stats making a fresh Date for each read of one, and its by-key twice rows do.
var statsFieldFixtures = []string{"fields", "wasi_held", "mode"}

func init() {
	for _, name := range statsFieldFixtures {
		fixtures = append(fixtures, struct {
			path            string
			lowers, checked bool
		}{"go/tests/oracle/testdata/stats_fields/" + name + ".a", true, false})
	}
}

func statsFieldPath(test *testing.T, name string) string {
	test.Helper()
	path, absolutePathError := filepath.Abs(filepath.Join(repository, "go/tests/oracle/testdata/stats_fields", name))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	return path
}

// keyed_mode.a reads a Stats' mode by a run-time key, which answers as Node's natively, released and on
// the JavaScript backend (#6xfkdwj). It isn't one of fixtures, since on wasm32-wasi it stops
// (TestStatsFieldByKeyStopsOnWasi).
func TestStatsFieldByKeyAnswers(test *testing.T) {
	test.Parallel()
	path := statsFieldPath(test, "keyed_mode.a")
	truth := onNode(test, path)
	if difference := disagreement(run{stdout: []byte("directory true\nmode number\n")}, truth); difference != "" {
		test.Fatalf("source Node: exit %d, stdout %q, stderr %q", truth.exitCode, truth.stdout, truth.stderr)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	nativeRun, _ := natively(test, program)
	for name, got := range map[string]run{
		"native":     nativeRun,
		"release":    released(test, program),
		"javascript": onJavaScriptBackend(test, program),
	} {
		if difference := disagreement(truth, got); difference != "" {
			test.Errorf("%s: %s: exit %d, stdout %q, stderr %q", name, difference, got.exitCode, got.stdout, got.stderr)
		}
	}
}

// On wasm32-wasi a run-time key read of a field its filestat has no answer for stops by name, in the
// StatsField form, before any slot is read (union.c's keyed_stats), after what Node printed before it.
// Mutant: that stop dropped, and the wasm32 leg reads the slot and prints mode number.
func TestStatsFieldByKeyStopsOnWasi(test *testing.T) {
	test.Parallel()
	if os.Getenv("ADAMIC_ORACLE_WASI") != "1" {
		test.Skip("set ADAMIC_ORACLE_WASI=1")
	}
	program, loweredError := lowered(test, statsFieldPath(test, "keyed_mode.a"))
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	got := onWasi(test, native.C(program))
	want := reflectGetStop(test, "directory true\n", "StatsField", "mode")
	if difference := disagreement(want, got); difference != "" {
		test.Fatalf("%s: exit %d, stdout %q, stderr %q", difference, got.exitCode, got.stdout, got.stderr)
	}
}

// mode.a's wasm32 refusal is what keeps wasi-libc's mode from a program: built with the read's name
// pasted together, so the build's token check doesn't see it, the binary runs and prints the file type
// alone, which only the comparison with Node catches (WebAssembly's pin on #6xfkdwj). The refusal
// itself is held by wasiRefusedFixtures and TestWasiRefusesStatsFieldsByName.
func TestWasiStatsModeWithoutItsRefusalIsTypeOnly(test *testing.T) {
	test.Parallel()
	if os.Getenv("ADAMIC_ORACLE_WASI") != "1" {
		test.Skip("set ADAMIC_ORACLE_WASI=1")
	}
	path := statsFieldPath(test, "mode.a")
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	code := native.C(program)
	if strings.Count(code, "adamic_fs_file_stats_mode(") != 1 {
		test.Fatal("mode.a doesn't read mode through adamic_fs_file_stats_mode once")
	}
	code = strings.Replace(
		code,
		"#include \"adamic.h\"",
		"#include \"adamic.h\"\n#define ADAMIC_STATS_MODE_PASTED adamic_fs_file_stats_ ## mode",
		1,
	)
	code = strings.Replace(code, "adamic_fs_file_stats_mode(", "ADAMIC_STATS_MODE_PASTED(", 1)
	got := onWasi(test, code)
	truth := onNode(test, path)
	if got.exitCode != 0 ||
		len(got.stderr) != 0 ||
		disagreement(truth, got) != "stdout differs" ||
		!strings.Contains(string(got.stdout), "mode 16384\n") {
		test.Fatalf(
			"want the type-only mode 16384 that only Node's stdout catches: node %q, wasi %+v",
			truth.stdout,
			got,
		)
	}
}
