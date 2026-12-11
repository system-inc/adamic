package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

// commonJsSource reads __filename and __dirname, which bind only in a .ts file of a build that declares one bundled
// image (Adamic's ruling, Nov 6, #redxes2). Node's globals are typed only for a program that imports a node: module.
const commonJsSource = "import 'node:process';\nconst file: string = __filename;\nconst directory: string = __dirname;\nconsole.log(file);\nconsole.log(directory);\n"

// commonJsProgram writes commonJsSource as a .ts program of the test's own.
func commonJsProgram(test *testing.T) string {
	test.Helper()
	path := filepath.Join(test.TempDir(), "main.ts")
	if writeError := os.WriteFile(path, []byte(commonJsSource), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	return path
}

// --module-format takes commonjs-bundle or esm, once, after c's or js's file or among build's flags. Anything else is a
// usage error, before anything is loaded. Mutants: build's flag accepting a value moduleFormats doesn't hold, or a
// second --module-format, and its row exits 0 or 1.
func TestModuleFormatParsing(test *testing.T) {
	test.Parallel()
	for _, arguments := range [][]string{
		{"c", "missing.ts", "--module-format", "umd"},
		{"js", "missing.ts", "--module-format"},
		{"js", "missing.ts", "--module-format", "commonjs-bundle", "--module-format", "esm"},
		{"c", "--module-format", "commonjs-bundle", "missing.ts"},
		{"build", "missing.ts", "-o", "out", "--module-format"},
		{"build", "missing.ts", "-o", "out", "--module-format", "CommonJSBundle"},
		{"build", "missing.ts", "-o", "out", "--module-format", "esm", "--module-format", "esm"},
	} {
		if code, output, diagnostic := runGuardCommand(
			test,
			arguments,
		); code != 2 || output != "" || diagnostic != usage+"\n" {
			test.Errorf(
				"%v: got exit %d, stdout %q, stderr %q; want exit 2 and usage text",
				arguments,
				code,
				output,
				diagnostic,
			)
		}
	}
}

// A plain commonjs is refused by name, in c, js and build alike: it would read as a CommonJS module a file each, and
// the declaration Adamic builds is one bundled image (Adamic's ruling on #0ta3dk9), so the message says what it isn't
// and to write commonjs-bundle. Mutant: "commonjs" taken out of moduleFormatRefusals, and each row prints the usage.
func TestModuleFormatCommonJsIsRefusedByName(test *testing.T) {
	test.Parallel()
	want := moduleFormatRefusals["commonjs"] + "\n"
	if !strings.Contains(want, "one bundled image") || !strings.Contains(want, "--module-format commonjs-bundle") {
		test.Fatalf("the refusal doesn't say what commonjs isn't and what to write: %q", want)
	}
	for _, arguments := range [][]string{
		{"c", "missing.ts", "--module-format", "commonjs"},
		{"js", "missing.ts", "--module-format", "commonjs"},
		{"js", "missing.ts", "--module-format", "commonjs", "--explain-checks"},
		{"build", "missing.ts", "-o", "out", "--module-format", "commonjs"},
	} {
		if code, output, diagnostic := runGuardCommand(
			test,
			arguments,
		); code != 2 || output != "" || diagnostic != want {
			test.Errorf(
				"%v: got exit %d, stdout %q, stderr %q; want exit 2 and %q",
				arguments,
				code,
				output,
				diagnostic,
				want,
			)
		}
	}
}

// The format a command is given reaches lowering: under commonjs-bundle the program builds and its C reads the
// image's path and directory; under esm, or naming nothing, it's NotYet and exits 1, as it was before the flag. Mutant:
// buildWithNativeExports dropping the format on its way to compileLibrary, and the commonjs-bundle row exits 1.
func TestModuleFormatReachesBuild(test *testing.T) {
	test.Parallel()
	path := commonJsProgram(test)
	for _, one := range []struct {
		arguments []string
		want      int
	}{
		{[]string{"--module-format", "commonjs-bundle"}, 0},
		{[]string{"--module-format", "esm"}, 1},
		{nil, 1},
	} {
		built := false
		code := buildWithNative(path, filepath.Join(
			test.TempDir(),
			"out",
		), one.arguments, func(source, output string, options native_runtime.Options) error {
			built = true
			for _, function := range []string{"adamic_node_filename()", "adamic_node_dirname()"} {
				if !strings.Contains(source, function) {
					test.Errorf("%v: the C doesn't call %s", one.arguments, function)
				}
			}
			return nil
		})
		if code != one.want || built != (one.want == 0) {
			test.Errorf("%v: got exit %d, built %t; want exit %d", one.arguments, code, built, one.want)
		}
	}
}

// c and js take the format after their file. Under commonjs-bundle, c's program calls the two runtime functions and
// js's reads the module's own path; under esm it's NotYet. Mutant: renderArguments answering an ES module whatever it's
// given, and the commonjs-bundle rows exit 1.
func TestModuleFormatReachesCAndJavaScript(test *testing.T) {
	test.Parallel()
	path := commonJsProgram(test)
	for _, one := range []struct {
		arguments []string
		want      int
		holds     string
	}{
		{[]string{"c", path, "--module-format", "commonjs-bundle"}, 0, "adamic_node_dirname()"},
		{[]string{"js", path, "--module-format", "commonjs-bundle"}, 0, "adamicNodeURL.fileURLToPath(import.meta.url)"},
		{[]string{"js", path, "--module-format", "commonjs-bundle", "--explain-checks"}, 0, "adamicNodePath.dirname("},
		{[]string{"c", path, "--module-format", "esm"}, 1, ""},
		{[]string{"js", path}, 1, ""},
	} {
		code, output, diagnostic := runGuardCommand(test, one.arguments)
		if code != one.want || !strings.Contains(output, one.holds) {
			test.Errorf(
				"%v: got exit %d, stderr %q; want exit %d and stdout holding %q",
				one.arguments,
				code,
				diagnostic,
				one.want,
				one.holds,
			)
		}
	}
}
