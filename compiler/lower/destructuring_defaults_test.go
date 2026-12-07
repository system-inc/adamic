package lower

import (
	"errors"
	"os"
	"testing"
)

func TestDestructuringMaybeBooleanStops(test *testing.T) {
	test.Parallel()
	source, readError := os.ReadFile("../../internal/oracle/testdata/destructure_union_refused/maybe_boolean.a")
	if readError != nil {
		test.Fatal(readError)
	}
	_, lowerSourceError := lowerSource(test, string(source))
	var stop *NotYet
	if !errors.As(lowerSourceError, &stop) || stop.What != "a destructured name held otherwise than its field" {
		test.Fatalf("want the optional boolean field refusal, got %v", lowerSourceError)
	}
}
