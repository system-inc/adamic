package lower

import (
	"testing"
)

// A class whose first new is in another class's constructor, before that constructor sets its last field, is
// lowered with its own methods judged on their own: Reader's this.twice() is a method called on a Reader that's
// whole, not the Holder still being built. Reader is declared above Holder, so its method sits at positions the
// Holder constructor's unset point lies past, which is where the stale point refused it (stage1's CSS tokenizer,
// lowered from the parser's constructor, J-0gbnw5n).
func TestAClassLoweredFromAnotherConstructorJudgesItsOwnMethods(test *testing.T) {
	test.Parallel()
	source := "class Reader {\n" +
		"\treadonly value: number = 2;\n" +
		"\tread(): number {\n" +
		"\t\treturn this.twice();\n" +
		"\t}\n" +
		"\ttwice(): number {\n" +
		"\t\treturn this.value * 2;\n" +
		"\t}\n" +
		"}\n" +
		"class Holder {\n" +
		"\treadonly reader: Reader;\n" +
		"\treadonly result: number;\n" +
		"\tconstructor() {\n" +
		"\t\tthis.reader = new Reader();\n" +
		"\t\tthis.result = this.reader.read();\n" +
		"\t}\n" +
		"}\n" +
		"console.log(`${new Holder().result}`);\n"
	if _, lowerSourceError := lowerSource(test, source); lowerSourceError != nil {
		test.Fatalf("Reader's methods were judged as Holder's constructor: %v", lowerSourceError)
	}
}
