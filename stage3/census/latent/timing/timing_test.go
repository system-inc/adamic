package timing

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"testing"
)

func TestLatentUnitTimerWritesSeparateSequentialRecords(test *testing.T) {
	test.Parallel()
	var output bytes.Buffer
	timer := NewUnitTimer(&output)
	if stopError := timer.Start("first.ts", "first.ts:1:1")(); stopError != nil {
		test.Fatal(stopError)
	}
	func() {
		stop := timer.Start("second.ts", "second.ts:2:1")
		defer func() {
			if stopError := stop(); stopError != nil {
				test.Error(stopError)
			}
		}()
		defer func() { _ = recover() }()
		panic("lowering failure")
	}()
	decoder := json.NewDecoder(&output)
	for index, name := range []string{"first.ts", "second.ts"} {
		var record map[string]json.RawMessage
		if decodeError := decoder.Decode(&record); decodeError != nil {
			test.Fatal(decodeError)
		}
		// Each field is read on its own, so one that is missing or of another type fails the record.
		var file string
		var recordedWhere string
		var wall float64
		var cpu float64
		fieldsError := errors.Join(
			json.Unmarshal(record["file"], &file),
			json.Unmarshal(record["where"], &recordedWhere),
			json.Unmarshal(record["wall_seconds"], &wall),
			json.Unmarshal(record["cpu_seconds"], &cpu),
		)
		where := []string{"first.ts:1:1", "second.ts:2:1"}[index]
		if len(record) != 4 ||
			fieldsError != nil ||
			file != name ||
			recordedWhere != where ||
			wall <= 0 ||
			cpu < 0 {
			test.Fatalf(
				"invalid unit time: %d fields, file %q, where %q, wall %v, cpu %v: %v",
				len(record),
				file,
				recordedWhere,
				wall,
				cpu,
				fieldsError,
			)
		}
	}
	var extra UnitTime
	if decodeError := decoder.Decode(&extra); !errors.Is(decodeError, io.EOF) {
		test.Fatalf("extra record: %v", decodeError)
	}
	var disabled *UnitTimer
	if stopError := disabled.Start("untimed.ts", "untimed.ts:1:1")(); stopError != nil {
		test.Fatalf("an untimed census wrote a record: %v", stopError)
	}
}

// refusingWriter refuses every write, as a full disk or a closed times file does.
type refusingWriter struct{}

var errorWriteRefused = errors.New("write refused")

func (refusingWriter) Write([]byte) (int, error) { return 0, errorWriteRefused }

// A record the times file can't take is the caller's to handle, so stop returns the write's error.
func TestLatentUnitTimerReturnsTheWriteError(test *testing.T) {
	test.Parallel()
	timer := NewUnitTimer(refusingWriter{})
	if stopError := timer.Start("refused.ts", "refused.ts:1:1")(); !errors.Is(stopError, errorWriteRefused) {
		test.Fatalf("stop returned %v, want the write's error", stopError)
	}
}
