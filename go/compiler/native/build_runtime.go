package native

import (
	"slices"

	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

// BuildWithRuntime compiles source with a supplied archive and its matching headers.
// Alternate checkout and allocator fixtures keep the same relative paths and prefix maps as Build.
func BuildWithRuntime(source string, output string, options native_runtime.Options, library string) error {
	return BuildWithRuntimeAndFlags(source, output, options, library, nil)
}

// BuildWithRuntimeAndFlags is BuildWithRuntime with flags after those source needs, for a caller that reads more of
// the output than a program's own run does.
func BuildWithRuntimeAndFlags(
	source string,
	output string,
	options native_runtime.Options,
	library string,
	flags []string,
) error {
	if validateOptionsError := native_runtime.ValidateOptions(options); validateOptionsError != nil {
		return validateOptionsError
	}
	allFlags := slices.Concat(native_runtime.SourceFlags(source, options), flags)
	return buildOneWithRuntime(source, output, options, allFlags, library)
}
