package oracle

import (
	"bytes"
	"path/filepath"
	"testing"
)

// #1trc7d3: a const alias of process.stdout writes and reads isTTY and columns as process.stdout does, on the
// release and sanitized builds and the JavaScript backend, held to Node byte for byte with nothing leaked:
// strings from the module and a function in call order beside console.log (alias_strings.a), a Uint8Array's
// bytes (alias_bytes.a, on #vndytkn), and the terminal reads, piped here (alias_tty.a). Each fixture's Node
// output is pinned, so none can pass by printing nothing.
func TestStdoutAlias(test *testing.T) {
	test.Parallel()
	for name, printed := range map[string][]byte{
		"alias_strings.a": []byte("a\nb\nc\nd\n"),
		"alias_bytes.a":   {0x80, 0xff, 0x0a, 'a', 'f', 't', 'e', 'r', '\n'},
		"alias_tty.a":     []byte("not a terminal\nno columns\n"),
	} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(
				filepath.Join(repository, "internal/oracle/testdata/stdout_alias", name),
			)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			node := onNode(test, path)
			if node.exitCode != 0 || !bytes.Equal(node.stdout, printed) || len(node.stderr) != 0 {
				test.Fatalf(
					"Node: exit %d, stdout %q, stderr %q; want stdout %q",
					node.exitCode,
					node.stdout,
					node.stderr,
					printed,
				)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatalf("a const alias of process.stdout must lower: %v", loweredError)
			}
			sanitized, binary := natively(test, program)
			for backend, got := range map[string]run{
				"release":    released(test, program),
				"sanitized":  sanitized,
				"javascript": onJavaScriptBackend(test, program),
			} {
				if difference := disagreement(node, got); difference != "" {
					test.Fatalf(
						"%s disagrees with Node (%s): Node %q; %s exit %d, stdout %q, stderr %q",
						backend,
						difference,
						node.stdout,
						backend,
						got.exitCode,
						got.stdout,
						got.stderr,
					)
				}
			}
			if report := leaks(test, program, binary); report != "" {
				test.Fatal(report)
			}
		})
	}
}
