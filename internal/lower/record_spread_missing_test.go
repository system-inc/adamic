package lower

import (
	"strings"
	"testing"
)

// A spread into record storage from a fixed object that may be undefined keeps main's stop (#bzrdem0,
// s4): only a source whose present arm is record storage is admitted, so Point | undefined is judged
// as Point, a fixed object, and stops where main stops it. The admitted spreads agree with Node in
// internal/oracle's TestRecordSpreadFromMissingAgreesWithNode.
func TestRecordSpreadFromMissingFixedObjectStops(test *testing.T) {
	test.Parallel()
	const source = "interface Point {\n\tx: number;\n\ty: number;\n}\nfunction spread(point: Point | undefined): Record<string, number> {\n\treturn { ...point, z: 1 };\n}\nconsole.log(String(Object.keys(spread(undefined)).length));\n"
	const want = "6:11: stage 0 can't lower a spread into record storage from a fixed object yet"
	for _, extension := range []string{".a", ".ts"} {
		test.Run(extension, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceAsError := lowerSourceAs(test, source, extension)
			if lowerSourceAsError == nil || !strings.HasSuffix(lowerSourceAsError.Error(), "/main"+extension+":"+want) {
				test.Errorf("got %v, want main%s:%s", lowerSourceAsError, extension, want)
			}
		})
	}
}
