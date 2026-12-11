package oracle

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/javascript"
)

var stdoutHandleOtherMembers = []struct{ file, node, diagnostic string }{
	{
		"queue.a",
		"0\n",
		"2:16: stage 0 can't lower process.stdout._handle seen as { writeQueueSize?: number; }, which names writeQueueSize where the runtime's stdout handle holds only setBlocking yet",
	},
	{
		"bytes.a",
		"0\n",
		"2:16: stage 0 can't lower process.stdout._handle seen as { bytesRead?: number; }, which names bytesRead where the runtime's stdout handle holds only setBlocking yet",
	},
	{
		"any_fd.a",
		"1\n",
		"2:16: stage 0 can't lower process.stdout._handle seen as { fd?: number; writeQueueSize?: number; }, which names fd where the runtime's stdout handle holds only setBlocking yet",
	},
	{
		"typed_fd.a",
		"1\n",
		"3:16: stage 0 can't lower process.stdout._handle seen as Handle, which names fd where the runtime's stdout handle holds only setBlocking yet",
	},
	{
		"any_in.a",
		"true\n",
		"2:16: stage 0 can't lower process.stdout._handle seen as { fd?: number; writeQueueSize?: number; }, which names fd where the runtime's stdout handle holds only setBlocking yet",
	},
	{
		"any_keyed.a",
		"1\n",
		"2:16: stage 0 can't lower process.stdout._handle seen as { fd?: number; writeQueueSize?: number; }, which names fd where the runtime's stdout handle holds only setBlocking yet",
	},
	{"empty_in.a", "true\n", ""},
	{
		"alias_fd.a",
		"1\n",
		"3:14: Adamic 0.1 refuses an unproven relation from {} to { fd?: number; }: optional field fd has no proven compatible presence/type; keep compatible optional fields in both views, or construct an object with explicitly compatible fields (adamic/no-optional-widening); use a proven upcast, narrow a discriminated union by its tag (`if (shape.kind !== 'Circle') panic('why')`), downcast along nominal class ancestry, or move the file to `.ts`, where a member cast is checked (adamic/no-unchecked-cast)",
	},
	{
		"alias_keyed.a",
		"1\n",
		"3:14: Adamic 0.1 refuses an unproven relation from {} to { fd?: number; }: optional field fd has no proven compatible presence/type; keep compatible optional fields in both views, or construct an object with explicitly compatible fields (adamic/no-optional-widening); use a proven upcast, narrow a discriminated union by its tag (`if (shape.kind !== 'Circle') panic('why')`), downcast along nominal class ancestry, or move the file to `.ts`, where a member cast is checked (adamic/no-unchecked-cast)",
	},
	{
		"alias_queue.a",
		"0\n",
		"3:14: Adamic 0.1 refuses an unproven relation from {} to { writeQueueSize?: number; }: optional field writeQueueSize has no proven compatible presence/type; keep compatible optional fields in both views, or construct an object with explicitly compatible fields (adamic/no-optional-widening); use a proven upcast, narrow a discriminated union by its tag (`if (shape.kind !== 'Circle') panic('why')`), downcast along nominal class ancestry, or move the file to `.ts`, where a member cast is checked (adamic/no-unchecked-cast)",
	},
	// In .ts a cast whose only failure is an optional field the source lacks is rule 3300's to judge
	// (Adamic.md#shapes.optional-widening-end-state built for the cast, #zkp356b), and 3300 refuses it here in its own
	// words: {} is a structural source that can hide fd, and the host handle does hold one, so no relation view is
	// recorded and the cast stays refused.
	{
		"alias_fd_ts.ts",
		"1\n",
		"3:14: Adamic 0.1 refuses optional property fd in { fd?: number; } absent from structural source {}, which can hide fields; declare fd on the source type, or build a fresh object with known fields (adamic/no-optional-widening)",
	},
	{
		"alias_keyed_ts.ts",
		"1\n",
		"3:14: Adamic 0.1 refuses optional property fd in { fd?: number; } absent from structural source {}, which can hide fields; declare fd on the source type, or build a fresh object with known fields (adamic/no-optional-widening)",
	},
	{
		"alias_queue_ts.ts",
		"0\n",
		"3:14: Adamic 0.1 refuses optional property writeQueueSize in { writeQueueSize?: number; } absent from structural source {}, which can hide fields; declare writeQueueSize on the source type, or build a fresh object with known fields (adamic/no-optional-widening)",
	},
}

