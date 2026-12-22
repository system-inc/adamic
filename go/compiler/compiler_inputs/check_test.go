package compiler_inputs

import (
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
)

// keyed is the key of a product that declares files, in the repository it's asked of.
func keyed(files []string) func(root string) (string, error) {
	return func(root string) (string, error) {
		return build_cache.Key(root, build_cache.Inputs{Name: "stand-in", Files: files})
	}
}

// CheckKey passes a key that names Lowering and the product's own files, and fails the two ways a key goes wrong:
// declaring tsc whole (a baseline edit moves it) and declaring no compiler (a linked package's edit keeps it).
func TestCheckKeyTellsTheCompilerFromTscWhole(test *testing.T) {
	test.Parallel()
	own := []string{"stage1/stand-in", "stage1/stand-in/port.ts"}
	if checkKeyError := CheckKey(own, keyed(append(Lowering(), own...))); checkKeyError != nil {
		test.Fatalf("a key naming Lowering: %v", checkKeyError)
	}
	for _, wrong := range []struct {
		name  string
		files []string
		want  string
	}{
		{
			"tsc whole",
			append(append(Lowering(), own...), "libraries/cohere/libraries/typescript_go/tsc"),
			"names tsc whole",
		},
		{"no compiler", own, "doesn't name the compiler"},
	} {
		checkKeyError := CheckKey(own, keyed(wrong.files))
		if checkKeyError == nil || !strings.Contains(checkKeyError.Error(), wrong.want) {
			test.Errorf("a key declaring %s: got %v, want an error saying it %s", wrong.name, checkKeyError, wrong.want)
		}
	}
}

// CheckKeyMovesWith passes a key that declares the file, or a folder over it, and fails one that declares neither.
// Mutant: the edit not written, and every key fails.
func TestCheckKeyMovesWithTellsAnUndeclaredFile(test *testing.T) {
	test.Parallel()
	for _, checked := range []struct {
		name  string
		files []string
		moves bool
	}{
		{"the file", []string{"stage1/other.a", "stage1/program.a"}, true},
		{"its folder", []string{"stage1"}, true},
		{"another file", []string{"stage1/other.a"}, false},
	} {
		checkKeyError := CheckKeyMovesWith("stage1/program.a", checked.files, keyed(checked.files))
		if moves := checkKeyError == nil; moves != checked.moves {
			test.Errorf("a key declaring %s: got %v, want moves %t", checked.name, checkKeyError, checked.moves)
		}
	}
}
