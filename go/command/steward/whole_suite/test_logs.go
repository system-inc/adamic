package whole_suite

import (
	"os"
	"path/filepath"

	"github.com/system-inc/adamic/go/command/steward/audit_reads"
)

// testLogWrapper is the program go test's -exec runs each package's test binary through, `bash <wrapper> <folder>
// <tree> <test binary> [arguments]`, in the package's directory, so the binary writes its test log to
// <folder>/<the package's directory>/testlog.txt. go writes a test log itself only for a result it may cache, and the
// suite runs with -count=1; a log's flag handed to every package alike would have them all write one file. The wrapper
// becomes the binary (exec), so its pid, its signals and its exit are the test's own.
//
// A binary still held open for writing, as one go has just linked can be while another process starts, can't be run
// yet. go asks again when it runs a binary itself and can't when a wrapper does, so the wrapper asks again, for two
// seconds, and then says so and exits 126, which fails the package.
const testLogWrapper = `folder=$1 tree=$2 binary=$3
shift 3
case "$PWD" in
	"$tree") directory=$folder ;;
	"$tree"/*) directory=$folder/${PWD#"$tree"/} ;;
	*) echo "test-log: $binary runs in $PWD, outside the tree $tree" >&2; exit 125 ;;
esac
mkdir -p "$directory" || exit 125
shopt -s execfail
for attempt in 1 2 3 4 5 6 7 8 9 10; do
	exec "$binary" "-test.testlogfile=$directory/` + audit_reads.TestLogName + `" "$@"
	sleep 0.2
done
echo "test-log: $binary couldn't be started in $attempt attempts, so its package didn't run" >&2
exit 126
`

// testLogWrapperName and testLogFolderName are the wrapper's file and the logs' folder in the step's scratch, beside
// the tree, where no test that walks the tree or its temporary directory meets them.
const (
	testLogWrapperName = "test-log.sh"
	testLogFolderName  = "test-logs"
)

// testLogs is where a run's test logs are written: the wrapper's file and the folder it writes them in.
type testLogs struct {
	wrapper string
	folder  string
}

// layTestLogs writes the wrapper and makes the logs' folder in scratch.
func layTestLogs(scratch string) (testLogs, error) {
	logs := testLogs{
		wrapper: filepath.Join(scratch, testLogWrapperName),
		folder:  filepath.Join(scratch, testLogFolderName),
	}
	if writeError := os.WriteFile(logs.wrapper, []byte(testLogWrapper), 0o600); writeError != nil {
		return testLogs{}, writeError
	}
	return logs, os.Mkdir(logs.folder, 0o700)
}

// arguments are the logs as the suite's script takes them, two arguments.
func (logs testLogs) arguments() []string {
	return []string{logs.wrapper, logs.folder}
}
