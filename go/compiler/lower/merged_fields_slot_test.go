package lower

import (
	"errors"
	"strings"
	"testing"
)

func TestMergedFieldUnknownSlot(test *testing.T) {
	test.Parallel()
	const prefix = "class Merged { a = 1; }\ninterface Merged { f?: string | bigint; }\nconst m = new Merged();\n"
	for _, probe := range []struct{ name, access string }{
		{"read", "console.log(typeof m.f);"},
		{"bracket read", "console.log(typeof m['f']);"},
		{"write", "m.f = 'x';"},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceAsError := lowerSourceAs(test, prefix+probe.access, ".ts")
			var stop *NotYet
			if !errors.As(lowerSourceAsError, &stop) || !strings.Contains(
				stop.What,
				"accessing f from the interface merge of class Merged without a known slot representation",
			) {
				test.Fatalf("want the merged slot diagnostic, got %v", lowerSourceAsError)
			}
		})
	}
	test.Run("unused", func(test *testing.T) {
		test.Parallel()
		program := lowersAndAgreesWithNodeAs(test, prefix+"console.log(String(m.a));", ".ts")
		if len(program.Classes) != 1 ||
			program.Classes[0].Name != "Merged" ||
			holdsSlot(program.Classes[0].Fields, "f") {
			test.Fatal("want the Merged layout without a slot for f")
		}
	})
}
