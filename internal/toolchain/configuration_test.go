package toolchain

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A config's lines name no path, and each file it names by an absolute path, quoted or after an option's =, is keyed
// once by its bytes, as is a config it includes; a word in a comment names nothing, and an include cycle ends. A config
// that can't be read is refused, naming it. Mutants: comments read as words; the include's seen set dropped (the cycle
// never ends); a quoted path left with its quotes, so it names no file.
func TestAConfigsLinesAreWhatItAndItsFilesHold(test *testing.T) {
	test.Parallel()
	directory, resolveSymlinksError := filepath.EvalSymlinks(test.TempDir())
	if resolveSymlinksError != nil {
		test.Fatal(resolveSymlinksError)
	}
	for name, contents := range map[string]string{
		"target.cfg":  "# --ld-path=<CFGDIR>/commented\n--ld-path=<CFGDIR>/ld.lld \\\n  \"<CFGDIR>/quoted file\" @back.cfg\n# --sysroot=<CFGDIR>\n",
		"back.cfg":    "@target.cfg\n-fuse-ld=lld\n",
		"ld.lld":      "lld\n",
		"quoted file": "quoted\n",
		"commented":   "commented\n",
	} {
		if writeError := os.WriteFile(filepath.Join(directory, name), []byte(contents), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	lines, configurationFileError := ConfigurationFile(filepath.Join(directory, "target.cfg"))
	if configurationFileError != nil {
		test.Fatal(configurationFileError)
	}
	kinds := []string{}
	for _, line := range lines {
		kind, _, _ := strings.Cut(line, "sha256 ")
		kinds = append(kinds, kind)
		if strings.Contains(line, directory) {
			test.Errorf("a line names where the config sits: %q", line)
		}
	}
	want := []string{"Configuration file: ", "Configuration names: ", "Configuration names: ", "Configuration file: "}
	if !slices.Equal(kinds, want) {
		test.Errorf(
			"the config's lines are %q, want the config, ld.lld, the quoted file and back.cfg:\n%s",
			kinds,
			strings.Join(lines, "\n"),
		)
	}
	if report, configurationsByContentError := ConfigurationsByContent(
		"clang version 20.1.8\nConfiguration file: " + filepath.Join(directory, "absent.cfg"),
	); configurationsByContentError == nil || !strings.Contains(
		configurationsByContentError.Error(),
		"reading clang's config "+filepath.Join(directory, "absent.cfg"),
	) {
		test.Errorf(
			"an absent config reported %q, %v; want it refused by its path",
			report,
			configurationsByContentError,
		)
	}
}

// A config naming a directory is refused by the flag it names it with, joined or with the directory after it, until
// wave 2b keys the directory by its archive's digest (#5xsd2ha): nothing keys what a sysroot, a -B prefix or a GCC
// installation holds yet. A config that includes one is refused too. Mutants: directoryFlag finding nothing; a flag
// read only joined to its directory.
func TestAConfigNamingADirectoryIsRefusedByName(test *testing.T) {
	test.Parallel()
	for contents, flag := range map[string]string{
		"--sysroot=<CFGDIR>/sysroot\n":        "--sysroot=",
		"--sysroot <CFGDIR>/sysroot\n":        "--sysroot=",
		"-B<CFGDIR>/bin\n":                    "-B",
		"-B <CFGDIR>/bin\n":                   "-B",
		"--prefix=<CFGDIR>/bin\n":             "--prefix=",
		"--gcc-toolchain=/usr\n":              "--gcc-toolchain=",
		"-isysroot <CFGDIR>/sdk\n":            "-isysroot",
		"-fno-plt\n@includes-a-sysroot.cfg\n": "--sysroot=",
	} {
		directory := test.TempDir()
		for name, text := range map[string]string{"target.cfg": contents, "includes-a-sysroot.cfg": "--sysroot=/\n"} {
			if writeError := os.WriteFile(filepath.Join(directory, name), []byte(text), 0o644); writeError != nil {
				test.Fatal(writeError)
			}
		}
		want := "a clang config naming a directory, " +
			flag +
			", isn't keyed until its archive digest is pinned (#5xsd2ha)"
		if lines, configurationFileError := ConfigurationFile(
			filepath.Join(directory, "target.cfg"),
		); configurationFileError == nil || configurationFileError.Error() != want {
			test.Errorf("a config of %q gave %q, %v; want %q", contents, lines, configurationFileError, want)
		}
	}
}

// A directory a config names is taken inside the compiler's own installation, the directory above the bin/ the config
// sits in, as wasi-sdk 27's bin/clang.cfg names `--sysroot=<CFGDIR>/../share/wasi-sysroot`: the release its version
// report names holds it, and the config's lines name no path. A directory outside it, `..` leading out, or a config
// that sits in no bin/, is refused by name as before. Mutants: insideInstallation true for every directory; `..` left
// unresolved, so `<CFGDIR>/../../outside` reads as inside; the next word left unread for a flag apart from its
// directory.
func TestAConfigMayNameADirectoryInsideItsOwnInstallation(test *testing.T) {
	test.Parallel()
	for contents, refused := range map[string]string{
		"--sysroot=<CFGDIR>/../share/wasi-sysroot\n": "",
		"-isysroot <CFGDIR>/../share/wasi-sysroot\n": "",
		"-B <CFGDIR>/../lib\n-fno-plt\n":             "",
		"--sysroot=/usr/lib\n":                       "--sysroot=",
		"--sysroot=<CFGDIR>/../../outside\n":         "--sysroot=",
		"--sysroot <CFGDIR>/../..\n":                 "--sysroot=",
		"-B <CFGDIR>/../../elsewhere\n":              "-B",
		"--gcc-toolchain=<CFGDIR>/../../../usr\n":    "--gcc-toolchain=",
		"--sysroot=relative/sysroot\n":               "--sysroot=",
	} {
		installation := filepath.Join(test.TempDir(), "wasi-sdk")
		configuration := filepath.Join(installation, "bin", "clang.cfg")
		if createDirectoryError := os.MkdirAll(filepath.Dir(configuration), 0o755); createDirectoryError != nil {
			test.Fatal(createDirectoryError)
		}
		if writeError := os.WriteFile(configuration, []byte(contents), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
		lines, configurationFileError := ConfigurationFile(configuration)
		if refused == "" {
			if configurationFileError != nil ||
				len(lines) != 1 ||
				!strings.HasPrefix(lines[0], "Configuration file: sha256 ") {
				test.Errorf(
					"a config of %q inside its installation gave %q, %v; want its own line alone",
					contents,
					lines,
					configurationFileError,
				)
			}
			continue
		}
		want := "a clang config naming a directory, " +
			refused +
			", isn't keyed until its archive digest is pinned (#5xsd2ha)"
		if configurationFileError == nil || configurationFileError.Error() != want {
			test.Errorf("a config of %q gave %q, %v; want %q", contents, lines, configurationFileError, want)
		}
	}
	// A config in no bin/ has no installation of its own.
	elsewhere := filepath.Join(test.TempDir(), "wasi-sdk", "etc", "clang.cfg")
	if createDirectoryError := os.MkdirAll(filepath.Dir(elsewhere), 0o755); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	if writeError := os.WriteFile(
		elsewhere,
		[]byte("--sysroot=<CFGDIR>/../share/wasi-sysroot\n"),
		0o644,
	); writeError != nil {
		test.Fatal(writeError)
	}
	if lines, configurationFileError := ConfigurationFile(elsewhere); configurationFileError == nil {
		test.Errorf("a config in no bin/ naming a directory gave %q, want it refused", lines)
	}
}
