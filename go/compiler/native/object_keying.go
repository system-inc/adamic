package native

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

// An objectKeying is main.c's key, read before its compile, and what the recheck after the compile reads again: the
// preprocessing, its bytes and every file it read.
type objectKeying struct {
	key string
	// parts are what key hashes, kept so a test can say which part moved it.
	parts []string
	// compile is the compile keyed, whose directory, program and environment every preprocessing runs with.
	compile *exec.Cmd
	// preprocess are the preprocessing's arguments but its outputs: the compile's flags, -E and main.c.
	preprocess   []string
	preprocessed []byte
	reads        []objectRead
}

// run runs main.c's preprocessing, writing output and whatever more arguments ask, in the compile's directory under
// exactly its environment, and is the bytes written to output and how long clang ran, timed inside its jobserver.Hold
// so a token's wait isn't counted.
func (keying *objectKeying) run(
	jobserver *native_runtime.Jobserver,
	output string,
	arguments ...string,
) ([]byte, time.Duration, error) {
	command := native_runtime.ClangIn(
		keying.compile.Dir,
		keying.compile.Path,
		slices.Concat(keying.preprocess, arguments, []string{"-o", output})...,
	)
	command.Env = keying.compile.Env
	var combined []byte
	var clang time.Duration
	if holdError := jobserver.Hold(func() error {
		return native_runtime.Timed(&clang, func() (combinedOutputError error) {
			combined, combinedOutputError = command.CombinedOutput()
			return combinedOutputError
		})
	}); holdError != nil {
		return nil, clang, fmt.Errorf("%w\n%s", holdError, combined)
	}
	preprocessed, readError := os.ReadFile(filepath.Join(keying.compile.Dir, output))
	return preprocessed, clang, readError
}

// recheck runs main.c's preprocessing again, after its compile, to a second file, and looks again at every file the
// first read: "" when the bytes are the first's and every file has the inode and change time it had, or what differs,
// in which case the compile may have read other bytes than the key did, and its object may not be stored. The second
// preprocessing writes no dependency list: the first's names every file to look at again, and a file the second reads
// that the first didn't changes the bytes.
func (keying *objectKeying) recheck(jobserver *native_runtime.Jobserver) string {
	var differences []string
	preprocessed, rechecking, runError := keying.run(jobserver, "main.recheck.i")
	switch {
	case runError != nil:
		differences = append(differences, fmt.Sprintf("its preprocessing failed after its compile: %v", runError))
	case !bytes.Equal(preprocessed, keying.preprocessed):
		differences = append(differences, "main.c preprocessed to other bytes after its compile than before it")
	}
	looking := time.Now()
	for _, read := range keying.reads {
		if again, objectReadOfError := objectReadOf(
			keying.compile.Dir,
			read.name,
		); objectReadOfError != nil || again != read {
			differences = append(
				differences,
				read.name+" changed between main.c's key and its recheck (its inode or change time moved)",
			)
		}
	}
	rechecking += time.Since(looking)
	native_runtime.BuildLog("cRecheck", "main.c", keying.key, "off", rechecking)
	return strings.Join(differences, "; ")
}
