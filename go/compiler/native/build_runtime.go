package native

import "github.com/system-inc/adamic/go/compiler/native_runtime"

// BuildWithRuntime compiles source with a supplied archive and its matching headers.
// Alternate checkout and allocator fixtures keep the same relative paths and prefix maps as Build.
func BuildWithRuntime(source string, output string, options native_runtime.Options, library string) error {
	if validateOptionsError := native_runtime.ValidateOptions(options); validateOptionsError != nil {
		return validateOptionsError
	}
	return buildOneWithRuntime(source, output, options, native_runtime.SourceFlags(source, options), library)
}
