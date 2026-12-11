package oracle

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/go/compiler/native"
)

// The unused identity casts register recursive array view contracts. The first
// find used to lower its property receiver twice with different contracts.
func TestOptionalReceiverViewContractAgrees(test *testing.T) {
	test.Parallel()
	optionalReceiverAgrees(test, "optional_receiver_view_contract.a")
}

func TestOptionalReceiverArgumentOverlapAgrees(test *testing.T) {
	test.Parallel()
	optionalReceiverAgrees(test, "optional_receiver_argument_overlap.a")
}

func optionalReceiverAgrees(test *testing.T, fixture string) {
	test.Helper()
	for _, backend := range []string{"native", "sanitized", "javascript", "wasi"} {
		test.Run(backend, func(test *testing.T) {
			test.Parallel()
			if backend == "wasi" && os.Getenv("ADAMIC_ORACLE_WASI") != "1" {
				test.Skip("set ADAMIC_ORACLE_WASI=1 to run the WASI oracle")
			}
			path, absolutePathError := filepath.Abs(filepath.Join(repository, "go/tests/oracle/testdata", fixture))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			want := onNode(test, path)
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			var got run
			switch backend {
			case "native":
				got = releasedUncached(test, program)
			case "sanitized":
				var binary string
				got, binary = nativelyUncached(test, program)
				if report := leaksUncached(test, program, binary); report != "" {
					test.Fatal(report)
				}
			case "javascript":
				got = onJavaScriptBackend(test, program)
			case "wasi":
				got = onWasi(test, native.C(program))
			}
			if diff := disagreement(want, got); diff != "" {
				test.Fatalf(
					"%s: %s; Node stdout=%q stderr=%q exit=%d; backend stdout=%q stderr=%q exit=%d",
					backend,
					diff,
					want.stdout,
					want.stderr,
					want.exitCode,
					got.stdout,
					got.stderr,
					got.exitCode,
				)
			}
		})
	}
}
