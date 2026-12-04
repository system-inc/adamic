package oracles

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// The partition as every statement test of one process shares it. Each shard's
// protocol and specifications are held as bytes: the files statementShards wrote
// belong to the test that built the partition and are removed when that test ends.
type StatementGateShards struct {
	Cases, Want, Specs    string
	Shards                []statementShard
	texts, specifications [][]byte
	builder               string
}

// One shard's protocol and specifications, written where its own test reads them.
func (gate *StatementGateShards) Shard(test *testing.T, number int) statementShard {
	test.Helper()
	directory := test.TempDir()
	shard := gate.Shards[number]
	shard.Text = filepath.Join(directory, fmt.Sprintf("statement-shard-%03d.txt", number))
	shard.Specs = filepath.Join(directory, fmt.Sprintf("statement-shard-%03d.json", number))
	if writeError := os.WriteFile(shard.Text, gate.texts[number], 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	if writeError := os.WriteFile(shard.Specs, gate.specifications[number], 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	return shard
}
