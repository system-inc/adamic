package lint

import (
	"fmt"
	"regexp"
	"testing"
)

// countedStderr is all a counted build of the lint program writes to stderr: a record for each graph region as its
// last outside reference goes (internal/native_runtime/c/graph_regions.c's report, under ADAMIC_COUNT), then, as it
// exits, the regions it made when it made any and the counts line last (count.c's adamic_count_report). Any other line,
// or a counts line that isn't last, is a diagnostic the program shouldn't have written.
var countedStderr = regexp.MustCompile(
	`\A(?:adamic: graph region: live \d+ bytes \d+ reachable \d+ bytes \d+ unreachable \d+ bytes \d+ metadata \d+\n)*` +
		`(?:adamic: graph counts: regions \d+ merges \d+\n)?` +
		`adamic: counts: allocations \d+ frees \d+ retains \d+ releases \d+ peak \d+ regions \d+\n\z`,
)

// countedStderrError is nil when stderr holds only the counted build's own records, ending in its counts line.
func countedStderrError(stderr []byte) error {
	if !countedStderr.Match(stderr) {
		return fmt.Errorf("unexpected counted stderr: %s", stderr)
	}
	return nil
}

// The reader takes the records a counted graph program writes and refuses everything else beside them.
func TestCountedStderrRecords(test *testing.T) {
	test.Parallel()
	const region = "adamic: graph region: live 1 bytes 64 reachable 1 bytes 64 unreachable 0 bytes 0 metadata 16\n"
	const regions = "adamic: graph counts: regions 2 merges 0\n"
	const counts = "adamic: counts: allocations 107 frees 107 retains 970 releases 585 peak 84 regions 0\n"
	for _, row := range []struct {
		name   string
		stderr string
		read   bool
	}{
		{"counts alone", counts, true},
		{"graph regions, then counts", region + region + regions + counts, true},
		{"a region record without the regions line", region + counts, true},
		{"nothing", "", false},
		{"no counts line", region, false},
		{"a panic before the counts", "adamic: panic: lost\n" + counts, false},
		{"a region record after the counts", counts + region, false},
		{"a cut region record", "adamic: graph region: live 1 bytes 64\n" + counts, false},
		{"a counts line with no newline", counts[:len(counts)-1], false},
	} {
		if read := countedStderrError([]byte(row.stderr)) == nil; read != row.read {
			test.Errorf("%s: read %t, want %t", row.name, read, row.read)
		}
	}
}
