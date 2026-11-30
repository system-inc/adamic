package oracle

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// #jwm9r60: SHA-256 written in Adamic (testdata/sha256/sha256.a), the checksum Genesis's .dna header pins, held to the
// standard and not only to itself: corpus.a's every line is the digest Go's crypto/sha256 gives the same bytes, Node's
// createHash gives those digests too, and native, the release build and the JavaScript backend agree with Node.

// sha256FilledLengths are corpus.a's filled inputs, in its order: the padding's edges (55 is the longest tail one
// block holds, 56 to 63 need a second, 64 is a whole block), then 1000 and a multi-megabyte input.
var sha256FilledLengths = []int{55, 56, 57, 63, 64, 65, 119, 120, 127, 128, 129, 1000, 3000000}

// sha256NistMessage is FIPS 180-4's 448-bit example message, whose 56 bytes need a second padding block.
const sha256NistMessage = "abcdbcdecdefdefgefghfghighijhijkijkljklmklmnlmnomnopnopq"

// sha256Filled is corpus.a's filled: byte i of an input of length n is (i * 31 + n * 7 + 11) & 255.
func sha256Filled(length int) []byte {
	bytes := make([]byte, length)
	for index := range bytes {
		bytes[index] = byte((index*31 + length*7 + 11) & 255)
	}
	return bytes
}

// sha256CorpusInputs are corpus.a's inputs, in the order it prints them.
func sha256CorpusInputs() [][]byte {
	inputs := [][]byte{sha256Filled(0), sha256Filled(1), []byte("abc")}
	for _, length := range sha256FilledLengths {
		inputs = append(inputs, sha256Filled(length))
	}
	return append(inputs, []byte(sha256NistMessage))
}

// Node's run of corpus.a prints, a line an input, its length and the digest crypto/sha256 gives it; Node's own
// createHash, over the same inputs built by the same rule in Node, prints the same lines; and native under the
// sanitizers, the release build and the JavaScript backend each agree with Node, with nothing leaked. FIPS 180-4's
// own digests of "abc" and the 448-bit message are pinned beside them, so the reference is the standard's.
// Mutants (testdata/sha256/sha256.mutants.md, each run on Node over a .ts copy): round constant 17 off by one, and every
// line differs; the second padding block dropped, and the lines of length 56, 57, 63, 120, 127 and the 448-bit
// message differ; the length's low word written in bytes, not bits, and every line but the empty input's differs.
func TestSha256AgreesWithNode(t *testing.T) {
	t.Parallel()
	var expected strings.Builder
	for _, input := range sha256CorpusInputs() {
		digest := sha256.Sum256(input)
		fmt.Fprintf(&expected, "%d %s\n", len(input), hex.EncodeToString(digest[:]))
	}
	for _, pinned := range []string{
		"3 ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad\n",
		"56 248d6a61d20638b8e5c026930c3e6039a33ce45964ff2167f6ecedd419db06c1\n",
	} {
		if !strings.Contains(expected.String(), pinned) {
			t.Fatalf("crypto/sha256 doesn't give FIPS 180-4's digest %q; it gives:\n%s", pinned, expected.String())
		}
	}
	lengths := make([]string, len(sha256FilledLengths))
	for index, length := range sha256FilledLengths {
		lengths[index] = strconv.Itoa(length)
	}
	script := `const { createHash } = require('node:crypto');
const filled = (length) => {
	const bytes = new Uint8Array(length);
	for (let index = 0; index < length; index++) bytes[index] = (index * 31 + length * 7 + 11) & 255;
	return bytes;
};
const inputs = [filled(0), filled(1), Buffer.from('abc'), ...[` + strings.Join(lengths, ", ") + `].map(filled), Buffer.from(` + strconv.Quote(sha256NistMessage) + `)];
for (const bytes of inputs) console.log(bytes.length + ' ' + createHash('sha256').update(bytes).digest('hex'));
`
	createHash := execute(t, "node", "-e", script)
	if createHash.exitCode != 0 || string(createHash.stdout) != expected.String() || len(createHash.stderr) != 0 {
		t.Fatalf("Node's createHash: %s; crypto/sha256 gives %q", optionsBaseShown(createHash), expected.String())
	}
	path, err := filepath.Abs(filepath.Join(repository, "internal/oracle/testdata/sha256/corpus.a"))
	if err != nil {
		t.Fatal(err)
	}
	node := onNode(t, path)
	if node.exitCode != 0 || string(node.stdout) != expected.String() || len(node.stderr) != 0 {
		t.Fatalf("Node: %s; crypto/sha256 gives %q", optionsBaseShown(node), expected.String())
	}
	program, err := lowered(t, path)
	if err != nil {
		t.Fatalf("sha256 over bytes must lower: %v", err)
	}
	sanitized, binary := natively(t, program)
	for backend, got := range map[string]run{"release": released(t, program), "sanitized": sanitized, "javascript": onJavaScriptBackend(t, program)} {
		if difference := disagreement(node, got); difference != "" {
			t.Fatalf("%s disagrees with Node (%s): Node %s; %s %s", backend, difference, optionsBaseShown(node), backend, optionsBaseShown(got))
		}
	}
	if report := leaks(t, program, binary); report != "" {
		t.Fatal(report)
	}
}
