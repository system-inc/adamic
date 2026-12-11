package native

import (
	bridge "github.com/system-inc/adamic/go/compiler/bridge/typescript_go"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// BuildSplitTsGo is an explicit prototype entrypoint for TSGoC output. BuildTsGo is unchanged;
// its owner can decide whether to dispatch here when Options.Split is requested.
func BuildSplitTsGo(source, output, archive string, options native_runtime.Options) error {
	archivePath, checkerArchivePathError := checkerArchivePath(archive)
	if checkerArchivePathError != nil {
		return checkerArchivePathError
	}
	library, splitTsGoRuntimeError := splitTsGoRuntime(source, options)
	if splitTsGoRuntimeError != nil {
		return splitTsGoRuntimeError
	}
	return buildUnitsWithLibrary(source, output, options, library, archivePath)
}

// Reuse the existing runtime cache with the checker `ABI` header in its snapshot, and ADAMIC_TSGO
// plus the program's features in its flags. The ordinary runtime's empty tsgo.c object cannot
// satisfy these calls, and a runtime built without the features has other layouts than the units.
func splitTsGoRuntime(source string, options native_runtime.Options) (string, error) {
	files, readRuntimeError := native_runtime.ReadRuntime(native_runtime.Sources, "c")
	if readRuntimeError != nil {
		return "", readRuntimeError
	}
	files = append(files, native_runtime.RuntimeFile{Name: "tsgo.h", Contents: bridge.Header})
	compiler, pathError := toolchain.Path("clang")
	if pathError != nil {
		return "", pathError
	}
	// Under the build's triple, which picks clang's config files (#5xsd2ha), as the runtime's compiles pass it.
	resolved, resolveTargetError := native_runtime.ResolveTarget(options)
	if resolveTargetError != nil {
		return "", resolveTargetError
	}
	version, combinedOutputError := toolchain.Command(
		compiler,
		"--target="+resolved.Target,
		"--version",
	).CombinedOutput()
	if combinedOutputError != nil {
		return "", combinedOutputError
	}
	cache, cacheDirectoryError := native_runtime.CacheDirectory("native-runtime")
	if cacheDirectoryError != nil {
		return "", cacheDirectoryError
	}
	flags := append(native_runtime.SourceFlags(source, options), "-DADAMIC_TSGO")
	return native_runtime.CachedRuntime(files, flags, compiler, string(version), cache, options.NotesWriter())
}
