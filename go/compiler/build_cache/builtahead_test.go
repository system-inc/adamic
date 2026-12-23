package build_cache

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A product its builder audits is found by a later BuiltAhead with no audit and no error: a find's only build is its
// refusal, so auditing it read as a failed rebuild of a product that was there (#v08876, go/internal/worker's wasm
// mutants under 0.8.876's rekey). The same listed product looked up through Get with a real build is still rebuilt and
// compared.
// Mutant: BuiltAhead audits as Get does (its error is the refusal's "its rebuild failed"). Every lookup whose only
// build refuses is a BuiltAhead (go/command/adamic_gate/parallel_census's TestNoLookupThatOnlyRefusesGoesThroughGet).
// Not parallel: newRig.
func TestABuiltAheadLookupNeverAuditsAndABuildingOneStillDoes(test *testing.T) {
	rig := newRig(test)
	Product(test, port, building("built"))
	build := rig.built(test)["port"]
	rig.window(build.Build, func() { rig.open(rig.pid, "source/a.c") })
	if settlement := rig.settle(test); len(settlement.Settled) != 1 {
		test.Fatalf("settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
	test.Setenv("ADAMIC_BUILD_TRACE", "")
	forgetHeldForLife()
	keys := filepath.Join(test.TempDir(), "keys")
	if writeError := os.WriteFile(keys, []byte(build.NameKey+"\n"), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	test.Setenv("ADAMIC_BUILD_AUDIT_KEYS", keys)
	log := filepath.Join(test.TempDir(), "builds.log")
	test.Setenv("ADAMIC_BUILD_LOG", log)
	refusal := errors.New("port not built ahead")
	if _, builtAheadError := BuiltAhead(port, refusal); builtAheadError != nil {
		test.Fatalf("a BuiltAhead lookup of a listed product that's there: %v, want it found", builtAheadError)
	}
	found, readError := os.ReadFile(log)
	if readError != nil {
		test.Fatal(readError)
	}
	if strings.Contains(string(found), "audit ") {
		test.Errorf("a BuiltAhead lookup audited its product: census %q", found)
	}
	if _, getError := Get(port, building("built")); getError != nil {
		test.Fatal(getError)
	}
	audited, readError := os.ReadFile(log)
	if readError != nil {
		test.Fatal(readError)
	}
	if !strings.Contains(string(audited), "audit port ") || !strings.Contains(string(audited), " clean ") {
		test.Errorf("a listed product looked up with a real build wasn't audited clean: census %q", audited)
	}
}
