package build_cache

import (
	"bytes"
	"debug/elf"
	"encoding/binary"
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// An audited product whose build bakes its own build directory into a binary, as a C file compiled where it stands with
// no prefix map does (here a hand-built object, see bakingItsDirectory), rebuilds otherwise in the audit's fresh
// directory, and the audit names the file and the section the path landed in, after the mismatch line Loom reads, which
// stays as it was (#dc483fc). relocatable doesn't read a binary's paths, so this is where such a path shows. Mutant:
// auditHit rebuilding into the stored product's own directory, where the rebuild matches: no mismatch, and this test
// fails.
// Not parallel: newRig.
func TestAnAuditMismatchNamesTheFileAndSectionABuildDirectoryLandedIn(test *testing.T) {
	rig := newRig(test)
	witness := Inputs{Name: "witness", Files: []string{"source"}}
	Product(test, witness, bakingItsDirectory(test))
	build := rig.built(test)["witness"]
	rig.window(build.Build, func() { rig.open(rig.pid, "source/a.c") })
	if settlement := rig.settle(test); len(settlement.Settled) != 1 {
		test.Fatalf("settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
	test.Setenv("ADAMIC_BUILD_TRACE", "")
	temporary, resolveSymlinksError := filepath.EvalSymlinks(test.TempDir())
	if resolveSymlinksError != nil {
		test.Fatal(resolveSymlinksError)
	}
	test.Setenv("TMPDIR", temporary)
	forgetHeldForLife()
	keys := filepath.Join(test.TempDir(), "keys")
	if writeError := os.WriteFile(keys, []byte(build.NameKey+"\n"), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	test.Setenv("ADAMIC_BUILD_AUDIT_KEYS", keys)
	log := filepath.Join(test.TempDir(), "builds.log")
	test.Setenv("ADAMIC_BUILD_LOG", log)
	if _, getError := Get(witness, bakingItsDirectory(test)); getError != nil {
		test.Fatal(getError)
	}
	content, readError := os.ReadFile(log)
	if readError != nil {
		test.Fatal(readError)
	}
	lines := string(content)
	test.Logf("census:\n%s", lines)
	if !regexp.MustCompile(`(?m)^audit witness [0-9a-f]{64} mismatch [0-9a-f]{64} [0-9a-f]{64} \S+$`).MatchString(
		lines,
	) {
		test.Fatalf(
			"a product baking its build directory into a binary: census %q, want a mismatch audit line as Loom reads it",
			lines,
		)
	}
	if !regexp.MustCompile(
		`(?m)^audit-difference witness [0-9a-f]{64} witness\.o \(ELF section \.rodata\S*, at its byte \d+\)$`,
	).MatchString(lines) {
		test.Errorf("census %q, want an audit-difference line naming witness.o and the section holding the path", lines)
	}
}

// bakingItsDirectory writes witness.o in the product's directory: a hand-built `ELF` object whose .rodata holds the
// build directory, as a C file compiled where it stands with no prefix map would leave it. No compiler is used. A
// compiled object's path would need clang, which the census forbids outside go/compiler/native, and native.Build maps
// the build directory out, so the audit would see no mismatch. The hand-built object is the same on every box.
func bakingItsDirectory(test *testing.T) func(directory string) error {
	return func(directory string) error {
		return os.WriteFile(filepath.Join(directory, "witness.o"), elfHolding(directory), 0o644)
	}
}

// elfHolding is a minimal ELF64 relocatable object, as debug/elf reads it: a null section, .rodata holding text and a
// NUL, and .shstrtab, with the section headers last.
func elfHolding(text string) []byte {
	names := "\x00.rodata\x00.shstrtab\x00"
	rodata := append([]byte(text), 0)
	var body bytes.Buffer
	body.Write(make([]byte, 64))
	rodataOffset := body.Len()
	body.Write(rodata)
	namesOffset := body.Len()
	body.WriteString(names)
	for body.Len()%8 != 0 {
		body.WriteByte(0)
	}
	sectionsOffset := body.Len()
	type section struct {
		Name, Type     uint32
		Flags, Address uint64
		Offset, Size   uint64
		Link, Info     uint32
		Align, Entity  uint64
	}
	for _, header := range []section{
		{},
		{
			Name:   1,
			Type:   uint32(elf.SHT_PROGBITS),
			Flags:  uint64(elf.SHF_ALLOC),
			Offset: uint64(rodataOffset),
			Size:   uint64(len(rodata)),
			Align:  1,
		},
		{Name: 9, Type: uint32(elf.SHT_STRTAB), Offset: uint64(namesOffset), Size: uint64(len(names)), Align: 1},
	} {
		if writeError := binary.Write(&body, binary.LittleEndian, header); writeError != nil {
			// Invariant: binary.Write takes any fixed-size struct, as section is, and a bytes.Buffer takes every write.
			panic(writeError)
		}
	}
	content := body.Bytes()
	copy(content, []byte{0x7f, 'E', 'L', 'F', byte(elf.ELFCLASS64), byte(elf.ELFDATA2LSB), byte(elf.EV_CURRENT)})
	binary.LittleEndian.PutUint16(content[16:], uint16(elf.ET_REL))
	binary.LittleEndian.PutUint16(content[18:], uint16(elf.EM_X86_64))
	binary.LittleEndian.PutUint32(content[20:], uint32(elf.EV_CURRENT))
	binary.LittleEndian.PutUint64(content[40:], uint64(sectionsOffset))
	binary.LittleEndian.PutUint16(content[52:], 64)
	binary.LittleEndian.PutUint16(content[58:], 64)
	binary.LittleEndian.PutUint16(content[60:], 3)
	binary.LittleEndian.PutUint16(content[62:], 2)
	return content
}

// firstDifference names a file only one copy holds, a differing byte's offset in a file that is no object, and the
// differing section of a hand-written `ELF` object, never a header byte the section's length moved; alike copies read
// as "". Mutants: the section lookup skipped (the offset is named instead); the walk stopping at the first file.
func TestTheFirstDifferenceIsAFileAndWhereInIt(test *testing.T) {
	test.Parallel()
	copyWith := func(files map[string][]byte) string {
		directory := test.TempDir()
		for name, content := range files {
			if writeError := os.WriteFile(filepath.Join(directory, name), content, 0o644); writeError != nil {
				test.Fatal(writeError)
			}
		}
		return directory
	}
	for _, check := range []struct {
		name            string
		stored, rebuilt map[string][]byte
		want            string
	}{
		{"alike", map[string][]byte{"a": []byte("x")}, map[string][]byte{"a": []byte("x")}, ""},
		{
			"only stored",
			map[string][]byte{"a": []byte("x"), "b": nil},
			map[string][]byte{"a": []byte("x")},
			"b (only in the stored copy)",
		},
		{
			"text",
			map[string][]byte{"a": []byte("x"), "b": []byte("abcd")},
			map[string][]byte{"a": []byte("x"), "b": []byte("abXd")},
			"b at byte 2",
		},
		{
			"object",
			map[string][]byte{"o": elfHolding("/tmp/one")},
			map[string][]byte{"o": elfHolding("/tmp/longer")},
			"o (ELF section .rodata, at its byte 5)",
		},
	} {
		got, firstDifferenceError := firstDifference(copyWith(check.stored), copyWith(check.rebuilt))
		if firstDifferenceError != nil || got != check.want {
			test.Errorf("%s: %q, %v, want %q", check.name, got, firstDifferenceError, check.want)
		}
	}
}
