package build_cache

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A lookup that finds no product says why, and the four ways one misses read differently: no read set recorded under
// the name key; a set refused (here lean keys off); a set whose values moved; and a set whose values are as recorded
// with no product cached under the key it gives. Each names the name key's first 12 characters and keeps the lookup's
// own refusal as its error, so a refused lookup of tree 07b01c1c's compiler (Dec 5: 27 go/internal/worker tests, "it
// isn't here") would have said which. Mutants: BuiltAhead returns the refusal bare; missedBecause names no why; two
// ways share one why.
// Not parallel: newRig.
func TestAMissedLookupSaysWhyAndTheFourWaysReadDifferently(test *testing.T) {
	refusal := errors.New("port not built ahead")
	settled := func(test *testing.T) (*rig, journalEntry) {
		test.Helper()
		rig := newRig(test)
		Product(test, port, building("built"))
		build := rig.built(test)["port"]
		rig.window(build.Build, func() { rig.open(rig.pid, "source/a.c") })
		if settlement := rig.settle(test); len(settlement.Settled) != 1 {
			test.Fatalf("settled %q, refused %q", settlement.Settled, settlement.Refused)
		}
		forgetHeldForLife()
		return rig, build
	}
	ways := []struct {
		name  string
		setUp func(test *testing.T) *rig
		want  string
	}{
		{
			"no set recorded",
			func(test *testing.T) *rig { return newRig(test) },
			"no traced build has recorded what it reads",
		},
		{
			"a set refused",
			func(test *testing.T) *rig {
				rig, build := settled(test)
				if withReadsError := withReads(rig.cache, build.NameKey, func(file *readsFile) error {
					file.Sets[0].Lean = true
					return nil
				}); withReadsError != nil {
					test.Fatal(withReadsError)
				}
				test.Setenv("ADAMIC_BUILD_LEAN", "off")
				return rig
			},
			"lean keys are off",
		},
		{
			"values moved",
			func(test *testing.T) *rig {
				rig, _ := settled(test)
				write(test, rig.root, "source/a.c", "int moved;\n")
				return rig
			},
			"differ from its newest traced build",
		},
		{
			"no product cached",
			func(test *testing.T) *rig {
				rig, build := settled(test)
				file, loadReadsError := loadReads(rig.cache, build.NameKey)
				if loadReadsError != nil || len(file.Sets) != 1 {
					test.Fatalf("read sets: %+v, %v", file, loadReadsError)
				}
				if removeError := os.RemoveAll(filepath.Join(rig.cache, file.Sets[0].Key)); removeError != nil {
					test.Fatal(removeError)
				}
				return rig
			},
			"values as recorded, but no product is cached under",
		},
	}
	said := map[string]string{}
	for _, way := range ways {
		// Not parallel: each way's rig changes the working directory and the build environment through test.Setenv.
		test.Run(way.name, func(test *testing.T) {
			rig := way.setUp(test)
			forgetHeldForLife()
			_, builtAheadError := BuiltAhead(port, refusal)
			if !errors.Is(builtAheadError, refusal) {
				test.Fatalf("BuiltAhead's error is %v, want the lookup's own refusal kept (errors.Is)", builtAheadError)
			}
			nameKey := NameKey(rig.root, port)[:12]
			prefix := "(name key " + nameKey + ": "
			_, why, found := strings.Cut(builtAheadError.Error(), prefix)
			if !found || !strings.Contains(why, way.want) {
				test.Fatalf("BuiltAhead's error is %q, want it to hold %q and %q", builtAheadError, prefix, way.want)
			}
			said[way.name] = why
		})
	}
	distinct := map[string]bool{}
	for _, why := range said {
		distinct[why] = true
	}
	if len(said) == len(ways) && len(distinct) != len(ways) {
		test.Errorf("the four ways read as %d different whys, want %d: %q", len(distinct), len(ways), said)
	}
}

// fatalRecorder is a testing.TB that records what Fatalf said and stops the call by panicking with itself, as Fatalf
// stops a test.
type fatalRecorder struct {
	testing.TB
	said string
}

// Helper marks nothing: the recorder reports no file and line of its own, only what Fatalf said.
func (recorder *fatalRecorder) Helper() {
	// Nothing to mark: a recorder keeps only what Fatalf said, never a file and line.
}

func (recorder *fatalRecorder) Fatalf(format string, arguments ...any) {
	recorder.said = fmt.Sprintf(format, arguments...)
	panic(recorder)
}

// BuiltElsewhere, the lookup a worker's product test makes of the stage 0 compiler its owner builds, says why too: its
// fatal names the owner and the same name key and why, never only "it isn't here". Mutant: BuiltElsewhere returns Get's
// refusal bare.
// Not parallel: newRig.
func TestABuiltElsewhereMissSaysWhy(test *testing.T) {
	rig := newRig(test)
	recorder := &fatalRecorder{TB: test}
	func() {
		defer func() {
			if recovered := recover(); recovered != nil && recovered != recorder {
				panic(recovered)
			}
		}()
		BuiltElsewhere(
			recorder,
			"the stage 0 compiler",
			port,
			"go/compiler/native TestProduct_WasiCompiler",
			func(string) error { return errorBuiltElsewhere },
		)
		test.Fatal("BuiltElsewhere found a product no build made")
	}()
	nameKey := NameKey(rig.root, port)[:12]
	for _, want := range []string{
		"go/compiler/native TestProduct_WasiCompiler's to build",
		"(name key " + nameKey + ": no traced build has recorded what it reads)",
	} {
		if !strings.Contains(recorder.said, want) {
			test.Errorf("BuiltElsewhere said %q, want it to hold %q", recorder.said, want)
		}
	}
}
