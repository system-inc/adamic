package native

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

// Each gate-discoverable leaf runs one complete prefix range. The corpus and the decoder are products built ahead and
// shared by every unit of a target; each unit's own work is running its range and the comparison, which always run.
func runDecodeAsciiUnit(test *testing.T, target string, index int) {
	test.Helper()
	if target == "wasi" && os.Getenv("ADAMIC_TEST_WASI") != "1" {
		test.Skip("set ADAMIC_TEST_WASI=1")
	}
	repository, absolutePathError := filepath.Abs("../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	phase := time.Now()
	corpusDirectory := decodeAsciiCorpus(test)
	binary := decodeAsciiDecoder(test, target)
	test.Logf("product fetch phase %.3fs", time.Since(phase).Seconds())
	// The unit's logged clock starts after the fetch, as a product's build is its own unit's. The run has no limit of
	// its own: it ends when it exits, or its process group is killed at the test's teardown, which fails it.
	defer logUnitElapsed(test)()
	run := func(test *testing.T, name string, arguments ...string) []byte {
		test.Helper()
		command := programCommand(test.Context(), repository, name, arguments...)
		stdout, stderr, captureError := child_guard.Capture(test_deadline.Context(test), command)
		output := append(stdout, stderr...)
		if captureError != nil {
			test.Fatalf("%s %v: %v\n%s", name, arguments, captureError, output)
		}
		return output
	}
	phase = time.Now()
	piece := unitRanges(decodePrefixes, decodePrefixUnitSize)[index]
	corpus := filepath.Join(corpusDirectory, piece.name()+".bin")
	var output []byte
	if target == "wasi" {
		// Reads: go/tests/oracle/node/wasi.mjs
		output = run(
			test,
			"node",
			"--disable-warning=ExperimentalWarning",
			"go/tests/oracle/node/wasi.mjs",
			binary,
			corpus,
		)
	} else {
		output = run(test, binary, corpus)
	}
	test.Logf("run phase %.3fs", time.Since(phase).Seconds())
	want := fmt.Sprintf(
		"prefixes=%d cases=%d Node and baseline identical",
		piece.last-piece.first,
		(piece.last-piece.first)*65*8*2,
	)
	if !strings.Contains(string(output), want) {
		test.Fatalf("missing completed decoder partition %s: %s", piece.name(), output)
	}
	test.Log(string(output))
}

func TestDecodeAsciiUnit00(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "native", 0)
}

func TestDecodeAsciiUnit01(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "native", 1)
}

func TestDecodeAsciiUnit02(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "native", 2)
}

func TestDecodeAsciiUnit03(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "native", 3)
}

func TestDecodeAsciiUnit04(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "native", 4)
}

func TestDecodeAsciiUnit05(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "native", 5)
}

func TestDecodeAsciiUnit06(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "native", 6)
}

func TestDecodeAsciiUnit07(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "native", 7)
}

func TestDecodeAsciiUnit08(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "native", 8)
}

func TestDecodeAsciiUnit09(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "native", 9)
}

func TestDecodeAsciiUnit10(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "native", 10)
}

func TestDecodeAsciiUnit11(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "native", 11)
}

func TestDecodeAsciiUnit12(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "native", 12)
}

func TestDecodeAsciiUnit13(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "native", 13)
}

func TestDecodeAsciiUnit14(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "native", 14)
}

func TestDecodeAsciiUnit15(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "native", 15)
}

func TestDecodeAsciiUnit16(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "native", 16)
}

func TestDecodeAsciiUnit17(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "native", 17)
}

func TestDecodeAsciiUnit18(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "native", 18)
}

func TestDecodeAsciiUnit19(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "native", 19)
}

func TestDecodeAsciiUnit20(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "native", 20)
}

func TestDecodeAsciiUnit21(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "native", 21)
}

func TestDecodeAsciiUnit22(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "native", 22)
}

func TestDecodeAsciiUnit23(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "native", 23)
}

func TestDecodeAsciiUnit24(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "native", 24)
}

func TestDecodeAsciiUnit25(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "native", 25)
}

func TestDecodeAsciiUnit26(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "native", 26)
}

func TestDecodeAsciiUnit27(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "native", 27)
}

func TestDecodeAsciiUnit28(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "native", 28)
}

func TestDecodeAsciiUnit29(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "native", 29)
}

func TestDecodeAsciiUnit30(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "native", 30)
}

func TestDecodeAsciiUnit31(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "native", 31)
}

