package count_products

import (
	"slices"

	"github.com/system-inc/adamic/go/compiler/build_cache"
)

// A keying is what a shard's key names besides the code that measures it, each apart, so a test can move one alone and
// key the shard without building it (build_cache.Key).
type keying struct {
	// rows is the sha256 of the shard's rows file: every row's key and C, and how it runs.
	rows string
	// harness is Harness.
	harness string
	// runtime is the runtime's sources (native_runtime.RuntimeSourceDigest), which every counted archive is built from.
	runtime string
	// flags are the counted build's flags (native_runtime.Flags), which name its target.
	flags []string
	// compiler is clang's report under that target.
	compiler string
	// platform is the build's goos and goarch, as native's builds read them (toolchain.Platform of the environment).
	platform []string
}

// inputs key a shard's product: what keyed names, and as files native's that native.BuildLean reaches (nativeFiles) and
// this package's own (declaredFiles), which an untraced build keys by content and a traced one by its recipe as well.
func (keyed keying) inputs() build_cache.Inputs {
	return build_cache.Inputs{
		// v2: measured lean, here, from a rows file go/tests/oracle keys (#a4frknq); v1 was oracle's own product.
		Name:  "count-measurements v2",
		Files: append(nativeFiles(), declaredFiles()...),
		Flags: append(
			[]string{"rows " + keyed.rows, "harness " + keyed.harness, "runtime " + keyed.runtime},
			keyed.flags...,
		),
		Toolchain: append(slices.Clone(keyed.platform), keyed.compiler),
	}
}
