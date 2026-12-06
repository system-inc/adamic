package gate_sample

import "fmt"

// Selection contains repository-relative paths. Samples are sorted; full mode
// preserves the caller's order.
type Selection struct {
	Paths                 []string
	Sample                bool
	Total, Stride, Offset int
}

// Log returns the landing gate's stable diagnostic. Call it once per sampled test.
func (selection Selection) Log(testName string) string {
	return fmt.Sprintf(
		"gate-sample: %s %d/%d files, stride %d, offset %d",
		testName,
		len(selection.Paths),
		selection.Total,
		selection.Stride,
		selection.Offset,
	)
}

// Generated adds a deterministic generated corpus keyed by its enumeration index.
// controls are indices of explicit checks which run at every offset. Physical
// changed-path inclusion has already been resolved by Select.
func (selection Selection) Generated(count int, controls ...int) Selection {
	keep := make(map[int]bool, len(controls))
	for _, index := range controls {
		keep[index] = true
	}
	selection.Total += count
	for index := 0; index < count; index++ {
		if !selection.Sample || index%selection.Stride == selection.Offset || keep[index] {
			selection.Paths = append(selection.Paths, GeneratedKey(index))
		}
	}
	return selection
}
