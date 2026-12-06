package oracle

import (
	"path/filepath"
	"testing"
)

// The presence tests tsc reads off ts.sys (#p2n17c4 T1, lower/tssys_presence_test.go), modeled in
// testdata/tssys_presence_twin: a system module whose exported let is made by an arrow called where it's
// written, nesting getNodeSystem's literal, re-exported by a barrel of export *, imported by main as a
// namespace and handed to run, which hands it to inner directly and from an arrow. It's the twin of
// testdata/tssys_presence, tsc's own shape, whose createDirectory reads the literal it's a method of and
// so stops lowering at #dv99xzy, which lower pins and this doesn't run; the twin's createDirectory
// decides without the literal. Each presence test is read off the literal's slot as it runs, a method
// and a field each present and absent, and tsc.ts's two straight off the barrel, and main agrees with
// Node natively, sanitized and on the JavaScript backend, and leaks nothing, as .a and as .ts. Node's own
// output is pinned, so a fixture that stopped testing a member shows here before it shows as an
// agreement. This isn't in the oracle's fixtures list, so no counted row moves with it. Mutants:
// lower/tssys_presence.mutants.md.
func TestTsSysPresenceAgreesWithNode(test *testing.T) {
	test.Parallel()
	const want = "tryEnableSourceMapsForHost\nsetBlocking\n" +
		"direct: writeOutputIsTTY false\ndirect: no getMemoryUsage\n" +
		"direct: memory -1, base64encode function, clearScreen undefined\nencoded direct\ncreateDirectory out\n" +
		"direct: tsconfig.json {}\n" +
		"arrow: writeOutputIsTTY false\narrow: no getMemoryUsage\n" +
		"arrow: memory -1, base64encode function, clearScreen undefined\nencoded arrow\ncreateDirectory out\n" +
		"arrow: tsconfig.json {}\n" +
		"writeFile out.js emitted\n"
	for _, entry := range []string{"main.a", "main.ts"} {
		test.Run(entry, func(test *testing.T) {
			test.Parallel()
			relative := "internal/oracle/testdata/tssys_presence_twin/" + entry
			path, absolutePathError := filepath.Abs(filepath.Join(repository, relative))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			if node := onNode(test, path); string(node.stdout) != want || node.exitCode != 0 {
				test.Fatalf("Node: exit %d, stdout %q, want exit 0 and %q", node.exitCode, node.stdout, want)
			}
			// generatorAgrees holds any program to Node on every backend and to leaking nothing.
			generatorAgrees(test, relative)
		})
	}
}

// Road 7's safety (#p2n17c4 T1, lower/reach_roads_test.go): testdata/tssys_presence_early reads
// getNodeSystem's literal through a hoisted function before the literal's declaration has run. The reach
// takes that early cell for no source, so the presence test is judged by the literal assigned after it,
// and only readiness stopping the early read keeps that true: it must throw Node's ReferenceError
// natively, sanitized and on the JavaScript backend, as .a and as .ts, and the later read must find the
// literal's method. Node's own output is pinned. Not in the oracle's fixtures list, so no counted row
// moves with it. Mutant 14 in lower/reach_roads.mutants.md.
func TestTsSysEarlyReadStopsAsNodeDoes(test *testing.T) {
	test.Parallel()
	const want = "ReferenceError|Cannot access 'nodeSystem' before initialization\nlate: writeOutputIsTTY present\ndone\n"
	for _, entry := range []string{"main.a", "main.ts"} {
		test.Run(entry, func(test *testing.T) {
			test.Parallel()
			relative := "internal/oracle/testdata/tssys_presence_early/" + entry
			path, absolutePathError := filepath.Abs(filepath.Join(repository, relative))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			if node := onNode(test, path); string(node.stdout) != want || node.exitCode != 0 {
				test.Fatalf("Node: exit %d, stdout %q, want exit 0 and %q", node.exitCode, node.stdout, want)
			}
			generatorAgrees(test, relative)
		})
	}
}
