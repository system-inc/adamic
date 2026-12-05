package oracles

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// The plan as every unit of one process shares it. Each unit's protocol and
// specifications are held as bytes: the files expressionUnits wrote belong to
// the unit that built the plan and are removed when that unit ends.
type expressionGateUnits struct {
	Plan                       *CorpusPlan
	texts, specs, Answers      [][]byte
	gapText, gapSpecs, GapWant []byte
	builder                    string
	// corpus is the expression corpus product the plan was made from, canonical (tsPrinterOracleCorpus), which the
	// expression shards product is built from.
	corpus string
}

// A unit's own protocol and specifications, written where its children read them.
func (units *expressionGateUnits) Unit(test *testing.T, number int) CorpusShard {
	test.Helper()
	directory := test.TempDir()
	shard := CorpusShard{
		Indices: units.Plan.Shards[number].Indices,
		Text:    filepath.Join(directory, fmt.Sprintf("shard-%03d.txt", number)),
		Specs:   filepath.Join(directory, fmt.Sprintf("shard-%03d.json", number)),
	}
	if writeError := os.WriteFile(shard.Text, units.texts[number], 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	if writeError := os.WriteFile(shard.Specs, units.specs[number], 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	return shard
}

// The loud gap unit's inputs. The Prettier script knows its gap proof by the name gaps.json.
func (units *expressionGateUnits) Gaps(test *testing.T) string {
	test.Helper()
	directory := test.TempDir()
	for name, data := range map[string][]byte{"gaps.txt": units.gapText, "gaps.json": units.gapSpecs} {
		if writeError := os.WriteFile(filepath.Join(directory, name), data, 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	return directory
}
