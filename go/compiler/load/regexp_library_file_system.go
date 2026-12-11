package load

import (
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/bundled"
	"github.com/microsoft/TypeScript/tsc/shim/tspath"
	"github.com/microsoft/TypeScript/tsc/shim/vfs"
	"github.com/microsoft/TypeScript/tsc/shim/vfs/osvfs"
)

// RegexpLibraryCorrection is one correction Load makes to TypeScript's bundled library: in each file named, every
// occurrence of Published is served as Corrected. Widens says the corrected declaration accepts programs the published
// one refuses, which go/compiler/load/projects declares for the projects cohere checks (its regexp_library.d.ts), so
// cohere accepts what Load's checker accepts. A narrowing needs no declaration there: the published declaration it
// narrows already accepts every program the narrower one does.
type RegexpLibraryCorrection struct {
	Files     []string
	Published string
	Corrected string
	Widens    bool
}

// regexpLibraryCorrections are applied in this order, each to the text the ones before it left: the last row's
// published text is what the row before it serves.
var regexpLibraryCorrections = []RegexpLibraryCorrection{
	// The runtime converts a replace callback's result to a string (ToString), so a callback may return any value.
	{
		Files:     []string{"lib.es5.d.ts", "lib.es2021.string.d.ts", "lib.es2015.symbol.wellknown.d.ts"},
		Published: "replacer: (substring: string, ...args: any[]) => string",
		Corrected: "replacer: (substring: string, ...args: any[]) => unknown",
		Widens:    true,
	},
	// Stock TypeScript declares captures as string even when they did not participate.
	{
		Files:     []string{"lib.es5.d.ts"},
		Published: "interface RegExpExecArray extends Array<string>",
		Corrected: "interface RegExpExecArray extends Array<string | undefined>",
	},
	{
		Files:     []string{"lib.es5.d.ts"},
		Published: "interface RegExpMatchArray extends Array<string>",
		Corrected: "interface RegExpMatchArray extends Array<string | undefined>",
	},
	{
		Files:     []string{"lib.es5.d.ts"},
		Published: "split(separator: string | RegExp, limit?: number): string[];",
		Corrected: "split(separator: string, limit?: number): string[];\n" +
			"    split(separator: RegExp, limit?: number): (string | undefined)[];",
	},
	{
		Files:     []string{"lib.es2018.regexp.d.ts"},
		Published: "[key: string]: string",
		Corrected: "[key: string]: string | undefined",
	},
	{
		Files:     []string{"lib.es2015.symbol.wellknown.d.ts"},
		Published: "[Symbol.split](string: string, limit?: number): string[]",
		Corrected: "[Symbol.split](string: string, limit?: number): (string | undefined)[]",
	},
	{
		Files: []string{"lib.es2015.symbol.wellknown.d.ts"},
		Published: "split(splitter: { [Symbol.split](string: string, limit?: number): (string | undefined)[]; }, " +
			"limit?: number): string[];",
		Corrected: "split(splitter: { [Symbol.split](string: string, limit?: number): (string | undefined)[]; }, " +
			"limit?: number): (string | undefined)[];",
	},
}

// RegexpLibraryCorrections is every correction Load makes to the bundled library, in the order it makes them.
func RegexpLibraryCorrections() []RegexpLibraryCorrection {
	return regexpLibraryCorrections
}

// BundledLibraryFile is one of TypeScript's bundled library files by its name (lib.es5.d.ts), as published, before
// Load corrects it.
func BundledLibraryFile(name string) (string, bool) {
	return bundled.WrapFS(osvfs.FS()).ReadFile(bundled.LibPath().ResolveFile(name))
}

// CorrectRegexpLibrary is a bundled library file's text as Load serves it, by the file's path or name.
func CorrectRegexpLibrary(path string, text string) string {
	corrected := text
	for _, correction := range regexpLibraryCorrections {
		for _, file := range correction.Files {
			if path == file || strings.HasSuffix(path, "/"+file) {
				corrected = strings.ReplaceAll(corrected, correction.Published, correction.Corrected)
			}
		}
	}
	return corrected
}

// Correct the bundled library's types before the checker proves program types.
type regexpLibraryFileSystem struct{ vfs.FS }

func (libraryFileSystem *regexpLibraryFileSystem) ReadFile(path tspath.RootedFilePath) (string, bool) {
	text, ok := libraryFileSystem.FS.ReadFile(path)
	return CorrectRegexpLibrary(path.AsString(), text), ok
}
