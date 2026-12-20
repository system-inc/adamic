package unicode_data

import (
	"bytes"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"testing"
)

// mostHeldBytes is the most bytes a held file may be: a push to a public repository refuses a file over a megabyte.
const mostHeldBytes = 1 << 20

// Every pinned file reads back whole at its pin, and says the version it is: each file whose first line names itself
// names <name>-<Version>.txt there, and the emoji files, whose first line doesn't, say `# Version: <major.minor>`.
// Mutants: a part dropped from a split file, and its sha256 no longer the pin; Version moved on, and the first lines
// name the older version.
func TestEveryPinnedFileIsThePublishedFileOfItsVersion(test *testing.T) {
	test.Parallel()
	majorMinor := strings.Join(strings.Split(Version, ".")[:2], ".")
	for _, name := range slices.Sorted(maps.Keys(Pinned)) {
		content, readError := File(name)
		if readError != nil {
			test.Errorf("%v", readError)
			continue
		}
		stem := strings.TrimSuffix(name, ".txt")
		first, _, _ := bytes.Cut(content, []byte("\n"))
		switch {
		case strings.HasPrefix(name, "emoji-"):
			if !bytes.Contains(content, []byte("\n# Version: "+majorMinor+"\n")) {
				test.Errorf("%s doesn't say it is version %s", name, majorMinor)
			}
		case name == "UnicodeData.txt":
			// UnicodeData.txt holds no header; its pin alone says its version.
		default:
			if want := "# " + stem + "-" + Version + ".txt"; string(first) != want {
				test.Errorf("%s opens %q, want %q", name, first, want)
			}
		}
	}
}

// The package holds the files the generators read and the license beside them, nothing else: each held file is a
// pinned file, a part of one, or the license; no held file passes a megabyte; and the license is the Unicode License
// v3. Mutants: a stray file left under ucd; a pinned file held whole past a megabyte.
func TestThePackageHoldsOnlyThePinnedFilesAndTheirLicense(test *testing.T) {
	test.Parallel()
	entries, readError := fs.ReadDir(held, heldDirectory)
	if readError != nil {
		test.Fatal(readError)
	}
	for _, entry := range entries {
		name := entry.Name()
		information, informationError := entry.Info()
		if informationError != nil {
			test.Fatal(informationError)
		}
		if information.Size() > mostHeldBytes {
			test.Errorf("%s holds %d bytes, past the %d a public push takes", name, information.Size(), mostHeldBytes)
		}
		if name == LicenseName {
			continue
		}
		if _, pinned := Pinned[name]; pinned {
			continue
		}
		if !slices.ContainsFunc(slices.Collect(maps.Keys(Pinned)), func(pinned string) bool {
			stem := strings.TrimSuffix(pinned, ".txt") + "."
			return strings.HasPrefix(name, stem) && strings.HasSuffix(name, ".txt")
		}) {
			test.Errorf("ucd holds %s, which is neither a pinned file, a part of one nor the license", name)
		}
	}
	license, licenseError := held.ReadFile(heldDirectory + "/" + LicenseName)
	if licenseError != nil {
		test.Fatal(licenseError)
	}
	if !bytes.HasPrefix(license, []byte("UNICODE LICENSE V3\n")) {
		test.Errorf("%s doesn't open as the Unicode License v3", LicenseName)
	}
}

// A name the package doesn't pin is an error, never an empty file. Mutant: File answers what it holds by any name.
func TestFileRefusesANameItDoesntPin(test *testing.T) {
	test.Parallel()
	if _, readError := File("NormalizationTest.txt"); readError == nil {
		test.Error("File read NormalizationTest.txt, which the package doesn't pin")
	}
}
