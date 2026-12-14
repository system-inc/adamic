package build_cache

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache/location"
)

// ADAMIC_BUILD_CACHE=find finds each product where this machine would have it, settled by its read sets or built for
// this machine alone, and fails a product it doesn't find with ErrorNotFound, its message starting with
// location.FindMissingMarker and saying what moved: a name key no product was built under, other declared files, the
// same files holding other content, or a traced product's read sets valuing otherwise. It never builds, and it writes
// nothing: over a build cache it can't write and an empty output directory, a hit, a miss and a BuiltAhead miss leave
// both exactly as they were, though outside find mode the settled product's hit records its read set again. Product
// logs each hit as one line starting with location.FindHitMarker, naming the product and its name key.
//
// Mutants: any pointer taken for a hit, whatever its declared files hold here (red on the moved content and the other
// declared files); the local road's build left in (red on the refused build); the hit's read set recorded again (red
// on the output directory); the miss's marker dropped (red on every miss); the hit's line dropped (red on Product's
// hit).
// Not parallel: newRig, and the cache's mode and the output directory are variables of the process (test.Setenv).
func TestFindModeFindsWhatIsThereAndWritesNothing(test *testing.T) {
	rig := newRig(test)
	refuseBuild := func(string) error {
		test.Error("find mode built a product")
		return errors.New("find mode built a product")
	}
	// A settled product whose set stored a key it no longer gives, so a lookup outside find mode records it again.
	Product(test, port, building("built"))
	build := rig.built(test)["port"]
	rig.window(build.Build, func() { rig.open(rig.pid, "source/a.c") })
	if settlement := rig.settle(test); len(settlement.Settled) != 1 || len(settlement.Refused) != 0 {
		test.Fatalf("settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
	file, loadReadsError := loadReads(rig.cache, build.NameKey)
	if loadReadsError != nil || len(file.Sets) != 1 {
		test.Fatalf("port's read sets: %+v, %v", file, loadReadsError)
	}
	settled := filepath.Join(rig.cache, file.Sets[0].Key)
	if withReadsError := withReads(rig.cache, build.NameKey, func(file *readsFile) error {
		file.Sets[0].Key = strings.Repeat("0", 64)
		return nil
	}); withReadsError != nil {
		test.Fatal(withReadsError)
	}
	test.Setenv("ADAMIC_BUILD_TRACE", "")
	forgetHeldForLife()
	// A product for this machine alone.
	local := Inputs{Name: "local", Files: []string{"source"}}
	built := Product(test, local, building("local"))
	if !under(built, filepath.Join(rig.cache, "local")) {
		test.Fatalf("a product for this machine alone is at %s, not in the cache's local directory", built)
	}

	makeReadOnly(test, rig.cache)
	before := cacheListing(test, rig.cache)
	scratch, resolveSymlinksError := filepath.EvalSymlinks(test.TempDir())
	if resolveSymlinksError != nil {
		test.Fatal(resolveSymlinksError)
	}
	output := filepath.Join(scratch, "output")
	if createDirectoryError := os.MkdirAll(output, 0o755); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	test.Setenv(location.OutputDirectoryVariable, output)
	test.Setenv("ADAMIC_BUILD_CACHE", "find")
	forgetHeldForLife()

	if found, getError := Get(port, refuseBuild); getError != nil || found != settled {
		test.Fatalf("the settled product was found at %q (%v), want %s", found, getError, settled)
	}
	if found, getError := Get(local, refuseBuild); getError != nil || found != built {
		test.Fatalf("the local product was found at %q (%v), want %s", found, getError, built)
	}
	// Product says each hit, so the settle can tell a test that found its products from one that found nothing.
	logged := &logRecorder{TB: test}
	if found := Product(logged, local, refuseBuild); found != built {
		test.Fatalf("Product found the local product at %q, want %s", found, built)
	}
	wantHit := location.FindHitMarker + "product local (name key " + NameKey(rig.root, local)[:12]
	if len(logged.said) != 1 || !strings.HasPrefix(logged.said[0], wantHit) {
		test.Errorf("Product's hit logged %q, want one line starting %q", logged.said, wantHit)
	}
	missing := func(inputs Inputs, moved string) {
		test.Helper()
		_, getError := Get(inputs, refuseBuild)
		if !errors.Is(getError, ErrorNotFound) {
			test.Fatalf("%s: want ErrorNotFound, got %v", inputs.Name, getError)
		}
		if !strings.HasPrefix(getError.Error(), location.FindMissingMarker) ||
			!strings.Contains(getError.Error(), moved) {
			test.Errorf(
				"%s's miss reads %q, want it to start %q and say %q",
				inputs.Name,
				getError,
				location.FindMissingMarker,
				moved,
			)
		}
		if strings.Contains(getError.Error(), location.FindHitMarker) {
			test.Errorf("%s's miss says a hit: %q", inputs.Name, getError)
		}
	}
	missing(Inputs{Name: "never", Files: []string{"source"}}, "no product here was built under this name key")
	missing(
		Inputs{Name: "local", Files: []string{"include", "source"}},
		"declared other files (added include; dropped none)",
	)
	notBuiltAhead := errors.New("not built ahead")
	if _, builtAheadError := BuiltAhead(Inputs{Name: "never"}, notBuiltAhead); !errors.Is(
		builtAheadError,
		ErrorNotFound,
	) {
		test.Errorf("a BuiltAhead miss in find mode reads %v, want ErrorNotFound", builtAheadError)
	}
	// The tree moves under both products' inputs: each misses, and says how.
	write(test, rig.root, "source/a.c", "int a = 2;\n")
	gitIn(test, rig.root, "commit", "-qam", "a is 2")
	forgetTracked()
	forgetHeldForLife()
	missing(local, "their content on this tree keys it elsewhere")
	missing(port, "its read sets: ")

	if after := cacheListing(test, rig.cache); !maps.Equal(after, before) {
		test.Errorf("find mode changed the build cache: %d entries before, %d after", len(before), len(after))
	}
	if written := cacheListing(test, output); len(written) != 1 {
		test.Errorf("find mode wrote into the output directory: %q", slices.Sorted(maps.Keys(written)))
	}
}

// logRecorder is a testing.TB that keeps what Log said, and is the test it wraps for everything else.
type logRecorder struct {
	testing.TB
	said []string
}

func (recorder *logRecorder) Log(arguments ...any) {
	recorder.said = append(recorder.said, fmt.Sprint(arguments...))
}
