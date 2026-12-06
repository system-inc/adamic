package markdown_blocks

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"testing"
	"time"

	"github.com/system-inc/adamic/stage1/cohere/markdown_blocks/oracles"
)

type auditInput = oracles.AuditInput
type auditOutput struct {
	Name      string   `json:"name"`
	Auto      string   `json:"auto"`
	Off       string   `json:"off"`
	AutoError string   `json:"autoError"`
	OffError  string   `json:"offError"`
	Embeds    []string `json:"embeds"`
}

// census reports whether the corpus covers every Markdown file in the repository and its submodules. It is
// opt-in: that set moves with every commit and every cohere bump, and a gate must not turn red on a README this
// unit never owned. Without it the corpus is this unit's own files plus the generated documents.
func census() bool { return oracles.Census() }

func auditCorpus(test *testing.T, root string) ([]auditInput, int) {
	// The corpus's files are this package's Markdown documents as oracles/testdata/auditcorpus freezes them, which
	// are the oracles package's own files, not this one's. Only the opt-in census (ADAMIC_MARKDOWNBLOCKS_CENSUS),
	// which no gate sets, lists the repository's live Markdown files and its ignore rules.
	// Reads: stage1/cohere/markdown_blocks/oracles/testdata/auditcorpus/*
	return oracles.AuditCorpus(test, root)
}

func auditResults(test *testing.T, name string, result run) []auditOutput {
	test.Helper()
	clean(test, name, result)
	var answers []auditOutput
	for _, line := range bytes.Split(bytes.TrimSuffix(result.stdout, []byte("\n")), []byte("\n")) {
		var answer auditOutput
		if decodeError := json.Unmarshal(line, &answer); decodeError != nil {
			test.Fatal(decodeError)
		}
		if answer.AutoError != "" || answer.OffError != "" {
			test.Fatalf("%s formatting error at %s: %s %s", name, answer.Name, answer.AutoError, answer.OffError)
		}
		answers = append(answers, answer)
	}
	return answers
}

// Not parallel: wholeDocumentPreflightShared is initialized for the parallel preflight shards. prepares the shared
// oracle binaries and corpus before parallel leaves run.
// Not parallel: prepares the shared oracle binaries and corpus before parallel leaves run.
func TestWholeDocumentOraclePreflight_Setup(test *testing.T) {
	started := time.Now()
	fixture := wholeDocumentPreflight(test)
	for shard, cases := range fixture.shards {
		for _, input := range cases {
			digest := sha256.Sum256([]byte(input.Name))
			assigned := int(
				uint32(digest[0])<<24|uint32(digest[1])<<16|uint32(digest[2])<<8|uint32(digest[3]),
			) % testWholeDocumentOraclePreflightShards
			if assigned != shard {
				test.Fatalf("incorrect shard for %s", input.Name)
			}
		}
	}
	test.Logf("TestWholeDocumentOraclePreflight_Setup %.6fs", time.Since(started).Seconds())
}

func firstDifference(left, right string) int {
	index := 0
	for index < len(left) && index < len(right) && left[index] == right[index] {
		index++
	}
	return index
}
