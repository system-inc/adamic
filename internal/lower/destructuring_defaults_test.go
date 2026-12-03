package lower

import (
	"errors"
	"os"
	"testing"
)

func TestDestructuringMaybeBooleanStops(test *testing.T) {
	test.Parallel()
	source, err := os.ReadFile("../oracle/testdata/destructure_union_refused/maybe_boolean.a")
	if err != nil {
		test.Fatal(err)
	}
	_, err = lowerSource(test, string(source))
	var stop *NotYet
	if !errors.As(err, &stop) || stop.What != "a destructured name held otherwise than its field" {
		test.Fatalf("want the optional boolean field refusal, got %v", err)
	}
}