func TestDecodeAsciiUnit32(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "native", 32)
}

func TestDecodeAsciiUnit33(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "native", 33)
}

func TestDecodeAsciiUnit34(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "native", 34)
}

func TestDecodeAsciiUnit35(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "native", 35)
}

func TestDecodeAsciiUnit36(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "native", 36)
}

func TestDecodeAsciiUnit37(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "native", 37)
}

func TestDecodeAsciiUnit38(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "native", 38)
}

func TestDecodeAsciiUnit39(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "native", 39)
}

func TestDecodeAsciiUnit40(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "native", 40)
}

func TestDecodeAsciiUnit41(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "native", 41)
}

func TestDecodeAsciiUnit42(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "native", 42)
}

func TestDecodeAsciiUnit43(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "native", 43)
}

func TestDecodeAsciiUnit44(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "native", 44)
}

func TestDecodeAsciiWasiUnit00(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "wasi", 0)
}

func TestDecodeAsciiWasiUnit01(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "wasi", 1)
}

func TestDecodeAsciiWasiUnit02(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "wasi", 2)
}

func TestDecodeAsciiWasiUnit03(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "wasi", 3)
}

func TestDecodeAsciiWasiUnit04(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "wasi", 4)
}

func TestDecodeAsciiWasiUnit05(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "wasi", 5)
}

func TestDecodeAsciiWasiUnit06(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "wasi", 6)
}

func TestDecodeAsciiWasiUnit07(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "wasi", 7)
}

func TestDecodeAsciiWasiUnit08(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "wasi", 8)
}

func TestDecodeAsciiWasiUnit09(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "wasi", 9)
}

func TestDecodeAsciiWasiUnit10(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "wasi", 10)
}

func TestDecodeAsciiWasiUnit11(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "wasi", 11)
}

func TestDecodeAsciiWasiUnit12(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "wasi", 12)
}

func TestDecodeAsciiWasiUnit13(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "wasi", 13)
}

func TestDecodeAsciiWasiUnit14(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "wasi", 14)
}

func TestDecodeAsciiWasiUnit15(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "wasi", 15)
}

func TestDecodeAsciiWasiUnit16(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "wasi", 16)
}

func TestDecodeAsciiWasiUnit17(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "wasi", 17)
}

func TestDecodeAsciiWasiUnit18(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "wasi", 18)
}

func TestDecodeAsciiWasiUnit19(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "wasi", 19)
}

func TestDecodeAsciiWasiUnit20(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "wasi", 20)
}

func TestDecodeAsciiWasiUnit21(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "wasi", 21)
}

func TestDecodeAsciiWasiUnit22(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "wasi", 22)
}

func TestDecodeAsciiWasiUnit23(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "wasi", 23)
}

func TestDecodeAsciiWasiUnit24(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "wasi", 24)
}

func TestDecodeAsciiWasiUnit25(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "wasi", 25)
}

func TestDecodeAsciiWasiUnit26(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "wasi", 26)
}

func TestDecodeAsciiWasiUnit27(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "wasi", 27)
}

func TestDecodeAsciiWasiUnit28(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "wasi", 28)
}

func TestDecodeAsciiWasiUnit29(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "wasi", 29)
}

func TestDecodeAsciiWasiUnit30(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "wasi", 30)
}

func TestDecodeAsciiWasiUnit31(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "wasi", 31)
}

func TestDecodeAsciiWasiUnit32(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "wasi", 32)
}

func TestDecodeAsciiWasiUnit33(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "wasi", 33)
}

func TestDecodeAsciiWasiUnit34(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "wasi", 34)
}

func TestDecodeAsciiWasiUnit35(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "wasi", 35)
}

func TestDecodeAsciiWasiUnit36(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "wasi", 36)
}

func TestDecodeAsciiWasiUnit37(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "wasi", 37)
}

func TestDecodeAsciiWasiUnit38(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "wasi", 38)
}

func TestDecodeAsciiWasiUnit39(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "wasi", 39)
}

func TestDecodeAsciiWasiUnit40(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "wasi", 40)
}

func TestDecodeAsciiWasiUnit41(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "wasi", 41)
}

func TestDecodeAsciiWasiUnit42(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "wasi", 42)
}

func TestDecodeAsciiWasiUnit43(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "wasi", 43)
}

func TestDecodeAsciiWasiUnit44(test *testing.T) {
	test.Parallel()
	runDecodeAsciiUnit(test, "wasi", 44)
}
