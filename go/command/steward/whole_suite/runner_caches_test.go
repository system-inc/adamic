package whole_suite

import (
	"os"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// variablesOf reads variables, as os.LookupEnv reads a job's.
func variablesOf(variables map[string]string) func(name string) (string, bool) {
	return func(name string) (string, bool) {
		value, set := variables[name]
		return value, set
	}
}

// Go's cache is the runner's only when `GOCACHEPROG` names a program, and then `GOCACHE` is exactly as the runner set
// it, unset when it set none; `GOCACHE` alone takes nothing, so go keeps the cache it already reads. Mutants: `GOCACHE`
// taken with no program (the box's own is handed as the runner's); a `GOCACHE` of the step's own beside the program
// (the runner's isn't handed).
func TestRunnerCachesTakeGoCacheOnlyWithItsProgram(test *testing.T) {
	test.Parallel()
	for _, row := range []struct {
		name      string
		variables map[string]string
		want      []string
	}{
		{"none", map[string]string{}, []string{"", ""}},
		{"a cache alone", map[string]string{goCacheVariable: "/job/tmp/go-build"}, []string{"", ""}},
		{"an empty program", map[string]string{goCacheVariable: "/job/layer", goCacheProgramVariable: ""},
			[]string{"", ""}},
		{
			"a program and its cache",
			map[string]string{
				goCacheVariable:        "/job/layer",
				goCacheProgramVariable: "/runner gocacheprog /s /job/layer",
			},
			[]string{"/job/layer", "/runner gocacheprog /s /job/layer"},
		},
		{
			"a program alone",
			map[string]string{goCacheProgramVariable: "/runner/program"},
			[]string{"", "/runner/program"},
		},
	} {
		caches, notTaken := runnerCachesOf(variablesOf(row.variables))
		if notTaken != nil {
			test.Errorf("%s: answered %v, want nothing not taken", row.name, notTaken)
		}
		if got := caches.goCacheArguments(); got[0] != row.want[0] || got[1] != row.want[1] {
			test.Errorf("%s: Go's cache is %q, want %q", row.name, got, row.want)
		}
	}
}

// The product cache is taken whole, both its variables absolute paths and different ones, cleaned; one alone, a
// relative path or one directory named twice takes neither and says why, so the suite settles from nothing and no
// write lands in a shared view. Mutants: one variable enough (the layer alone is taken); the two allowed to name one
// directory (the shared view takes the writes).
func TestRunnerCachesTakeTheProductCacheWhole(test *testing.T) {
	test.Parallel()
	sharedVariable, layerVariable := cacheVariables(productCacheName)
	if sharedVariable != "LOOM_CACHE_PRODUCTS_SHARED" || layerVariable != "LOOM_CACHE_PRODUCTS_LAYER" {
		test.Fatalf("the product cache's variables are %s and %s", sharedVariable, layerVariable)
	}
	for _, row := range []struct {
		name          string
		shared, layer string
		set           bool
		want          []string
		says          string
	}{
		{"neither", "", "", false, []string{"", ""}, ""},
		{"both", "/run/loom-caches/products/", "/run/loom-scratch/caches/products", true,
			[]string{"/run/loom-caches/products", "/run/loom-scratch/caches/products"}, ""},
		{"the layer alone", "", "/run/loom-scratch/caches/products", true, []string{"", ""}, "lays both or neither"},
		{"the shared view alone", "/run/loom-caches/products", "", true, []string{"", ""}, "lays both or neither"},
		{"a relative layer", "/run/loom-caches/products", "caches/products", true, []string{"", ""}, "absolute path"},
		{"one directory twice", "/run/loom-caches/products", "/run/loom-caches/products/", true, []string{"", ""},
			"the layer takes the writes"},
	} {
		variables := map[string]string{}
		if row.set {
			variables[sharedVariable] = row.shared
			variables[layerVariable] = row.layer
		}
		caches, notTaken := runnerCachesOf(variablesOf(variables))
		if got := caches.productCacheArguments(); got[0] != row.want[0] || got[1] != row.want[1] {
			test.Errorf("%s: the product cache is %q, want %q", row.name, got, row.want)
		}
		switch {
		case row.says == "" && notTaken != nil:
			test.Errorf("%s: answered %v, want nothing not taken", row.name, notTaken)
		case row.says != "" && (notTaken == nil || !strings.Contains(notTaken.Error(), row.says)):
			test.Errorf("%s: answered %v, want why, saying %q", row.name, notTaken, row.says)
		}
	}
}

// The two scripts lay the runner's caches back over what the image's environment.sh and sandboxed-job.sh set: the
// program the image unset and `GOCACHE` beside it, and the build cache read from the shared view with every write in
// the layer. Handed nothing, they change nothing, so a job with no caches laid runs as it did before them: the box's
// own `GOCACHE`, no program, and the build cache sandboxed-job.sh names. The test runs bash over the two with an
// environment of its own. Mutants: the program laid back without `GOCACHE` (the image's own `GOCACHE` stays); the
// output directory left unset (products would be written to the shared view); either script run with nothing handed
// (the box's `GOCACHE` is emptied).
func TestRunnerCacheScriptsLayTheCachesBackOverTheImage(test *testing.T) {
	test.Parallel()
	script := "unset GOCACHEPROG\nexport GOCACHE=/image/go-build ADAMIC_BUILD_CACHE_DIR=/scratch/adamic-build\n" +
		goCacheScript(1, "probe") + productCacheScript(3, "probe") +
		`echo "GOCACHE=${GOCACHE-unset} GOCACHEPROG=${GOCACHEPROG-unset}"` + "\n" +
		`echo "ADAMIC_BUILD_CACHE_DIR=${ADAMIC_BUILD_CACHE_DIR-unset}"` +
		` "ADAMIC_BUILD_OUTPUT_DIR=${ADAMIC_BUILD_OUTPUT_DIR-unset}"` + "\n"
	for _, row := range []struct {
		name      string
		arguments []string
		want      string
		says      []string
	}{
		{
			"laid",
			[]string{"/job/layer", "/runner gocacheprog /s /job/layer", "/shared/products", "/job/products"},
			"GOCACHE=/job/layer GOCACHEPROG=/runner gocacheprog /s /job/layer\n" +
				"ADAMIC_BUILD_CACHE_DIR=/shared/products ADAMIC_BUILD_OUTPUT_DIR=/job/products\n",
			[]string{"probe: go's cache is the runner's: GOCACHE=/job/layer GOCACHEPROG=/runner gocacheprog",
				"probe: products are read from the runner's ADAMIC_BUILD_CACHE_DIR=/shared/products and " +
					"written to its ADAMIC_BUILD_OUTPUT_DIR=/job/products"},
		},
		{
			"none",
			[]string{"", "", "", ""},
			"GOCACHE=/image/go-build GOCACHEPROG=unset\n" +
				"ADAMIC_BUILD_CACHE_DIR=/scratch/adamic-build ADAMIC_BUILD_OUTPUT_DIR=unset\n",
			nil,
		},
	} {
		command := toolchain.Command("bash", append([]string{"-c", script, "probe"}, row.arguments...)...)
		if command.Err != nil {
			test.Fatal(command.Err)
		}
		command.Env = []string{"PATH=" + os.Getenv("PATH")}
		var said strings.Builder
		command.Stderr = &said
		output, runError := command.Output()
		if runError != nil {
			test.Fatalf("%s: bash: %v\n%s", row.name, runError, said.String())
		}
		if string(output) != row.want {
			test.Errorf("%s: the scripts left\n%s\nwant\n%s", row.name, output, row.want)
		}
		for _, line := range row.says {
			if !strings.Contains(said.String(), line) {
				test.Errorf("%s: the scripts don't say %q\n%s", row.name, line, said.String())
			}
		}
		if row.says == nil && said.String() != "" {
			test.Errorf("%s: the scripts said %q, want nothing", row.name, said.String())
		}
	}
}