func stdoutHandleOtherMemberPath(file string) string {
	return "go/tests/oracle/testdata/node_process_handle_other_members/" + file
}

func init() {
	// The refused sources stay out of executable corpora, as the detached-handle
	// witnesses do. The one runtime-stop source has an ordinary count record.
	const file = "empty_in.a"
	path := stdoutHandleOtherMemberPath(file)
	additionalFixtureCounts = append(
		additionalFixtureCounts,
		countCase{path, func(test *testing.T) (string, func() string) {
			return counted(test, path, false, nil, false, false)
		}},
	)
}

// The initial view and later cast stops already protect the named members.
// The empty view's in test reaches the host stop instead. Removing the initial
// view check reds /any_fd.a, /typed_fd.a, /any_in.a, /any_keyed.a, /queue.a and /bytes.a.
func TestNodeProcessStdoutHandleOtherMembers(test *testing.T) {
	test.Parallel()
	for _, each := range stdoutHandleOtherMembers {
		test.Run(each.file, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(filepath.Join(repository, stdoutHandleOtherMemberPath(each.file)))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			runner := filepath.Join(repository, "go/tests/oracle/node/node.mjs")
			for _, destination := range []string{"pipe", "tty"} {
				truth := nodeProcessTerminal(
					test,
					destination,
					"node",
					"--disable-warning=ExperimentalWarning",
					runner,
					path,
				)
				want := each.node
				// The descriptor number depends on the terminal and open descriptors;
				// the pin requires the numeric value Node supplies, never undefined.
				if destination == "tty" && each.node == "1\n" {
					fd, parseError := strconv.Atoi(strings.TrimSuffix(string(truth.stdout), "\n"))
					if parseError != nil || fd < 0 {
						test.Fatalf("terminal descriptor: %+v", truth)
					}
					want = string(truth.stdout)
				}
				if difference := disagreement(run{stdout: []byte(want)}, truth); difference != "" {
					test.Fatalf("Node %s: %s: %+v", destination, difference, truth)
				}
			}
			program, loweredError := lowered(test, path)
			if each.diagnostic != "" {
				if loweredError == nil || loweredError.Error() != path+":"+each.diagnostic {
					test.Fatalf("want exact stop %q, got %v", each.diagnostic, loweredError)
				}
				return
			}
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			want := run{exitCode: 70, stderr: []byte(
				"adamic: panic: this runtime value's properties aren't read by a run-time key yet (reading 'fd')\n",
			)}
			got, binary := nativelyUncached(test, program)
			if difference := disagreement(want, got); difference != "" {
				test.Fatalf("native pipe: %s: %+v", difference, got)
			}
			script := filepath.Join(test.TempDir(), "program.mjs")
			if writeError := os.WriteFile(script, []byte(javascript.JavaScript(program)), 0o600); writeError != nil {
				test.Fatal(writeError)
			}
			for _, destination := range []string{"pipe", "tty"} {
				for _, backend := range []struct {
					name    string
					command []string
				}{
					{"native", []string{binary}},
					{"javascript", []string{"node", "--disable-warning=ExperimentalWarning", runner, script}},
				} {
					got := nodeProcessTerminal(test, destination, backend.command...)
					if difference := disagreement(want, got); difference != "" {
						test.Fatalf("%s %s: %s: %+v", backend.name, destination, difference, got)
					}
				}
			}
		})
	}
}
