package toolchain

import (
	"runtime"
	"strings"
	"testing"
)

// The triple table holds four rows and nothing else (#5xsd2ha): each platform's triple, Debian's spelling on linux and
// Apple's on macOS, each found again from its triple; any other pair refused by its name. Mutants: a row's triple
// misspelled; a fifth row.
func TestTheTripleTable(test *testing.T) {
	test.Parallel()
	want := map[[2]string]string{
		{"linux", "amd64"}:  "x86_64-linux-gnu",
		{"linux", "arm64"}:  "aarch64-linux-gnu",
		{"darwin", "arm64"}: "arm64-apple-macosx",
		{"darwin", "amd64"}: "x86_64-apple-macosx",
	}
	for platform, triple := range want {
		if got, tripleError := Triple(platform[0], platform[1]); tripleError != nil || got != triple {
			test.Errorf("Triple(%s, %s) is %q, %v; want %s", platform[0], platform[1], got, tripleError, triple)
		}
		if goos, goarch, found := TriplePlatform(triple); !found || goos != platform[0] || goarch != platform[1] {
			test.Errorf(
				"TriplePlatform(%s) is %s/%s, %t; want %s/%s",
				triple,
				goos,
				goarch,
				found,
				platform[0],
				platform[1],
			)
		}
	}
	if len(triples) != len(want) {
		test.Errorf("the table holds %d rows, want the %d above", len(triples), len(want))
	}
	for _, platform := range [][2]string{{"windows", "amd64"}, {"linux", "riscv64"}, {"darwin", "386"}, {"", ""}} {
		_, tripleError := Triple(platform[0], platform[1])
		if tripleError == nil ||
			!strings.Contains(tripleError.Error(), "no native target for "+platform[0]+"/"+platform[1]+":") {
			test.Errorf("Triple(%q, %q): %v, want a refusal naming the pair", platform[0], platform[1], tripleError)
		}
	}
	if _, _, found := TriplePlatform("riscv64-linux-gnu"); found {
		test.Error("TriplePlatform found a triple the table doesn't hold")
	}
}

// cgo's compilers name the build's triple, read as go reads `GOOS` and `GOARCH`: the last setting wins, so a request's
// own `GOARCH=arm64` gives `CC=clang --target=aarch64-linux-gnu` over a caller's amd64, an unset or empty one is this
// process's platform, and a platform with no row (js/wasm, which runs no cgo) names clang alone. Mutants: Compilers
// reading the first setting of a name; Environment handing Compilers the caller's settings without extra's.
// Not parallel: test.Setenv.
func TestCgosCompilersNameTheBuildsTriple(test *testing.T) {
	test.Setenv("CC", "")
	test.Setenv("CXX", "")
	test.Setenv("GOOS", "linux")
	test.Setenv("GOARCH", "amd64")
	if environment := values(Environment("GOARCH=arm64")); environment["CC"] != "clang --target=aarch64-linux-gnu" ||
		environment["CXX"] != "clang++ --target=aarch64-linux-gnu" {
		test.Errorf("GOARCH=arm64 over a caller's amd64: CC=%q, CXX=%q", environment["CC"], environment["CXX"])
	}
	if environment := values(Environment()); environment["CC"] != "clang --target=x86_64-linux-gnu" {
		test.Errorf("the caller's linux/amd64: CC=%q", environment["CC"])
	}
	host, tripleError := Triple(runtime.GOOS, runtime.GOARCH)
	if tripleError != nil {
		test.Skipf("this host has no native target: %v", tripleError)
	}
	if forC, forCPlusPlus := Compilers(
		[]string{"GOOS=", "GOARCH="},
	); forC != "clang --target="+host || forCPlusPlus != "clang++ --target="+host {
		test.Errorf("an empty platform names %q and %q, want this host's %s", forC, forCPlusPlus, host)
	}
	if forC, forCPlusPlus := Compilers(
		[]string{"GOOS=js", "GOARCH=wasm"},
	); forC != cCompiler || forCPlusPlus != cPlusPlusCompiler {
		test.Errorf("js/wasm names %q and %q, want clang and clang++ alone", forC, forCPlusPlus)
	}
}

// A build's platform is the last setting of `GOOS` and of `GOARCH`, as go reads a list of settings, and this process's
// own where either is unset or empty, even after an earlier setting named another. Mutants: Platform reading the first
// setting of a name; an empty setting kept rather than read as this process's.
func TestPlatformIsTheLastSettingOrThisProcesss(test *testing.T) {
	test.Parallel()
	for _, row := range []struct {
		environment  []string
		goos, goarch string
	}{
		{nil, runtime.GOOS, runtime.GOARCH},
		{[]string{"GOOS=linux", "GOARCH=arm64"}, "linux", "arm64"},
		{[]string{"GOARCH=amd64", "PATH=/bin", "GOARCH=arm64"}, runtime.GOOS, "arm64"},
		{[]string{"GOOS=darwin", "GOOS=", "GOARCH=arm64", "GOARCH="}, runtime.GOOS, runtime.GOARCH},
		{[]string{"GOOS=", "GOARCH="}, runtime.GOOS, runtime.GOARCH},
	} {
		if goos, goarch := Platform(row.environment); goos != row.goos || goarch != row.goarch {
			test.Errorf("Platform(%q) is %s/%s, want %s/%s", row.environment, goos, goarch, row.goos, row.goarch)
		}
	}
}
